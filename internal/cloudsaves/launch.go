package cloudsaves

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"typhon/internal/account"
	"typhon/internal/library"
)

// launchCheck is the one look at a game's cloud copy that every launch of
// the game waiting at the same time shares, so a second Play never starts a
// second transfer. err is written once, before done is closed.
type launchCheck struct {
	gameID string
	key    string
	cancel context.CancelFunc
	done   chan struct{}
	err    error

	accountRevision uint64

	// Guarded by Service.mu.
	waiters int
	// known is the block the check has already proved while it waits for opMu
	// to act on it: ErrSyncing for a newer cloud copy, ErrConflictUnresolved
	// for a change on both sides. From then on the check goes on in the
	// background whatever its launches do.
	known error
	// abandoned is set, together with the cancel, when the last launch stops
	// waiting while the check has proved nothing yet.
	abandoned bool
}

func blocked(err error) error { return &library.LaunchBlockedError{Err: err} }

func checkError(err error) error {
	return fmt.Errorf("cloud saves check before launch: %w", err)
}

// SessionStarting makes the service a library.LaunchHook: a game whose saves
// are unsafe does not start. A conflict already recorded, or a download of
// the game's cloud copy in progress, blocks at once and without the network.
// Otherwise one listing tells whether the cloud holds a copy this device has
// not seen: an unchanged local copy is replaced before the game starts, a
// copy changed on both sides is recorded as a conflict and blocks. When the
// cloud fails or does not answer within launchTimeout before anything is
// known, the game starts and the returned plain error carries the cause into
// the library's log.
//
// While a check of the game may still replace its saves, every launch of the
// game waits on it, is blocked with cloud.syncing or is cancelled: that is
// what lets the check restore a game the library reports as starting
// (savebackup.RestoreBeforeLaunch). So a running check is joined before any
// gate is looked at, and a launch stops waiting without a block only while
// its check has proved nothing and is cancelled with it.
//
//wails:ignore
func (s *Service) SessionStarting(ctx context.Context, game library.Game) error {
	limit := s.launchTimeout
	if c := s.joinRunning(game.ID); c != nil {
		return s.awaitCheck(ctx, c, limit)
	}
	key := game.CanonicalGameID
	if key == "" || !account.ValidSaveGameID(key) {
		return nil
	}
	token, err := s.credential(true)
	switch {
	case errors.Is(err, errDisabled), errors.Is(err, errNotSignedIn):
		return nil
	case err != nil:
		return checkError(err)
	}
	games := s.lib.GetGames()
	if duplicateKeys(games)[key] {
		return nil
	}
	// A recorded conflict is known without the network, so it is read for the
	// stored credential's account even before the backend confirms the
	// session; the network part below needs the confirmed one. No stored
	// account means the credential was rejected or dropped: a signed-out
	// player to the check.
	stored := s.storedAccount(token)
	if stored == "" {
		return nil
	}
	st, stop, err := s.launchGate(game, games, stored)
	if stop {
		return err
	}
	owner, err := s.confirmedOwner(token)
	if err != nil {
		return checkError(err)
	}
	if owner != stored {
		if st, stop, err = s.launchGate(game, games, owner); stop {
			return err
		}
	}
	//nolint:contextcheck // the check belongs to the service and outlives this launch's wait, so it runs under s.ctx; ctx only ends the wait
	c, err := s.joinCheck(game, st, token, owner)
	if err != nil {
		return err
	}
	return s.awaitCheck(ctx, c, limit)
}

// launchGate reads the game's record for owner and says whether the launch
// is decided by it alone: a game passes leave alone (leftAlone) starts, a
// recorded conflict blocks it unless the player let this launch past it, an
// unreadable state starts it with the cause.
func (s *Service) launchGate(game library.Game, games []library.Game, owner string) (st gameState, stop bool, err error) {
	gameID, key := game.ID, game.CanonicalGameID
	st, on, err := s.recordedState(owner, game, games)
	switch {
	case err != nil:
		return st, true, checkError(err)
	case leftAlone(game, st, on):
		return st, true, nil
	case st.Conflict != nil && s.usePermit(gameID, owner, key, st.Conflict):
		return st, true, nil
	case st.Conflict != nil:
		return st, true, blocked(ErrConflictUnresolved)
	}
	return st, false, nil
}

