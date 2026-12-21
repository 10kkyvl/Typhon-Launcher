package cloudsaves

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"typhon/internal/platform"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/account"
	"typhon/internal/handoffgate"
	"typhon/internal/library"
	"typhon/internal/savebackup"
	"typhon/internal/settings"
	"typhon/internal/storage"
	"typhon/internal/uierr"
)

const (
	defaultInterval = 5 * time.Minute
	defaultDebounce = 3 * time.Second
	defaultRetry    = 30 * time.Second
	// defaultLaunchTimeout bounds how long Play waits for the cloud. A
	// listing answers in well under a second on a working line and a typical
	// save archive of a few megabytes downloads within it; past it a slow
	// line would make Play look broken, and the pre-launch backup still runs
	// after this check.
	defaultLaunchTimeout = 10 * time.Second
)

type saveClient interface {
	ListSaves(ctx context.Context) (account.SaveList, error)
	UploadSave(ctx context.Context, gameID string, body io.ReadSeeker, size int64, up account.SaveUpload) (account.Save, error)
	DownloadSave(ctx context.Context, gameID string, dst io.Writer, maxBytes int64) (account.SaveDownload, error)
	DeleteSave(ctx context.Context, gameID string) error
}

type libraryPort interface {
	GetGames() []library.Game
	LocateSaves(ctx context.Context, id string) (library.SavesResult, error)
	GetRunningGames() []string
}

type backupPort interface {
	SnapshotPath(ctx context.Context, gameID, sourcePath string, kind savebackup.Kind) (savebackup.Snapshot, error)
	Restore(ctx context.Context, gameID, snapshotID string) error
	RestoreBeforeLaunch(ctx context.Context, gameID, snapshotID string) error
}

type Service struct {
	store     store
	config    func() settings.Settings
	token     func() (string, error)
	accountID func(token string) (string, error)
	// storedAccount names the account of the stored credential without the
	// backend, "" when there is none; only the launch check and the status
	// read it, to find a recorded conflict before the session is confirmed.
	// Nothing that goes to the network uses it.
	storedAccount func(token string) string
	client        saveClient
	lib           libraryPort
	backups       backupPort
	emit          func(Event)
	now           func() time.Time
	interval      time.Duration
	debounce      time.Duration
	// retryDelay is the wait before a pass that could not tell whose account
	// it is runs again.
	retryDelay time.Duration
	// launchTimeout is how long SessionStarting waits for its check.
	launchTimeout time.Duration

	// opMu protects state changes, including the table of network transfers
	// that temporarily yield it to launch checks for other games.
	opMu      sync.Mutex
	transfers map[string]chan struct{}
	// A launch that acted during a pass supersedes that pass's older list.
	launchedDuringPass map[string]bool
	// cache maps a saves folder to its last digest; it is read and written
	// under mu, the hashing itself runs outside any lock.
	cache map[string]cachedTree
	// refused holds, per game, the scan that already proved too large for the
	// cloud; it is read and written under opMu.
	refused map[string]refusal
	build   func(ctx context.Context, dir string, files []treeFile, maxBytes int64) (archive, error)

	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	closing  bool
	wg       sync.WaitGroup
	owner    string
	loaded   bool
	loadErr  error
	state    syncState
	statuses map[string]GameStatus
	usage    account.SaveList
	dirty    map[string]struct{}
	global   string
	pending  string
	// accountRevision counts account results, including repeated failures
	// that no longer need an event. A launch reads the cloud outside opMu.
	accountRevision uint64
	enabled         bool
	wake            chan struct{}
	// fetching holds the catalog ids whose cloud copy is being downloaded
	// over the local saves right now; launches holds the running launch
	// check of each game.
	fetching map[string]bool
	launches map[string]*launchCheck
	// permits holds, by library id, the launch the player let start past its
	// recorded conflict (AllowLaunchOnce). Memory only.
	permits map[string]launchPermit
}

type refusal struct {
	sig   string
	limit int64
	err   error
}

type cachedTree struct {
	sig    string
	digest string
}

