package achievementsync

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"typhon/internal/account"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/achievements"
	"typhon/internal/handoffgate"
	"typhon/internal/library"
	"typhon/internal/storage"
)

type GameSource interface {
	Find(id string) (library.Game, error)
}

type Config struct {
	ConfigDir string
	BaseURL   string
	Session   account.SessionAccess
	// AccountID returns the stable id of the account behind a token; an error
	// means the account is not known yet.
	AccountID func(token string) (string, error)
	// Consent reports whether the user allowed account sync; nothing is queued
	// or sent without it.
	Consent func() bool
	Games   GameSource
	// IGDBID resolves a catalog game id to its IGDB id, empty when unknown.
	IGDBID   func(catalogID string) string
	Clock    func() time.Time
	Interval time.Duration
}

type Service struct {
	client   *client
	token    func() (string, error)
	account  func(token string) (string, error)
	consent  func() bool
	games    GameSource
	igdbID   func(string) string
	now      func() time.Time
	interval time.Duration

	flushMu sync.Mutex

	mu     sync.Mutex
	box    *outbox
	ctx    context.Context
	cancel context.CancelFunc
	kick   chan struct{}
	wg     sync.WaitGroup
}

func New(cfg Config) (*Service, error) {
	switch {
	case cfg.ConfigDir == "" || !filepath.IsAbs(cfg.ConfigDir):
		return nil, fmt.Errorf("achievementsync: config dir %q is not an absolute path", cfg.ConfigDir)
	case cfg.AccountID == nil:
		return nil, errors.New("achievementsync: account id source is required")
	case cfg.Consent == nil:
		return nil, errors.New("achievementsync: consent source is required")
	case cfg.Games == nil:
		return nil, errors.New("achievementsync: game source is required")
	case cfg.IGDBID == nil:
		return nil, errors.New("achievementsync: igdb resolver is required")
	}
	if cfg.Session.Token == nil {
		return nil, errors.New("achievementsync: token resolver is nil")
	}
	cl, err := newClient(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	cl.rejected = cfg.Session.Rejected
	now := cfg.Clock
	if now == nil {
		now = time.Now
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = flushInterval
	}
	return &Service{
		client:   cl,
		token:    cfg.Session.Token,
		account:  cfg.AccountID,
		consent:  cfg.Consent,
		games:    cfg.Games,
		igdbID:   cfg.IGDBID,
		now:      now,
		interval: interval,
		box:      openOutbox(cfg.ConfigDir, storage.Save),
		kick:     make(chan struct{}, 1),
	}, nil
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "achievementsync", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		return errors.New("achievementsync: already started")
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.ctx, s.cancel = runCtx, cancel
	if s.box.broken != nil {
		slog.Warn("achievements outbox is unreadable, reporting is off", "error", s.box.broken)
	}
	s.wg.Add(1)
	go s.run(runCtx)
	account.WakePoll(s.kick)
	return nil
}

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("achievementsync") {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	return nil
}

func (s *Service) run(ctx context.Context) {
	defer s.wg.Done()
	loop := account.PollLoop{Interval: s.interval, Kick: s.kick}
	var backoff account.PollBackoff
	loop.Run(ctx, func(ctx context.Context) {
		ready := backoff.Ready(time.Now())
		err := s.flush(ctx, ready)
		if ready {
			backoff.Record(time.Now(), s.interval, err)
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("achievements report not delivered, will retry", "error", err)
		}
	})
}

// Report queues fresh unlocks of a library game. A game that cannot be
// reported (no consent, not signed in, hidden, no IGDB or Steam id) is not an
// error: nothing is queued and nil comes back.
//
//wails:ignore
func (s *Service) Report(gameID, appID string, unlocks []achievements.Unlock) error {
	if len(unlocks) == 0 || !s.consent() {
		return nil
	}
	tok, err := s.token()
	if err != nil {
		return fmt.Errorf("resolve achievements token: %w", err)
	}
	if tok == "" {
		return nil
	}
	steam, ok := positiveID(appID)
	if !ok {
		slog.Debug("achievements not reported: no steam app id", "game", gameID)
		return nil
	}
	game, err := s.games.Find(gameID)
	if library.IsGameNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find game for achievements report: %w", err)
	}
	if game.Hidden {
		return nil
	}
	igdb, ok := positiveID(s.igdbID(game.CanonicalGameID))
	if !ok {
		slog.Debug("achievements not reported: no igdb id", "game", gameID)
		return nil
	}
	owner := s.ownerOrPending(tok)
	now := s.now()
	items := make([]entry, 0, len(unlocks))
	seen := make(map[string]struct{}, len(unlocks))
	for _, u := range unlocks {
		if !validKey(u.Key) {
			slog.Debug("achievement unlock skipped: invalid key", "game", gameID)
			continue
		}
		if _, dup := seen[u.Key]; dup {
			continue
		}
		if u.At.IsZero() {
			slog.Debug("achievement unlock skipped: no unlock time", "game", gameID, "key", u.Key)
			continue
		}
		if now.Sub(u.At) > maxAge || u.At.Sub(now) > maxFuture {
			continue
		}
		seen[u.Key] = struct{}{}
		items = append(items, entry{Owner: owner, IGDBID: igdb, SteamAppID: steam, Key: u.Key, UnlockedAt: u.At.UTC()})
	}
	if len(items) == 0 {
		return nil
	}
	if !s.consent() {
		return s.discard()
	}
	s.mu.Lock()
	err = s.box.add(items, now)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	account.WakePoll(s.kick)
	return nil
}

