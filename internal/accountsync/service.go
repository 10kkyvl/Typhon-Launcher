package accountsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"time"

	"typhon/internal/account"
	"typhon/internal/handoffgate"
	"typhon/internal/library"
	"typhon/internal/settings"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	syncInterval       = 5 * time.Minute
	nudgeDelay         = 3 * time.Second
	minSyncGap         = 30 * time.Second
	maxHydratePerSync  = 20
	maxGamesPerRequest = 500
)

var (
	ErrSyncInProgress = errors.New("accountsync: sync already in progress")
	errNotStarted     = errors.New("accountsync: service is not started")
)

type Service struct {
	accountID func(string) string
	root      string
	selected  bool

	store    *store
	client   *httpClient
	settings SettingsPort
	library  LibraryPort
	catalog  CatalogPort
	metadata MetadataPort

	mu         sync.Mutex
	state      syncState
	syncing    bool
	lastSync   time.Time
	nudge      chan struct{}
	nudgeDelay time.Duration
	minGap     time.Duration
	unwatch    func()
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

func NewService(
	dir, baseURL string,
	access account.SessionAccess,
	settingsPort SettingsPort,
	library LibraryPort,
	catalog CatalogPort,
	metadata MetadataPort,
) (*Service, error) {
	if dir == "" {
		return nil, errors.New("accountsync config dir unavailable")
	}
	if settingsPort == nil || library == nil || catalog == nil || metadata == nil {
		return nil, errors.New("accountsync requires all ports")
	}

	client, err := newHTTPClient(baseURL, access.Token)
	if err != nil {
		return nil, err
	}
	client.rejected = access.Rejected

	st := newStore(dir)
	loaded, err := st.load()
	if err != nil {
		return nil, err
	}

	return &Service{
		store:      st,
		root:       dir,
		client:     client,
		settings:   settingsPort,
		library:    library,
		catalog:    catalog,
		metadata:   metadata,
		state:      loaded,
		nudge:      make(chan struct{}, 1),
		nudgeDelay: nudgeDelay,
		minGap:     minSyncGap,
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "accountsync", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.mu.Unlock()
	s.wg.Add(1)
	go s.schedule()
	s.watchLibrary()
	return nil
}

func (s *Service) watchLibrary() {
	app := application.Get()
	if app == nil {
		return
	}
	unwatch := app.Event.On(library.EventUpdated, func(*application.CustomEvent) {
		s.Nudge()
	})
	s.mu.Lock()
	s.unwatch = unwatch
	s.mu.Unlock()
}

func (s *Service) Nudge() {
	account.WakePoll(s.nudge)
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("accountsync") {
		return nil
	}
	s.mu.Lock()
	unwatch := s.unwatch
	s.unwatch = nil
	cancel := s.cancel
	s.mu.Unlock()
	if unwatch != nil {
		unwatch()
	}
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	return nil
}

func (s *Service) schedule() {
	defer s.wg.Done()
	s.mu.Lock()
	ctx := s.ctx
	s.mu.Unlock()
	loop := account.PollLoop{
		Interval: syncInterval, Kick: s.nudge,
		KickDelay: s.nudgeDelay, GapLeft: s.gapLeft,
	}
	var backoff account.PollBackoff
	loop.Run(ctx, func(ctx context.Context) {
		if !backoff.Ready(time.Now()) {
			return
		}
		err := s.Sync(ctx)
		backoff.Record(time.Now(), syncInterval, err)
		if err == nil || errors.Is(err, ErrSyncInProgress) || errors.Is(err, context.Canceled) {
			return
		}
		slog.Warn("scheduled account sync failed", "error", err)
	})
}

func (s *Service) gapLeft() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastSync.IsZero() {
		return 0
	}
	left := s.minGap - time.Since(s.lastSync)
	if left < 0 {
		return 0
	}
	return left
}

func (s *Service) markSynced() {
	s.mu.Lock()
	s.lastSync = time.Now()
	s.mu.Unlock()
}

func (s *Service) SyncNow() error {
	s.mu.Lock()
	base := s.ctx
	s.mu.Unlock()
	if base == nil {
		return errNotStarted
	}
	ctx, cancel := context.WithCancel(base)
	defer cancel()
	return s.Sync(ctx)
}

// A gateway failure cannot tell us whether the origin committed a PUT or DELETE.
func writeRejected(err error) bool {
	reply, ok := errors.AsType[*account.StatusError](err)
	return ok && reply.Status < http.StatusBadGateway
}

func (s *Service) ForgetRemote() error {
	s.mu.Lock()
	base := s.ctx
	s.mu.Unlock()
	if base == nil {
		return errNotStarted
	}
	ctx, cancel := context.WithCancel(base)
	defer cancel()

	s.mu.Lock()
	if s.syncing {
		s.mu.Unlock()
		return ErrSyncInProgress
	}
	s.syncing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.syncing = false
		s.mu.Unlock()
	}()

	ctx, _, token, err := s.bindSession(ctx)
	if err != nil {
		return err
	}
	// Persist the opt-out before DELETE. A lost reply or a failed local
	// reset must not let the next poll recreate a deleted snapshot.
	disabled := false
	if s.settings.Get().AccountSync {
		if _, err := s.settings.Update(func(next *settings.Settings) error {
			disabled = next.AccountSync
			next.AccountSync = false
			return nil
		}); err != nil {
			return fmt.Errorf("disable account sync before wipe: %w", err)
		}
	}
	if err := s.client.remove(ctx); err != nil {
		failure := fmt.Errorf("delete account sync data: %w", err)
		if disabled && writeRejected(err) {
			if current, tokenErr := s.client.resolveToken(); tokenErr == nil && current == token {
				if _, restoreErr := s.settings.Update(func(next *settings.Settings) error {
					next.AccountSync = true
					return nil
				}); restoreErr != nil {
					return errors.Join(failure, fmt.Errorf("restore account sync after rejected wipe: %w", restoreErr))
				}
			}
		}
		return failure
	}

	if current, err := s.client.resolveToken(); err != nil || current != token {
		return ErrUnauthorized
	}
	empty := emptyState()
	if err := s.store.save(empty); err != nil {
		return fmt.Errorf("reset accountsync state: %w", err)
	}
	s.mu.Lock()
	s.state = empty
	s.mu.Unlock()

	return nil
}