func (s *Service) confirmedOwner(token string) (string, error) {
	owner, err := s.accountID(token)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errAccountUnk, err)
	}
	if owner == "" {
		return "", errAccountUnk
	}
	return owner, nil
}

func (s *Service) awaitCheck(ctx context.Context, c *launchCheck, limit time.Duration) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-c.done:
		s.leaveCheck(c, false)
		return c.err
	case <-ctx.Done():
		s.leaveCheck(c, true)
		return ctx.Err()
	case <-timer.C:
		return s.checkTimedOut(c, limit)
	}
}

// recordedState reads one game's record and the player's turn-on of the
// entry without installing a state: the launch check runs outside opMu, under
// which alone a state is installed.
func (s *Service) recordedState(owner string, g library.Game, games []library.Game) (gameState, bool, error) {
	s.mu.Lock()
	if s.loaded && s.owner == owner && s.loadErr == nil {
		st, on := s.state.Games[g.CanonicalGameID], s.state.steamOn(g, games)
		s.mu.Unlock()
		return st, on, nil
	}
	s.mu.Unlock()
	st, err := s.store.load(owner)
	if err != nil {
		return gameState{}, false, fmt.Errorf("%w: %w", errStateBroken, err)
	}
	return st.Games[g.CanonicalGameID], st.steamOn(g, games), nil
}

// joinRunning adds a launch to the running check of its game, if there is
// one that was not abandoned.
func (s *Service) joinRunning(gameID string) *launchCheck {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.joinLocked(gameID)
}

func (s *Service) joinLocked(gameID string) *launchCheck {
	c := s.launches[gameID]
	if c == nil || c.abandoned {
		return nil
	}
	c.waiters++
	return c
}

// joinCheck returns the running check of the game or starts one in a
// goroutine owned by the service, which outlives the launch's wait when a
// download has to finish.
func (s *Service) joinCheck(game library.Game, st gameState, token, owner string) (*launchCheck, error) {
	key := game.CanonicalGameID
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.joinLocked(game.ID); c != nil {
		return c, nil
	}
	if s.fetching[key] {
		return nil, blocked(ErrSyncing)
	}
	if s.ctx == nil || s.closing {
		return nil, checkError(errNotStarted)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	c := &launchCheck{gameID: game.ID, key: key, cancel: cancel, done: make(chan struct{}), waiters: 1}
	c.accountRevision = s.accountRevision
	s.launches[game.ID] = c
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		err := s.runCheck(ctx, c, game, st, token, owner)
		s.mu.Lock()
		if s.launches[game.ID] == c {
			delete(s.launches, game.ID)
		}
		unheard := c.waiters == 0
		s.mu.Unlock()
		var block *library.LaunchBlockedError
		if unheard && err != nil && ctx.Err() == nil && !errors.As(err, &block) {
			slog.Warn("cloud saves check finished after the launch stopped waiting", "game", game.ID, "error", err)
		}
		c.err = err
		close(c.done)
	}()
	return c, nil
}

// leaveCheck drops one waiter. A launch the player cancelled takes the check
// down with it only while the check has proved nothing and nobody else
// waits: a download once proved necessary was promised to go on.
func (s *Service) leaveCheck(c *launchCheck, cancelled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.waiters--
	if cancelled && c.waiters == 0 && c.known == nil {
		c.abandoned = true
		c.cancel()
	}
}