func NewService(
	configDir string,
	config func() settings.Settings,
	token func() (string, error),
	accountID func(token string) (string, error),
	storedAccount func(token string) string,
	client saveClient,
	lib libraryPort,
	backups backupPort,
) (*Service, error) {
	switch {
	case configDir == "" || !filepath.IsAbs(configDir):
		return nil, fmt.Errorf("cloudsaves: config dir %q is not an absolute path", configDir)
	case config == nil:
		return nil, errors.New("cloudsaves: settings source is required")
	case token == nil:
		return nil, errors.New("cloudsaves: token source is required")
	case accountID == nil:
		return nil, errors.New("cloudsaves: account id source is required")
	case storedAccount == nil:
		return nil, errors.New("cloudsaves: stored account source is required")
	case client == nil:
		return nil, errors.New("cloudsaves: cloud client is required")
	case lib == nil:
		return nil, errors.New("cloudsaves: library is required")
	case backups == nil:
		return nil, errors.New("cloudsaves: save backups are required")
	}
	return &Service{
		store:         store{dir: configDir, write: storage.Save},
		config:        config,
		token:         token,
		accountID:     accountID,
		storedAccount: storedAccount,
		client:        client,
		lib:           lib,
		backups:       backups,
		emit:          emitEvent,
		now:           time.Now,
		interval:      defaultInterval,
		debounce:      defaultDebounce,
		retryDelay:    defaultRetry,
		launchTimeout: defaultLaunchTimeout,
		enabled:       config().CloudSaves,
		cache:         map[string]cachedTree{},
		transfers:     map[string]chan struct{}{},
		refused:       map[string]refusal{},
		build:         buildArchive,
		statuses:      map[string]GameStatus{},
		dirty:         map[string]struct{}{},
		wake:          make(chan struct{}, 1),
		fetching:      map[string]bool{},
		launches:      map[string]*launchCheck{},
		permits:       map[string]launchPermit{},
	}, nil
}

func emitEvent(ev Event) {
	platform.Emit(EventName, ev)
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "cloudsaves", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	if s.ctx != nil {
		s.mu.Unlock()
		return errors.New("cloudsaves: already started")
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.ctx, s.cancel = runCtx, cancel
	s.wg.Add(1)
	s.mu.Unlock()

	// Temporary archives of an interrupted run are worthless: the next pass
	// rebuilds or re-downloads them, so a failed sweep only wastes disk.
	if err := os.RemoveAll(s.store.tmpDir()); err != nil {
		slog.Warn("sweep cloud saves temporary files", "error", err)
	}
	go func() {
		defer s.wg.Done()
		s.loop(runCtx)
	}()
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("cloudsaves") {
		return nil
	}
	s.mu.Lock()
	s.closing = true
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	return nil
}

func (s *Service) begin() (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.closing {
		return nil, nil, errNotStarted
	}
	s.wg.Add(1)
	ctx, cancel := context.WithCancel(s.ctx)
	return ctx, func() {
		cancel()
		s.wg.Done()
	}, nil
}

// Read the credential before queuing a manual operation. In particular a
// queued Forget must never start under a replacement account.
func (s *Service) beginManual(needEnabled bool) (context.Context, *run, func(), error) {
	ctx, end, err := s.begin()
	if err != nil {
		return nil, nil, nil, err
	}
	pinned, err := s.credential(needEnabled)
	if err == nil {
		err = s.lockOperation(ctx, "", "")
	}
	if err != nil {
		end()
		return nil, nil, nil, err
	}
	finish := func() {
		s.opMu.Unlock()
		end()
	}
	token, owner, err := s.signedIn(needEnabled)
	if err == nil && token != pinned {
		err = errAccountUnk
	}
	if err != nil {
		finish()
		return nil, nil, nil, err
	}
	return ctx, s.loadRun(token, owner), finish, nil
}

func (s *Service) loop(ctx context.Context) {
	tick := time.NewTicker(s.interval)
	defer tick.Stop()
	var timer, retryTimer *time.Timer
	var fire, retryC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
		if retryTimer != nil {
			retryTimer.Stop()
		}
	}()
	run := func(only map[string]struct{}) {
		if !s.pass(ctx, only) {
			return
		}
		if retryTimer != nil {
			retryTimer.Stop()
		}
		retryTimer = time.NewTimer(s.retryDelay)
		retryC = retryTimer.C
	}
	run(nil)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			run(nil)
		case <-retryC:
			retryC = nil
			run(nil)
		case <-s.wake:
			if timer != nil {
				timer.Stop()
			}
			timer = time.NewTimer(s.debounce)
			fire = timer.C
		case <-fire:
			fire = nil
			run(s.takeDirty())
		}
	}
}