func validKey(key string) bool {
	return key != "" && utf8.ValidString(key) && utf8.RuneCountInString(key) <= maxKeyRunes
}

// Flush sends the queue of the current account. Consent withdrawn or a
// sign-out discards the queue. A rejection the server will repeat is dropped; a
// failure of the session or the path to the server stops the flush and keeps
// everything; a server error keeps that game's batch and moves on to the next
// game.
//
//wails:ignore
func (s *Service) Flush(ctx context.Context) error {
	return s.flush(ctx, true)
}

func (s *Service) flush(ctx context.Context, ready bool) error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	if !s.consent() {
		return s.discard()
	}
	tok, err := s.token()
	if err != nil {
		return fmt.Errorf("resolve achievements token: %w", err)
	}
	if tok == "" {
		return s.discard()
	}
	// Throttling only delays delivery. Sign-out and opt-out above must
	// still discard pending unlocks during a long Retry-After.
	if !ready {
		return nil
	}
	owner, err := s.owner(tok)
	if err != nil {
		return err
	}

	s.mu.Lock()
	if s.box.broken != nil {
		s.mu.Unlock()
		return s.box.broken
	}
	now := s.now()
	if err := s.box.rebind(pendingOwner(tok), owner, now); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.box.settle(nil, now); err != nil {
		s.mu.Unlock()
		return err
	}
	pending := slices.DeleteFunc(slices.Clone(s.box.items), func(e entry) bool { return e.Owner != owner })
	s.mu.Unlock()

	if len(pending) == 0 {
		return nil
	}
	type game struct{ igdb, steam int64 }
	failed := map[game]struct{}{}
	var firstErr error
	for _, batch := range batches(pending) {
		if err := ctx.Err(); err != nil {
			return s.finishFlush(err)
		}
		g := game{batch[0].IGDBID, batch[0].SteamAppID}
		if _, skip := failed[g]; skip {
			continue
		}
		// Reading the credential can block while account sync is disabled.
		current, tokenErr := s.token()
		if !s.consent() {
			return errors.Join(firstErr, tokenErr, s.discard())
		}
		if tokenErr == nil && current == "" {
			return errors.Join(firstErr, errSessionChanged, s.discard())
		}
		if tokenErr != nil || current != tok {
			return errors.Join(firstErr, errSessionChanged, tokenErr)
		}
		req := request{IGDBID: g.igdb, SteamAppID: g.steam}
		for _, e := range batch {
			req.Unlocks = append(req.Unlocks, Unlock{Key: e.Key, UnlockedAt: e.UnlockedAt})
		}
		err := s.client.report(ctx, tok, req)
		var permanent *PermanentError
		retry, retryable := errors.AsType[*RetryableError](err)
		switch {
		case err == nil:
		case errors.As(err, &permanent):
			slog.Warn("achievements report rejected, unlocks dropped", "igdb", req.IGDBID, "count", len(req.Unlocks), "status", permanent.Status, "code", permanent.Code)
		case retryable && !retry.Stop:
			failed[g] = struct{}{}
			if firstErr == nil {
				firstErr = err
			}
			continue
		default:
			return s.finishFlush(err)
		}
		s.mu.Lock()
		err = s.box.settle(batch, s.now())
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return s.finishFlush(firstErr)
}