//wails:ignore
func (s *Service) Sync(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.settings.Get().AccountSync {
		return nil
	}

	s.mu.Lock()
	if s.syncing {
		s.mu.Unlock()
		return ErrSyncInProgress
	}
	s.syncing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.syncing = false
		s.mu.Unlock()
	}()

	s.markSynced()
	return s.attempt(ctx, true)
}

type gameCompute struct {
	combined Game
	device   int64
}

//wails:ignore
func (s *Service) SetAccountID(fn func(string) string) { s.accountID = fn }

func (s *Service) attempt(ctx context.Context, allowRetry bool) error {
	ctx, owner, token, err := s.bindSession(ctx)
	if err != nil {
		return err
	}
	if !s.settings.Get().AccountSync {
		return nil
	}
	ensureActive := func() error {
		current, err := s.client.resolveToken()
		if err != nil || current != token {
			return ErrUnauthorized
		}
		if !s.settings.Get().AccountSync {
			return context.Canceled
		}
		return ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	st := s.state
	s.mu.Unlock()

	localGames, err := s.library.Snapshot()
	if err != nil {
		return fmt.Errorf("snapshot local library: %w", err)
	}
	localByIGDB := s.indexLocalByIGDB(localGames)

	// A game this device removed from the local library disappears from
	// localByIGDB before we ever reach the network. Detecting it here,
	// against the games this device last confirmed as its own (st.Games),
	// and persisting the tombstone immediately means the deletion survives
	// even if the GET below fails or there is no network at all.
	baseline := st
	if len(localByIGDB) == 0 && len(st.Games) > 0 {
		// A missing library file (or an unavailable catalog index) is not
		// an empty file saved by the user. Keep explicit pending removals,
		// but never infer a mass deletion from a lost snapshot.
		if lib, ok := s.library.(interface{ HasSnapshot() (bool, error) }); ok {
			present, err := lib.HasSnapshot()
			if err != nil {
				return fmt.Errorf("check library snapshot: %w", err)
			}
			if !present || len(localGames) > 0 {
				baseline.Games = nil
			}
		}
	}
	pendingRemoved, removalsChanged := detectLocalRemovals(baseline, localByIGDB)
	if removalsChanged {
		// A re-add cancels a pending removal, but the server may already
		// have accepted it. Only restore that exact tombstone on the next GET.
		if len(st.Removed) > 0 {
			st.Games = maps.Clone(st.Games)
			st.Tombstones = maps.Clone(st.Tombstones)
			if st.Tombstones == nil {
				st.Tombstones = make(map[string]time.Time)
			}
			for id, at := range st.Removed {
				if _, present := localByIGDB[id]; present {
					st.Tombstones[id] = at
					g := st.Games[id]
					g.Baseline = 0
					st.Games[id] = g
				}
			}
		}
		st.Removed = pendingRemoved
		if err := s.store.save(st); err != nil {
			return fmt.Errorf("save accountsync state: %w", err)
		}
		s.mu.Lock()
		s.state = st
		s.mu.Unlock()
	}

	if !s.settings.Get().AccountSync {
		return context.Canceled
	}
	snap, err := s.client.get(ctx)
	if err != nil {
		return fmt.Errorf("fetch account sync snapshot: %w", err)
	}
	feats := s.client.features()
	hiddenSync := feats.hidden

	if err := ensureActive(); err != nil {
		return err
	}
	if snap.SettingsRevision != st.SettingsRevision {
		// One revision can be our own lost reply or an independent write.
		// With a later revision, prefer a remote revert over replaying our PUT.
		base := st.LastSettings
		if pending := st.PendingSettings; pending != nil &&
			(snap.SettingsRevision > st.SettingsRevision+1 || reflect.DeepEqual(*pending, snap.Settings)) {
			base = st.PendingSettings
		}
		if delta := changedSettings(base, snap.Settings); delta != (settings.Portable{}) {
			if err := s.applyRemoteSettings(delta); err != nil {
				return err
			}
		}
		// A later push may fail. A retry must compare against the settings
		// we just applied, even when the other device has since reverted them.
		st.SettingsRevision, st.LastSettings = snap.SettingsRevision, &snap.Settings
		st.PendingSettings = nil
		if err := s.store.save(st); err != nil {
			return fmt.Errorf("save downloaded settings revision: %w", err)
		}
		s.mu.Lock()
		s.state = st
		s.mu.Unlock()
	}

	restored := map[int64]*time.Time{}
	for i := range snap.Games {
		rg := &snap.Games[i]
		key := strconv.FormatInt(rg.IGDBID, 10)
		if _, local := localByIGDB[key]; local && rg.Removed {
			if seen, known := st.Tombstones[key]; known && sameStamp(&seen, rg.RemovedAt) {
				at := time.Now().UTC()
				if rg.RemovedAt != nil && !at.After(*rg.RemovedAt) {
					at = rg.RemovedAt.Add(time.Second)
				}
				restored[rg.IGDBID] = &at
				rg.Removed = false
				delete(pendingRemoved, key)
			}
		}
	}
	remoteByIGDB := indexRemoteByIGDB(snap.Games)
	remoteRemovedIDs, removeErr := s.applyRemoteRemovals(localByIGDB, snap.Games, ensureActive)
	if len(remoteRemovedIDs) > 0 {
		localGames, err = s.library.Snapshot()
		if err != nil {
			return fmt.Errorf("snapshot local library after applying remote removals: %w", err)
		}
		localByIGDB = s.indexLocalByIGDB(localGames)
		// A failed upload must not turn a removal from another device into
		// a fresh deletion on this one when we next compare the library.
		st.Games = maps.Clone(st.Games)
		st.Tombstones = maps.Clone(st.Tombstones)
		if st.Tombstones == nil {
			st.Tombstones = make(map[string]time.Time)
		}
		for id := range remoteRemovedIDs {
			g := st.Games[id]
			g.Pending = false
			_, g.Retained = localByIGDB[id]
			if g.Retained {
				delete(st.Tombstones, id)
			} else if at := remoteByIGDB[id].RemovedAt; at != nil {
				st.Tombstones[id] = *at
				g.Baseline = 0
			}
			st.Games[id] = g
		}
		if err := s.store.save(st); err != nil {
			return fmt.Errorf("save applied remote removals: %w", err)
		}
		s.mu.Lock()
		s.state = st
		s.mu.Unlock()
	}

	// Acknowledge completed removals before stopping so they cannot be
	// mistaken for local deletions on the next sync.
	if removeErr != nil {
		return removeErr
	}

	batch, err := s.restoreBatch(snap, localByIGDB, pendingRemoved, ensureActive)
	if err != nil {
		return fmt.Errorf("restore account games: %w", err)
	}
	hydrated, deferred, err := s.hydrate(ctx, localByIGDB, snap.Games, pendingRemoved, batch, ensureActive)
	if err != nil {
		return err
	}
	if hydrated > 0 || len(batch) > 0 {
		localGames, err = s.library.Snapshot()
		if err != nil {
			return fmt.Errorf("snapshot local library after hydration: %w", err)
		}
		localByIGDB = s.indexLocalByIGDB(localGames)
	}
	if deferred > 0 {
		slog.Info("account sync deferred new games to a later cycle", "count", deferred)
	}

	results := make(map[string]gameCompute, len(localByIGDB))
	for igdbID, local := range localByIGDB {
		// The library may keep a local installation while acknowledging the
		// cloud removal. Do not echo that retained installation back as an
		// active cloud card on this or subsequent syncs.
		if _, removed := remoteRemovedIDs[igdbID]; removed {
			continue
		}
		remote, hasRemote := remoteByIGDB[igdbID]
		prev := st.Games[igdbID]
		if prev.Retained && !hasRemote {
			continue
		}
		if _, removed := st.Tombstones[igdbID]; removed && !hasRemote {
			prev = gameState{}
		}

		remoteSeconds := int64(0)
		var remoteLastPlayed *time.Time
		if hasRemote {
			remoteSeconds = remote.PlaytimeSeconds
			remoteLastPlayed = remote.LastPlayedAt
		}

		combinedSeconds := local.PlaytimeSeconds
		if remoteSeconds > combinedSeconds {
			combinedSeconds = remoteSeconds
		}

		baseline := prev.Baseline
		if st.DeviceID == "" {
			baseline = remoteSeconds
		}
		delta := local.PlaytimeSeconds - baseline
		if delta < 0 {
			delta = 0
		}

		status, statusAt, completedAt := local.Status, local.StatusAt, local.CompletedAt
		if hasRemote && remote.StatusAt != nil && (statusAt == nil || remote.StatusAt.After(*statusAt)) {
			status, statusAt, completedAt = remote.Status, remote.StatusAt, nil
			if feats.completion && isCompletedStatus(status) {
				completedAt = remote.CompletedAt
			}
		}
		favorite, favoriteAt := local.Favorite, local.FavoriteAt
		if hasRemote && remote.FavoriteAt != nil && (favoriteAt == nil || remote.FavoriteAt.After(*favoriteAt)) {
			favorite, favoriteAt = remote.Favorite, remote.FavoriteAt
		}

		hidden, hiddenAt := local.Hidden, local.HiddenAt
		if hiddenSync && hasRemote && remote.HiddenAt != nil && (hiddenAt == nil || remote.HiddenAt.After(*hiddenAt)) {
			hidden, hiddenAt = remote.Hidden, remote.HiddenAt
		}

		results[igdbID] = gameCompute{
			combined: Game{
				IGDBID:          igdbID,
				CanonicalGameID: local.CanonicalGameID,
				PlaytimeSeconds: combinedSeconds,
				Owned:           local.Owned,
				LastPlayed:      laterOf(local.LastPlayed, remoteLastPlayed),
				Favorite:        favorite,
				FavoriteAt:      favoriteAt,
				Status:          status,
				StatusAt:        statusAt,
				CompletedAt:     completedAt,
				Hidden:          hidden,
				HiddenAt:        hiddenAt,
			},
			device: prev.DeviceSeconds + delta,
		}
	}

	deviceID, err := deviceIDOr(st.DeviceID)
	if err != nil {
		return err
	}

	pushGames := make([]wireGame, 0, len(results)+len(pendingRemoved))
	var pendingGames map[string]gameState
	for igdbID, r := range results {
		// A downloaded placeholder has no device contribution. Recheck the
		// local snapshot so an edit during hydration still gets uploaded.
		if _, added := batch[igdbID]; added {
			local := localByIGDB[igdbID]
			_, tracked := st.Games[igdbID]
			if !tracked && local == (Game{IGDBID: igdbID, CanonicalGameID: local.CanonicalGameID}) {
				continue
			}
		}
		id, err := strconv.ParseInt(igdbID, 10, 64)
		if err != nil {
			return fmt.Errorf("parse igdb id %q: %w", igdbID, err)
		}
		wire := wireGame{
			IGDBID:          id,
			RemovedAt:       restored[id],
			Owned:           r.combined.Owned,
			Favorite:        r.combined.Favorite,
			FavoriteAt:      r.combined.FavoriteAt,
			Status:          wireStatus(r.combined.Status, feats),
			StatusAt:        r.combined.StatusAt,
			CompletedAt:     wireCompletedAt(r.combined.Status, r.combined.CompletedAt, feats),
			LastPlayedAt:    r.combined.LastPlayed,
			PlaytimeSeconds: r.device,
		}
		if hiddenSync {
			wire.Hidden = r.combined.Hidden
			wire.HiddenAt = r.combined.HiddenAt
		}
		pushGames = append(pushGames, wire)
		// A lost reply can be followed by a local removal before the
		// next sync. Keep the card and its last sent counter across both.
		prev, seen := st.Games[igdbID]
		_, readded := st.Tombstones[igdbID]
		if !seen || prev.DeviceSeconds != r.device || readded || prev.Retained {
			if pendingGames == nil {
				pendingGames = maps.Clone(st.Games)
			}
			pendingGames[igdbID] = gameState{
				DeviceSeconds: r.device, Baseline: localByIGDB[igdbID].PlaytimeSeconds, Pending: true,
			}
		}
	}
	for igdbID, removedAt := range pendingRemoved {
		id, err := strconv.ParseInt(igdbID, 10, 64)
		if err != nil {
			return fmt.Errorf("parse igdb id %q: %w", igdbID, err)
		}
		at := removedAt
		pushGames = append(pushGames, wireGame{IGDBID: id, Removed: true, RemovedAt: &at})
	}
	sort.Slice(pushGames, func(i, j int) bool { return pushGames[i].IGDBID < pushGames[j].IGDBID })

	pushSettings := settings.PortableOf(s.settings.Get())
	revision := snap.SettingsRevision
	skipped := make(map[string]bool)
	acknowledged := maps.Clone(pendingRemoved)

	settled, err := samePortable(pushSettings, snap.Settings)
	if err != nil {
		return err
	}
	downloadOnly := len(batch) > 0 && len(pushGames) == 0
	idle := settled && len(restored) == 0 && len(pendingRemoved) == 0 &&
		(downloadOnly || (st.DeviceID != "" && upToDate(st, results, remoteByIGDB, feats)))

	for i, chunk := range chunkGames(pushGames, maxGamesPerRequest) {
		if idle {
			break
		}
		req := putRequest{
			DeviceID:         deviceID,
			SettingsRevision: revision,
			Games:            chunk,
		}
		if i == 0 && !settled {
			req.Settings = &pushSettings
		}
		// The server can commit even if we never see a reply. Save the
		// device and its absolute counters before the first request leaves.
		before := st
		staged := i == 0 && (st.DeviceID == "" || pendingGames != nil || req.Settings != nil)
		if staged {
			st.Owner, st.DeviceID = owner, deviceID
			if pendingGames != nil {
				st.Games = pendingGames
			}
			st.PendingSettings = req.Settings
			if err := s.store.save(st); err != nil {
				return fmt.Errorf("save pending account sync: %w", err)
			}
			s.mu.Lock()
			s.state = st
			s.mu.Unlock()
		}
		if err := ensureActive(); err != nil {
			return err
		}
		resp, err := s.client.put(ctx, req)
		if err != nil {
			if staged && writeRejected(err) {
				// Another device can add playtime alongside its settings.
				// Keep the first GET's baseline when retrying the conflict.
				if errors.Is(err, ErrConflict) && before.DeviceID == "" {
					before.Owner, before.DeviceID, before.Games = st.Owner, st.DeviceID, st.Games
				}
				if saveErr := s.store.save(before); saveErr != nil {
					return errors.Join(fmt.Errorf("push account sync: %w", err), fmt.Errorf("roll back rejected account sync: %w", saveErr))
				}
				s.mu.Lock()
				s.state = before
				s.mu.Unlock()
			}
			if errors.Is(err, ErrConflict) && allowRetry {
				return s.attempt(ctx, false)
			}
			return fmt.Errorf("push account sync: %w", err)
		}
		// A games-only response may already reflect another device's settings.
		if req.Settings != nil {
			revision = resp.SettingsRevision
		}
		for _, id := range resp.Skipped {
			skipped[strconv.FormatInt(id, 10)] = true
		}
		if len(acknowledged) > 0 {
			// The server may have adjusted a fast device clock or kept a
			// newer removal from another device. Remember the accepted time.
			for _, rg := range resp.Games {
				if rg.Removed && rg.RemovedAt != nil {
					key := strconv.FormatInt(rg.IGDBID, 10)
					if _, sent := acknowledged[key]; sent {
						acknowledged[key] = *rg.RemovedAt
					}
				}
			}
		}
		if req.Settings != nil && len(pushGames) > maxGamesPerRequest {
			// The server has already committed the first batch's settings.
			st.SettingsRevision, st.LastSettings, st.PendingSettings = revision, &pushSettings, nil
			if err := s.store.save(st); err != nil {
				return fmt.Errorf("save first sync chunk: %w", err)
			}
			s.mu.Lock()
			s.state = st
			s.mu.Unlock()
		}
	}

	if len(skipped) > 0 {
		slog.Info("account sync server skipped games the catalog does not know", "count", len(skipped))
	}

	if err := ensureActive(); err != nil {
		return err
	}
	newState := syncState{
		Owner: owner, Tombstones: map[string]time.Time{},
		DeviceID:         deviceID,
		SettingsRevision: revision,
		LastSettings:     &pushSettings,
		Games:            make(map[string]gameState, len(st.Games)+len(results)),
		Removed:          map[string]time.Time{},
	}
	for id, at := range st.Tombstones {
		if _, exists := remoteByIGDB[id]; exists {
			newState.Tombstones[id] = at
		}
	}
	for id, at := range acknowledged {
		newState.Tombstones[id] = at
	}
	for _, rg := range snap.Games {
		if rg.Removed && rg.RemovedAt != nil {
			key := strconv.FormatInt(rg.IGDBID, 10)
			// A failed local removal is not an acknowledged tombstone: on
			// the next sync it must be retried, not treated as a manual restore.
			if _, stillLocal := localByIGDB[key]; stillLocal {
				continue
			}
			// The GET can predate our own removal accepted by the PUT.
			if _, sent := acknowledged[key]; !sent {
				newState.Tombstones[key] = *rg.RemovedAt
			}
		}
	}
	for id, g := range st.Games {
		if _, local := localByIGDB[id]; !local {
			if _, removed := newState.Tombstones[id]; !removed {
				continue
			}
			g.Baseline, g.Retained, g.Pending = 0, false, false
		}
		newState.Games[id] = g
	}
	for igdbID, r := range results {
		if !skipped[igdbID] {
			delete(newState.Tombstones, igdbID)
		}
		newState.Games[igdbID] = gameState{
			DeviceSeconds: r.device, Baseline: r.combined.PlaytimeSeconds, Pending: skipped[igdbID],
		}
	}

	if err := s.store.save(newState); err != nil {
		return fmt.Errorf("save accountsync state: %w", err)
	}
	s.mu.Lock()
	s.state = newState
	s.mu.Unlock()

	if len(results) > 0 {
		items := make([]Game, 0, len(results))
		for id, r := range results {
			if before := localByIGDB[id].PlaytimeSeconds; r.combined.PlaytimeSeconds > before {
				r.combined.SnapshotSeconds = &before
			}
			items = append(items, r.combined)
		}
		if err := s.library.Apply(items); err != nil {
			// The server accepted our device counters, but the library rolled
			// back. Count the next session from the time still on disk.
			retry := newState
			retry.Games = maps.Clone(newState.Games)
			for id := range results {
				g := retry.Games[id]
				g.Baseline = localByIGDB[id].PlaytimeSeconds
				retry.Games[id] = g
			}
			if saveErr := s.store.save(retry); saveErr != nil {
				return errors.Join(fmt.Errorf("apply merged library: %w", err), fmt.Errorf("save retry baseline: %w", saveErr))
			}
			s.mu.Lock()
			s.state = retry
			s.mu.Unlock()
			return fmt.Errorf("apply merged library: %w", err)
		}
	}

	return nil
}

func samePortable(a, b settings.Portable) (bool, error) {
	left, err := json.Marshal(a)
	if err != nil {
		return false, fmt.Errorf("encode local settings: %w", err)
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false, fmt.Errorf("encode remote settings: %w", err)
	}
	return bytes.Equal(left, right), nil
}

func sameStamp(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Truncate(time.Microsecond).Equal(b.Truncate(time.Microsecond))
}

func isCompletedStatus(status string) bool {
	return status == statusCompleted || status == statusMastered
}

func wireStatus(status string, feats syncFeatures) string {
	if status == statusMastered && !feats.completion {
		return statusCompleted
	}
	return status
}

func wireCompletedAt(status string, at *time.Time, feats syncFeatures) *time.Time {
	if !feats.completion || !isCompletedStatus(status) {
		return nil
	}
	return at
}

func upToDate(st syncState, results map[string]gameCompute, remote map[string]wireGame, feats syncFeatures) bool {
	for igdbID, r := range results {
		rem, known := remote[igdbID]
		if !known {
			return false
		}
		prev, seen := st.Games[igdbID]
		if !seen || prev.Pending || prev.DeviceSeconds != r.device {
			return false
		}
		if (r.combined.Owned && !rem.Owned) || rem.Favorite != r.combined.Favorite || rem.Status != wireStatus(r.combined.Status, feats) {
			return false
		}
		if !sameStamp(rem.FavoriteAt, r.combined.FavoriteAt) || !sameStamp(rem.StatusAt, r.combined.StatusAt) {
			return false
		}
		if feats.completion && !sameStamp(rem.CompletedAt, wireCompletedAt(r.combined.Status, r.combined.CompletedAt, feats)) {
			return false
		}
		if feats.hidden && (rem.Hidden != r.combined.Hidden || !sameStamp(rem.HiddenAt, r.combined.HiddenAt)) {
			return false
		}
		if !sameStamp(rem.LastPlayedAt, r.combined.LastPlayed) {
			return false
		}
	}
	return true
}

// Portable uses nil for an omitted field. Leave local edits alone unless
// that same field changed remotely since our last successful exchange.
func changedSettings(base *settings.Portable, remote settings.Portable) settings.Portable {
	if base != nil {
		prev, next := reflect.ValueOf(*base), reflect.ValueOf(&remote).Elem()
		for i := range next.NumField() {
			if reflect.DeepEqual(prev.Field(i).Interface(), next.Field(i).Interface()) {
				next.Field(i).SetZero()
			}
		}
	}
	return remote
}

func (s *Service) applyRemoteSettings(remote settings.Portable) error {
	if _, err := s.settings.Update(func(next *settings.Settings) error {
		if !next.AccountSync {
			return context.Canceled
		}
		*next = settings.ApplyPortable(*next, remote)
		return nil
	}); err != nil {
		return fmt.Errorf("save synced settings: %w", err)
	}
	return nil
}

// detectLocalRemovals compares the games this device last confirmed as its
// own (st.Games) against what is locally present now. A game that dropped
// out of the local library since the last sync, and is not already a
// pending tombstone, was removed by the user on this device: it is added
// to the returned map with the current time. Already-pending removals keep
// their original timestamp so retries do not look like repeated deletions.
func detectLocalRemovals(st syncState, localByIGDB map[string]Game) (removed map[string]time.Time, changed bool) {
	removed = make(map[string]time.Time, len(st.Removed))
	for igdbID, at := range st.Removed {
		if _, present := localByIGDB[igdbID]; present {
			changed = true
			continue
		}
		removed[igdbID] = at
	}
	now := time.Now()
	for igdbID, g := range st.Games {
		// A pending restore may have superseded the old tombstone.
		if _, removed := st.Tombstones[igdbID]; (removed && !g.Pending) || g.Retained {
			continue
		}
		if _, stillLocal := localByIGDB[igdbID]; stillLocal {
			continue
		}
		if _, alreadyPending := removed[igdbID]; alreadyPending {
			continue
		}
		removed[igdbID] = now
		changed = true
	}
	return removed, changed
}

// applyRemoteRemovals removes, from the local library, every game the
// server reports as removed that this device still has locally. It must
// run before the local snapshot used to build the push, otherwise a
// routine sync would echo the still-present local copy back to the server
// and resurrect a deletion made from another device. Per-game failures are
// logged and skipped rather than aborting the whole sync, matching how
// hydrate treats per-game failures below.
func (s *Service) applyRemoteRemovals(localByIGDB map[string]Game, remote []wireGame, check func() error) (map[string]struct{}, error) {
	removedIDs := make(map[string]struct{})
	for _, rg := range remote {
		if !rg.Removed {
			continue
		}
		igdbID := strconv.FormatInt(rg.IGDBID, 10)
		local, ok := localByIGDB[igdbID]
		if !ok {
			continue
		}
		if err := check(); err != nil {
			return removedIDs, err
		}
		if err := s.library.Remove(local.CanonicalGameID); err != nil {
			slog.Warn("account sync apply remote removal failed", "igdb_id", igdbID, "error", err)
			continue
		}
		removedIDs[igdbID] = struct{}{}
	}
	return removedIDs, nil
}

func (s *Service) hydrate(ctx context.Context, localByIGDB map[string]Game, remote []wireGame, pendingRemoved map[string]time.Time, batch map[string]struct{}, check func() error) (hydrated, deferred int, err error) {
	known := make(map[string]struct{}, len(localByIGDB)+len(batch))
	maps.Copy(known, batch)
	for igdbID := range localByIGDB {
		known[igdbID] = struct{}{}
	}

	for _, rg := range remote {
		igdbID := strconv.FormatInt(rg.IGDBID, 10)
		if rg.Removed {
			continue
		}
		if _, ok := known[igdbID]; ok {
			continue
		}
		if _, ok := pendingRemoved[igdbID]; ok {
			continue
		}
		if hydrated >= maxHydratePerSync || ctx.Err() != nil || !s.settings.Get().AccountSync {
			deferred++
			continue
		}

		title, err := s.metadata.Title(ctx, igdbID)
		if err != nil {
			slog.Warn("account sync metadata lookup failed", "igdb_id", igdbID, "error", err)
			deferred++
			continue
		}
		if err := check(); err != nil {
			return hydrated, deferred, err
		}
		canonicalID, err := s.catalog.EnsureByIGDB(igdbID, title)
		if err != nil {
			slog.Warn("account sync ensure catalog entry failed", "igdb_id", igdbID, "error", err)
			deferred++
			continue
		}
		if err := check(); err != nil {
			return hydrated, deferred, err
		}
		if err := s.library.Add(canonicalID, title); err != nil {
			slog.Warn("account sync add library entry failed", "igdb_id", igdbID, "error", err)
			deferred++
			continue
		}
		known[igdbID] = struct{}{}
		hydrated++
	}
	return hydrated, deferred, nil
}

func deviceIDOr(existing string) (string, error) {
	if existing != "" {
		return existing, nil
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return "", fmt.Errorf("generate accountsync device id: %w", err)
	}
	return id.String(), nil
}

func (s *Service) indexLocalByIGDB(games []Game) map[string]Game {
	out := make(map[string]Game, len(games))
	for _, g := range games {
		igdbID := s.catalog.IGDBIDOf(g.CanonicalGameID)
		if igdbID == "" {
			continue
		}
		g.IGDBID = igdbID
		out[igdbID] = g
	}
	return out
}

func indexRemoteByIGDB(games []wireGame) map[string]wireGame {
	out := make(map[string]wireGame, len(games))
	for _, g := range games {
		out[strconv.FormatInt(g.IGDBID, 10)] = g
	}
	return out
}

func laterOf(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case b.After(*a):
		return b
	default:
		return a
	}
}

func chunkGames(games []wireGame, size int) [][]wireGame {
	if len(games) == 0 {
		return [][]wireGame{{}}
	}
	chunks := make([][]wireGame, 0, (len(games)+size-1)/size)
	for i := 0; i < len(games); i += size {
		end := i + size
		if end > len(games) {
			end = len(games)
		}
		chunks = append(chunks, games[i:end])
	}
	return chunks
}

func (s *Service) bindSession(ctx context.Context) (context.Context, string, string, error) {
	token, err := s.client.resolveToken()
	if err != nil {
		return ctx, "", "", err
	}
	if pinned, ok := ctx.Value(syncTokenKey{}).(string); ok && pinned != token {
		return ctx, "", "", ErrUnauthorized
	}
	ctx = context.WithValue(ctx, syncTokenKey{}, token)
	owner := fmt.Sprintf("session-%x", sha256.Sum256([]byte(token)))
	if s.accountID != nil {
		owner = s.accountID(token)
		if owner == "" {
			return ctx, "", "", ErrUnauthorized
		}
	}
	if err := s.selectProfile(owner, func() error { return nil }); err != nil {
		return ctx, "", "", err
	}
	return ctx, owner, token, nil
}