// checkTimedOut decides a launch whose check outlasted the limit. A download
// of the game, running or proved necessary, blocks and goes on in the
// background; so does a proved conflict on its way to the state file. A
// check that knows nothing yet is abandoned and the game starts.
func (s *Service) checkTimedOut(c *launchCheck, limit time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.waiters--
	select {
	case <-c.done:
		return c.err
	default:
	}
	switch {
	case s.fetching[c.key]:
		return blocked(ErrSyncing)
	case c.known != nil:
		return blocked(c.known)
	}
	c.abandoned = true
	c.cancel()
	return checkError(fmt.Errorf("no answer for %s within %v: %w", c.gameID, limit, context.DeadlineExceeded))
}

// claimFetch marks a download of key as running. An abandoned launch check
// never gets here: it is abandoned only while known is unset and is
// cancelled in the same step under mu, and runCheck sets known under mu
// before it takes opMu and checks ctx after taking it, before any download.
func (s *Service) claimFetch(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fetching[key] = true
}

func (s *Service) releaseFetch(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.fetching, key)
}

// runCheck looks without opMu and acts under it. The listing and the hash
// run unlocked. A download or a new conflict changes the saves or the
// state. Reserve that game under opMu and decide again from the current
// record in case a pass, SyncNow or ResolveConflict already settled it.
func (s *Service) runCheck(ctx context.Context, c *launchCheck, g library.Game, st gameState, token, owner string) error {
	key := g.CanonicalGameID
	list, err := s.client.ListSaves(account.WithSaveSession(ctx, token))
	if err != nil {
		return checkFailed(ctx, err)
	}
	listed := &run{list: list, remote: make(map[string]account.Save, len(list.Games))}
	for _, save := range list.Games {
		listed.remote[save.GameID] = save
	}
	act, _, err := s.decideAtLaunch(ctx, g, st, listed)
	if err != nil {
		return checkFailed(ctx, err)
	}
	var known error
	switch act.kind {
	case actDownload:
		known = ErrSyncing
	case actConflict:
		known = ErrConflictUnresolved
	default:
		return nil
	}
	s.mu.Lock()
	c.known = known
	s.mu.Unlock()

	if err := s.lockOperation(ctx, owner, key); err != nil {
		return err
	}
	defer s.opMu.Unlock()
	current, id, err := s.signedIn(true)
	switch {
	case errors.Is(err, errDisabled), errors.Is(err, errNotSignedIn):
		return nil
	case err != nil:
		return checkFailed(ctx, err)
	case current != token || id != owner:
		return checkFailed(ctx, errAccountUnk)
	}
	r := s.loadRun(token, owner)
	if r.stateErr != nil {
		return checkFailed(ctx, r.stateErr)
	}
	// The session is confirmed again under opMu. Clear an older offline
	// status before showing a new conflict, preserving any later result.
	s.mu.Lock()
	recovered := c.accountRevision == s.accountRevision && (s.global != "" || s.pending != "")
	s.mu.Unlock()
	if recovered {
		s.record("", outcome{state: StateSynced})
	}
	r.list, r.remote = listed.list, listed.remote
	st = s.gameState(key)
	switch {
	case leftAlone(g, st, s.steamOn(g)):
		return nil
	case st.Conflict != nil:
		return blocked(ErrConflictUnresolved)
	}
	act, t, err := s.decideAtLaunch(ctx, g, st, r)
	if err != nil {
		return checkFailed(ctx, err)
	}
	if s.launchedDuringPass != nil && (act.kind == actDownload || act.kind == actConflict) {
		s.launchedDuringPass[key] = true
	}
	switch act.kind {
	case actDownload:
		out := s.download(ctx, r, g.ID, key, r.remote[key], c)
		if err := ctx.Err(); err != nil {
			return err
		}
		s.record(g.ID, out)
		if out.err != nil {
			// The local saves are the ones the player last synced: the game
			// may start on them, and the next pass records the conflict.
			return checkError(out.err)
		}
		return nil
	case actConflict:
		out := s.conflict(key, t, st, r.remote[key])
		s.record(g.ID, out)
		if out.state != StateConflict {
			// The conflict is real but not on disk: the game still must not
			// start, and the next pass records it.
			return blocked(fmt.Errorf("%w: %w", ErrConflictUnresolved, out.err))
		}
		return blocked(ErrConflictUnresolved)
	}
	return nil
}