// Nudge asks for a sync of one game soon; an empty id asks for every game. The
// pass runs after the debounce, so a burst of requests costs one pass.
//
//wails:ignore
func (s *Service) Nudge(gameID string) {
	s.mu.Lock()
	if s.ctx == nil || s.closing {
		s.mu.Unlock()
		return
	}
	s.dirty[gameID] = struct{}{}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) takeDirty() map[string]struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	taken := s.dirty
	s.dirty = map[string]struct{}{}
	if _, all := taken[""]; all {
		return nil
	}
	return taken
}

//wails:ignore
func (s *Service) SessionStopped(gameID string) {
	if !s.config().CloudSaves {
		return
	}
	s.Nudge(gameID)
}

// Status lists what this session has seen of each game, and the conflict
// recorded for a game wherever the launch gate would hold the game on it:
// the gate blocks on that record from the first Play, without a pass and
// without the network, so the player sees the same. A session entry that is
// a conflict stays (a pass records it after writing it to the state, so the
// details agree); any other session entry of such a game (failed, skipped,
// synced before the record changed) yields to the record the gate reads.
// A game the passes leave alone by its record and no pass has reached yet
// is listed as the pass would skip it, so its page offers to turn sync on
// from the start.
func (s *Service) Status() Status {
	cfg := s.config()
	st := Status{Enabled: cfg.CloudSaves, Games: []GameStatus{}}
	token, err := s.token()
	switch {
	case err != nil:
		st.Error = codeToken
	case token != "":
		st.SignedIn = true
	}
	var stored string
	var recorded map[string]GameStatus
	if st.SignedIn {
		stored = s.storedAccount(token)
		if cfg.CloudSaves {
			recorded = s.recordedStatuses(token, stored)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The previous player's state stays installed until a pass can confirm
	// the new account. The launch gate can already see the new records.
	st.Pending = st.SignedIn && s.pending != ""
	var session map[string]GameStatus
	if stored != "" && s.owner == stored {
		session = s.statuses
		st.UsedBytes, st.QuotaBytes, st.MaxBytes = s.usage.UsedBytes, s.usage.QuotaBytes, s.usage.MaxBytes
		st.Error = s.global
		if s.loadErr != nil {
			st.Error = codeStateBroken
		}
	}
	for _, g := range session {
		if rec, ok := recorded[g.GameID]; ok && rec.State == StateConflict && g.State != StateConflict {
			g = rec
		}
		st.Games = append(st.Games, g)
	}
	for id, g := range recorded {
		if _, seen := session[id]; !seen {
			st.Games = append(st.Games, g)
		}
	}
	slices.SortFunc(st.Games, func(a, b GameStatus) int {
		switch {
		case a.GameID < b.GameID:
			return -1
		case a.GameID > b.GameID:
			return 1
		}
		return 0
	})
	return st
}

// recordedStatuses lists, by library id, the recorded conflicts the launch
// gate holds games on, with the gate's rules: the stored credential's
// account first, then the confirmed one when it differs; a record of the
// first that leaves the game alone ends the look; a game without a valid
// catalog id or sharing it with another library entry is never held. A game
// a pass would reach and leave alone by that record is listed skipped with
// the pass's reason. An unreadable state lists nothing here; the pass
// reports it.
func (s *Service) recordedStatuses(token, stored string) map[string]GameStatus {
	if stored == "" {
		return nil
	}
	owners := []string{stored}
	if confirmed, err := s.confirmedOwner(token); err == nil && confirmed != stored {
		owners = append(owners, confirmed)
	}
	type record struct {
		state    syncState
		readable bool
	}
	records := make([]record, 0, len(owners))
	for _, owner := range owners {
		state, ok := s.recordsOf(owner)
		records = append(records, record{state, ok})
	}
	games := s.lib.GetGames()
	dups := duplicateKeys(games)
	out := map[string]GameStatus{}
	for _, g := range games {
		key := g.CanonicalGameID
		if key == "" || !account.ValidSaveGameID(key) || dups[key] {
			continue
		}
		for _, rec := range records {
			gs := rec.state.Games[key]
			if reason := skipReason(g, gs, rec.state.steamOn(g, games)); reason != nil {
				if rec.readable && eligible(g) {
					out[g.ID] = GameStatus{GameID: g.ID, State: StateSkipped, Code: uierr.Code(reason), Message: reason.Error(), At: s.now(), SyncedAt: gs.SyncedAt}
				}
				break
			}
			if gs.Conflict != nil {
				c := *gs.Conflict
				out[g.ID] = GameStatus{GameID: g.ID, State: StateConflict, At: s.now(), SyncedAt: gs.SyncedAt, Conflict: &c}
				break
			}
		}
	}
	return out
}

// recordsOf reads owner's state without installing it: a state is installed
// only under opMu, which can be busy with an ongoing sync. False when the
// state cannot be read.
func (s *Service) recordsOf(owner string) (syncState, bool) {
	s.mu.Lock()
	if s.loaded && s.owner == owner && s.loadErr == nil {
		state := s.state.clone()
		s.mu.Unlock()
		return state, true
	}
	s.mu.Unlock()
	state, err := s.store.load(owner)
	if err != nil {
		return syncState{}, false
	}
	return state, true
}

type run struct {
	token    string
	owner    string
	stateErr error
	list     account.SaveList
	remote   map[string]account.Save
}

// identify checks the gates and loads the state of the signed-in account.
// An unreadable state does not fail it: callers that only delete from the
// cloud may go on, those that need the digests look at stateErr.
func (s *Service) identify(needEnabled bool) (*run, error) {
	token, owner, err := s.signedIn(needEnabled)
	if err != nil {
		return nil, err
	}
	return s.loadRun(token, owner), nil
}

func (s *Service) loadRun(token, owner string) *run {
	r := &run{token: token, owner: owner}
	r.stateErr = s.loadState(owner)
	if r.stateErr == nil {
		s.handOver()
	}
	return r
}

// handOver records for good the turn-ons version 1 left per catalog game
// that found their entry. A failed write changes nothing the player sees:
// steamOn counts such a turn-on for the same entry until it is written.
func (s *Service) handOver() {
	s.mu.Lock()
	waiting := len(s.state.SteamHandOver) > 0
	s.mu.Unlock()
	if !waiting {
		return
	}
	games := s.lib.GetGames()
	if err := s.commitState(func(st *syncState) bool { return st.handOver(games) }); err != nil {
		slog.Warn("cloud saves: record the Steam turn-ons of the previous version", "error", err)
	}
}

// signedIn checks the gates and names the signed-in account.
func (s *Service) signedIn(needEnabled bool) (token, owner string, err error) {
	token, err = s.credential(needEnabled)
	if err != nil {
		return "", "", err
	}
	owner, err = s.confirmedOwner(token)
	if err != nil {
		return "", "", err
	}
	return token, owner, nil
}

// credential checks the setting and returns the stored sign-in token.
func (s *Service) credential(needEnabled bool) (string, error) {
	if needEnabled && !s.config().CloudSaves {
		return "", errDisabled
	}
	token, err := s.token()
	if err != nil {
		return "", uierr.Wrap(codeToken, fmt.Errorf("доступ к сохранённому входу: %w", err))
	}
	if token == "" {
		return "", errNotSignedIn
	}
	return token, nil
}

func (s *Service) prepare(ctx context.Context, needEnabled bool) (*run, error) {
	r, err := s.identify(needEnabled)
	if err != nil {
		return nil, err
	}
	return r, s.listSaves(ctx, r)
}

func (s *Service) listSaves(ctx context.Context, r *run) error {
	if r.stateErr != nil {
		return r.stateErr
	}
	list, err := s.client.ListSaves(account.WithSaveSession(ctx, r.token))
	if err != nil {
		return err
	}
	if err := s.checkSession(r); err != nil {
		return err
	}
	r.list = list
	r.remote = make(map[string]account.Save, len(list.Games))
	for _, g := range list.Games {
		r.remote[g.GameID] = g
	}
	s.mu.Lock()
	s.usage = list
	s.mu.Unlock()
	// A manual listing confirms the account just as a background pass does.
	// A conflict found next needs the choice dialog online immediately.
	s.record("", outcome{state: StateSynced})
	return nil
}

// loadState runs under opMu, the only lock under which a state is installed,
// so the file is read outside mu and nobody installs another state between
// the check and the install.
func (s *Service) loadState(owner string) error {
	s.mu.Lock()
	current := s.loaded && s.owner == owner && s.loadErr == nil
	s.mu.Unlock()
	if current {
		return nil
	}
	st, err := s.store.load(owner)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner {
		s.global = ""
		s.statuses = map[string]GameStatus{}
		s.usage = account.SaveList{}
	}
	s.owner, s.loaded = owner, true
	if err != nil {
		s.loadErr = fmt.Errorf("%w: %w", errStateBroken, err)
		s.state = syncState{}
		return s.loadErr
	}
	s.loadErr = nil
	if st.DeviceID == "" {
		st.DeviceID = uuid.NewString()
	}
	s.state = st
	return nil
}

func (s *Service) gameState(key string) gameState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Games[key]
}

// steamOn reads the installed state's turn-on of g (syncState.steamOn). The
// library is read only for a turn-on still waiting for its entry, and never
// under mu.
func (s *Service) steamOn(g library.Game) bool {
	s.mu.Lock()
	waiting := s.state.SteamHandOver[g.CanonicalGameID]
	s.mu.Unlock()
	var games []library.Game
	if waiting {
		games = s.lib.GetGames()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.steamOn(g, games)
}

func (s *Service) deviceID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.DeviceID
}

// commit changes one game's record in memory, writes the state and, if the
// write fails, puts memory back: a state that exists only in memory would let
// the next successful write record something the disk never confirmed.
func (s *Service) commit(key string, change func(*gameState)) error {
	return s.commitState(func(st *syncState) bool {
		next := st.Games[key]
		change(&next)
		st.Games[key] = next
		return true
	})
}

// commitState is commit for a change of the whole state; a change that
// reports nothing changed writes nothing.
func (s *Service) commitState(change func(*syncState) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return s.loadErr
	}
	prev := s.state.clone()
	if !change(&s.state) {
		s.state = prev
		return nil
	}
	if err := s.store.save(s.owner, s.state); err != nil {
		s.state = prev
		return fmt.Errorf("save cloud saves state: %w", err)
	}
	for key, next := range s.state.Games {
		if !sameConflict(prev.Games[key].Conflict, next.Conflict) {
			s.dropPermitsLocked(key)
		}
	}
	for key, old := range prev.Games {
		if _, kept := s.state.Games[key]; !kept && old.Conflict != nil {
			s.dropPermitsLocked(key)
		}
	}
	return nil
}