// A final success can leave another game's failed batch in the queue.
// Check for sign-out or opt-out even when there's no next request.
func (s *Service) finishFlush(err error) error {
	s.mu.Lock()
	pending := len(s.box.items) > 0
	s.mu.Unlock()
	if !pending {
		return err
	}
	if !s.consent() {
		return errors.Join(err, s.discard())
	}
	// A 401 can clear the credential itself, without a user sign-out.
	if errors.Is(err, account.ErrUnauthorized) {
		return err
	}
	current, tokenErr := s.token()
	if tokenErr != nil {
		return errors.Join(err, fmt.Errorf("resolve achievements token: %w", tokenErr))
	}
	if current == "" {
		return errors.Join(err, s.discard())
	}
	return err
}

// discard drops the whole queue: nothing may be sent without consent, and a
// sign-out ends the account's claim on what it had queued.
func (s *Service) discard() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.box.broken != nil || len(s.box.items) == 0 {
		return nil
	}
	if err := s.box.replace(nil); err != nil {
		return err
	}
	slog.Info("achievements outbox cleared: no consent or signed out")
	return nil
}

// ownerOrPending tags an entry with the account when it is known. While the
// account id is not known yet (the backend has not answered since sign-in and
// nothing is cached) it tags the entry with a digest of the session, which
// Flush rebinds to the account as soon as the id resolves.
func (s *Service) ownerOrPending(token string) string {
	owner, err := s.owner(token)
	if err != nil {
		slog.Debug("achievements queued before the account id is known", "error", err)
		return pendingOwner(token)
	}
	return owner
}

func pendingOwner(token string) string {
	return "session-" + fmt.Sprintf("%x", sha256.Sum256([]byte("achievementsync-session:"+token)))
}

// owner is a digest of the account id: entries stay bound to the account that
// earned them, and neither the token nor the raw id lands on disk.
func (s *Service) owner(token string) (string, error) {
	id, err := s.account(token)
	if err != nil {
		return "", fmt.Errorf("resolve achievements account: %w", err)
	}
	if id == "" {
		return "", errors.New("achievementsync: account id is empty")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id))), nil
}

func positiveID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}

func batches(items []entry) [][]entry {
	type group struct{ igdb, steam int64 }
	var order []group
	by := map[group][]entry{}
	for _, e := range items {
		g := group{e.IGDBID, e.SteamAppID}
		if _, ok := by[g]; !ok {
			order = append(order, g)
		}
		by[g] = append(by[g], e)
	}
	var out [][]entry
	for _, g := range order {
		list := by[g]
		slices.SortStableFunc(list, func(a, b entry) int { return a.UnlockedAt.Compare(b.UnlockedAt) })
		for chunk := range slices.Chunk(list, maxBatch) {
			out = append(out, chunk)
		}
	}
	return out
}