func (s *Service) decideAtLaunch(ctx context.Context, g library.Game, st gameState, r *run) (action, tree, error) {
	root, missing, err := s.resolveRoot(ctx, g)
	if err != nil {
		return action{}, tree{}, err
	}
	var t tree
	if !missing {
		if t, err = s.treeOf(ctx, root); err != nil {
			return action{}, tree{}, err
		}
	}
	remote, hasRemote := r.remote[g.CanonicalGameID]
	return decide(modeAuto, t.digest, st, remote, hasRemote), t, nil
}

// checkFailed turns a failure before anything is known into a started game:
// a saves folder a pass would skip starts it quietly, anything else carries
// its cause to the library's log.
func checkFailed(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if skippable(err) {
		return nil
	}
	return checkError(err)
}

// launchPermitTTL bounds a permission that no launch has used. The launch it
// was given for is repeated as soon as it is granted, and the runtime it
// needs was already prepared once by the launch the conflict held back, so
// the repeat reaches the hook within seconds; a Play after that is asked
// again.
const launchPermitTTL = 30 * time.Second

// launchPermit lets one launch of a game start on the saves on this PC past
// the conflict it was given for, without the cloud.
type launchPermit struct {
	owner, key    string
	local, remote string
	until         time.Time
}

// AllowLaunchOnce lets the next launch of the game start on the saves on
// this PC although a conflict is recorded for it: the player chose so while
// the cloud could not settle the conflict. The conflict stays recorded and
// is asked again at the launch after. The permission lives in memory only;
// the first launch of the game that reaches the conflict uses it up, whether
// or not the game then starts, and it is void after launchPermitTTL or once
// the conflict is resolved or replaced.
func (s *Service) AllowLaunchOnce(gameID string) error {
	token, err := s.credential(true)
	if err != nil {
		return err
	}
	g, err := s.findGame(gameID)
	if err != nil {
		return err
	}
	key := g.CanonicalGameID
	games := s.lib.GetGames()
	switch {
	case key == "":
		return errNoCanonicalID
	case !account.ValidSaveGameID(key):
		return errInvalidID
	case duplicateKeys(games)[key]:
		return errDuplicate
	}
	owner := s.storedAccount(token)
	if owner == "" {
		return errNotSignedIn
	}
	st, on, err := s.recordedState(owner, g, games)
	if err != nil {
		return err
	}
	if st.Conflict == nil {
		// The launch gate also holds a game on the confirmed account's
		// record when the stored credential names another one.
		if confirmed, cerr := s.confirmedOwner(token); cerr == nil && confirmed != owner {
			owner = confirmed
			if st, on, err = s.recordedState(owner, g, games); err != nil {
				return err
			}
		}
	}
	if leftAlone(g, st, on) || st.Conflict == nil {
		return errNoConflict
	}
	p := launchPermit{owner: owner, key: key, local: st.Conflict.LocalDigest, remote: st.Conflict.RemoteDigest, until: s.now().Add(launchPermitTTL)}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.permits[gameID] = p
	return nil
}

// usePermit takes the game's permission and says whether it opens this
// launch: given for this very conflict of this account, not expired, and no
// download of the game's cloud copy running. The check and the take are one
// lock hold, so two launches never share one permission.
func (s *Service) usePermit(gameID, owner, key string, c *Conflict) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.permits[gameID]
	if !ok {
		return false
	}
	delete(s.permits, gameID)
	return p.owner == owner && p.key == key &&
		p.local == c.LocalDigest && p.remote == c.RemoteDigest &&
		now.Before(p.until) && !s.fetching[key]
}

// dropPermitsLocked voids the permissions given for the recorded conflict of
// key once that record changes. Called under mu.
func (s *Service) dropPermitsLocked(key string) {
	for id, p := range s.permits {
		if p.key == key && p.owner == s.owner {
			delete(s.permits, id)
		}
	}
}