func sameConflict(a, b *Conflict) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.LocalDigest == b.LocalDigest && a.RemoteDigest == b.RemoteDigest
}

func (s *Service) drop(keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return s.loadErr
	}
	prev := s.state.clone()
	for _, k := range keys {
		delete(s.state.Games, k)
		s.state.turnOff(k)
	}
	if len(s.state.Games) == len(prev.Games) && len(s.state.SteamOn) == len(prev.SteamOn) && len(s.state.SteamHandOver) == len(prev.SteamHandOver) {
		return nil
	}
	if err := s.store.save(s.owner, s.state); err != nil {
		s.state = prev
		return fmt.Errorf("save cloud saves state: %w", err)
	}
	for _, k := range keys {
		s.dropPermitsLocked(k)
	}
	return nil
}

func (s *Service) findGame(id string) (library.Game, error) {
	for _, g := range s.lib.GetGames() {
		if g.ID == id {
			return g, nil
		}
	}
	return library.Game{}, errGameNotFound
}

func eligible(g library.Game) bool {
	return g.CanonicalGameID != "" && !g.Uninstalled && !g.Archived
}

// pass reports whether it should run again soon: it could not tell whose
// account is signed in yet, which is expected right after the app starts.
func (s *Service) pass(ctx context.Context, only map[string]struct{}) (retry bool) {
	if err := s.lockOperation(ctx, "", ""); err != nil {
		return false
	}
	defer s.opMu.Unlock()
	r, err := s.prepare(ctx, true)
	switch {
	case errors.Is(err, errDisabled), errors.Is(err, errNotSignedIn):
		return false
	case errors.Is(err, errAccountUnk):
		if ctx.Err() == nil {
			s.record("", outcome{state: StatePending, err: err})
		}
		return ctx.Err() == nil
	case err != nil:
		if ctx.Err() == nil {
			s.record("", fail(err))
		}
		return false
	}
	s.launchedDuringPass = make(map[string]bool)
	defer func() { s.launchedDuringPass = nil }()
	s.seedConflicts()
	games := s.lib.GetGames()
	dups := duplicateKeys(games)
	for _, g := range games {
		if ctx.Err() != nil {
			return false
		}
		if !eligible(g) || s.launchedDuringPass[g.CanonicalGameID] {
			continue
		}
		if only != nil {
			if _, ok := only[g.ID]; !ok {
				continue
			}
		}
		if dups[g.CanonicalGameID] {
			s.record(g.ID, fail(errDuplicate))
			continue
		}
		out := s.syncGame(ctx, r, g, modeAuto)
		if ctx.Err() != nil {
			return false
		}
		s.record(g.ID, out)
	}
	return false
}

// duplicateKeys returns the catalog ids that more than one live library entry
// carries. Two entries would overwrite each other's cloud copy every pass, so
// neither is synced.
func duplicateKeys(games []library.Game) map[string]bool {
	count := map[string]int{}
	for _, g := range games {
		if eligible(g) {
			count[g.CanonicalGameID]++
		}
	}
	dups := map[string]bool{}
	for key, n := range count {
		if n > 1 {
			dups[key] = true
		}
	}
	return dups
}

// SettingsChanged starts a sync when the player turns cloud saves on, instead
// of leaving them to the next scheduled pass.
//
//wails:ignore
func (s *Service) SettingsChanged(cfg settings.Settings) {
	s.mu.Lock()
	was := s.enabled
	s.enabled = cfg.CloudSaves
	s.mu.Unlock()
	if !was && cfg.CloudSaves {
		s.Nudge("")
	}
}

// seedConflicts shows conflicts recorded by an earlier run before the pass
// reaches their games.
func (s *Service) seedConflicts() {
	games := s.lib.GetGames()
	byKey := map[string]library.Game{}
	for _, g := range games {
		if g.CanonicalGameID != "" {
			byKey[g.CanonicalGameID] = g
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, gs := range s.state.Games {
		g, ok := byKey[key]
		if !ok || gs.Conflict == nil || leftAlone(g, gs, s.state.steamOn(g, games)) {
			continue
		}
		id := g.ID
		if _, known := s.statuses[id]; known {
			continue
		}
		s.statuses[id] = GameStatus{GameID: id, State: StateConflict, At: s.now(), SyncedAt: gs.SyncedAt, Conflict: gs.Conflict}
	}
}

type outcome struct {
	state    State
	err      error
	code     string
	changed  bool
	syncedAt time.Time
	conflict *Conflict
}

func (o outcome) codeOf() string {
	if o.code != "" {
		return o.code
	}
	if o.err != nil {
		return classify(o.err)
	}
	return ""
}

func (s *Service) record(gameID string, o outcome) {
	code := o.codeOf()
	msg := ""
	if o.err != nil {
		msg = o.err.Error()
	}
	now := s.now()
	s.mu.Lock()
	prev, had := s.statuses[gameID]
	changed := o.changed || !had || prev.State != o.state || prev.Code != code
	if gameID == "" {
		s.accountRevision++
		switch o.state {
		case StateSynced:
			changed = s.global != "" || s.pending != ""
			s.global, s.pending = "", ""
		case StateFailed:
			changed = s.global != code
			s.global = code
		case StatePending:
			changed = s.pending != code
			s.pending = code
		default:
			changed = true
		}
	} else {
		st := GameStatus{GameID: gameID, State: o.state, Code: code, Message: msg, At: now, SyncedAt: o.syncedAt, Conflict: o.conflict}
		if st.SyncedAt.IsZero() && had {
			st.SyncedAt = prev.SyncedAt
		}
		s.statuses[gameID] = st
	}
	owner, used, quota := s.owner, s.usage.UsedBytes, s.usage.QuotaBytes
	if gameID == "" && o.state == StatePending {
		// Identity is not confirmed yet, so no quota belongs to this event.
		owner, used, quota = "", 0, 0
	}
	s.mu.Unlock()
	if o.state == StateFailed && (changed || (gameID != "" && prev.Message != msg)) {
		slog.Warn("cloud saves", "game", gameID, "code", code, "error", o.err)
	}
	if changed {
		s.emit(Event{AccountID: owner, GameID: gameID, Status: o.state, Code: code, Message: msg, UsedBytes: used, QuotaBytes: quota})
	}
}
