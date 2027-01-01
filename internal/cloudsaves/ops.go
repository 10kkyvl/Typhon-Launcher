package cloudsaves

import (
	"errors"
	"fmt"

	"typhon/internal/account"
	"typhon/internal/library"
	"typhon/internal/uierr"
)

// coded gives an error of the account client the code a recorded outcome
// carries for it, so the player who asked reads the launcher's text instead
// of a fallback; the client's error stays the cause. What is recorded and
// emitted is left as it is.
func coded(err error) error {
	if err == nil || uierr.Code(err) != "" {
		return err
	}
	var api *account.Error
	var clash *account.ErrSaveConflict
	if !errors.As(err, &api) && !errors.As(err, &clash) {
		return err
	}
	return uierr.Wrap(classify(err), err)
}

// gameForOp finds the game a player asked about and refuses one the cloud
// cannot address, loudly: such a request must not look like a quiet success.
func (s *Service) gameForOp(id string) (library.Game, error) {
	g, err := s.findGame(id)
	if err != nil {
		return library.Game{}, err
	}
	var bad error
	switch {
	case g.CanonicalGameID == "":
		bad = errNoCanonicalID
	case !account.ValidSaveGameID(g.CanonicalGameID):
		bad = errInvalidID
	}
	if bad != nil {
		s.record(g.ID, outcome{state: StateFailed, err: bad})
		return library.Game{}, bad
	}
	return g, nil
}

// gameForSync is gameForOp plus a refusal for a game that shares its catalog
// id with another live library entry.
func (s *Service) gameForSync(id string) (library.Game, error) {
	g, err := s.gameForOp(id)
	if err != nil {
		return library.Game{}, err
	}
	if duplicateKeys(s.lib.GetGames())[g.CanonicalGameID] {
		s.record(g.ID, fail(errDuplicate))
		return library.Game{}, errDuplicate
	}
	return g, nil
}

// SyncNow syncs one game right away. It also lifts an exclusion left by
// DeleteRemote and turns sync on for a Steam game that waits for it: running
// it by hand is the player asking for the game. A game that was skipped
// (running, saves folder not found) returns the reason as an error: the
// player asked for it.
func (s *Service) SyncNow(gameID string) error {
	ctx, r, end, err := s.beginManual(true)
	if err != nil {
		return err
	}
	defer end()

	g, err := s.gameForSync(gameID)
	if err != nil {
		return err
	}
	if err := s.listSaves(ctx, r); err != nil {
		return coded(err)
	}
	s.seedConflicts()
	key := g.CanonicalGameID
	if gs := s.gameState(key); gs.DeletePending || leftAlone(g, gs, s.steamOn(g)) {
		steam := fromSteam(g)
		if err := s.commitState(func(st *syncState) bool {
			record := st.Games[key]
			record.Excluded = false
			record.DeletePending = false
			st.Games[key] = record
			if steam {
				st.turnOn(g.ID, key)
			}
			return true
		}); err != nil {
			return err
		}
	}
	out := s.syncGame(ctx, r, g, modeAuto)
	s.record(g.ID, out)
	return coded(out.err)
}

// ResolveConflict settles a recorded pair of saves. A change on either
// side requires a fresh choice before replacing the other copy.
func (s *Service) ResolveConflict(gameID string, keepLocal bool) error {
	ctx, r, end, err := s.beginManual(true)
	if err != nil {
		return err
	}
	defer end()

	g, err := s.gameForSync(gameID)
	if err != nil {
		return err
	}
	if err := s.listSaves(ctx, r); err != nil {
		return coded(err)
	}
	if err := s.refuseSteamOff(g); err != nil {
		return err
	}
	if s.gameState(g.CanonicalGameID).Conflict == nil {
		return errNoConflict
	}
	m := modeKeepRemote
	if keepLocal {
		m = modeKeepLocal
	}
	out := s.syncGame(ctx, r, g, m)
	s.record(g.ID, out)
	return coded(out.err)
}

// PullRemote takes the cloud copy without a recorded conflict: it is
// downloaded and restored through savebackup, which keeps a pre-restore copy of
// the current files.
func (s *Service) PullRemote(gameID string) error {
	ctx, r, end, err := s.beginManual(true)
	if err != nil {
		return err
	}
	defer end()

	g, err := s.gameForSync(gameID)
	if err != nil {
		return err
	}
	if err := s.listSaves(ctx, r); err != nil {
		return coded(err)
	}
	if err := s.refuseSteamOff(g); err != nil {
		return err
	}
	if _, ok := r.remote[g.CanonicalGameID]; !ok {
		return errNoRemote
	}
	out := s.syncGame(ctx, r, g, modeKeepRemote)
	s.record(g.ID, out)
	return coded(out.err)
}

// refuseSteamOff keeps the manual transfers off a Steam game that waits for
// the player: a completed transfer would count as a sync and switch the game
// on (steamOff) without the player turning it on. An excluded game has no
// such refusal, its exclusion outlives a transfer.
func (s *Service) refuseSteamOff(g library.Game) error {
	if !steamOff(g, s.steamOn(g)) {
		return nil
	}
	s.record(g.ID, fail(errSteamOff))
	return errSteamOff
}

// DeleteRemote removes the game's archive from the cloud and excludes the game
// from passes, otherwise the next one would upload the saves again. The record
// is replaced and every turn-on given with the catalog id goes with it, so a
// Steam game is off again. It works with the setting off: switching sync off
// must not leave the player unable to delete what is stored.
func (s *Service) DeleteRemote(gameID string) error {
	ctx, r, end, err := s.beginManual(false)
	if err != nil {
		return err
	}
	defer end()

	g, err := s.gameForOp(gameID)
	if err != nil {
		return err
	}
	if r.stateErr != nil {
		return r.stateErr
	}
	key := g.CanonicalGameID
	if err := s.commit(key, func(gs *gameState) { gs.DeletePending = true }); err != nil {
		return err
	}
	if err := s.client.DeleteSave(account.WithSaveSession(ctx, r.token), key); err != nil && !isNotFound(err) {
		return coded(err)
	}
	if err := s.excludeDeleted(key); err != nil {
		return err
	}
	s.record(g.ID, outcome{state: StateSkipped, code: uierr.Code(skipReason(g, gameState{Excluded: true}, false))})
	return nil
}

func (s *Service) excludeDeleted(key string) error {
	return s.commitState(func(st *syncState) bool {
		st.Games[key] = gameState{Excluded: true}
		st.turnOff(key)
		return true
	})
}

// Forget deletes every archive the account holds and the recorded state. It
// is for switching the setting off together with removal; it keeps going past
// a failed delete and returns what failed, leaving those games recorded.
func (s *Service) Forget() error {
	ctx, r, end, err := s.beginManual(false)
	if err != nil {
		return err
	}
	defer end()

	ctx = account.WithSaveSession(ctx, r.token)
	list, err := s.client.ListSaves(ctx)
	if err != nil {
		return coded(err)
	}
	// A lost reply can leave a Steam turn-on active after the archive is
	// gone. Record the batch before sending it, then drop confirmed keys.
	// An unreadable state already blocks sync and must stay untouched.
	if r.stateErr == nil && len(list.Games) > 0 {
		if err := s.commitState(func(st *syncState) bool {
			for _, g := range list.Games {
				record := st.Games[g.GameID]
				record.DeletePending = true
				st.Games[g.GameID] = record
			}
			return true
		}); err != nil {
			return err
		}
	}
	var errs []error
	failed := map[string]bool{}
	for _, g := range list.Games {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.client.DeleteSave(ctx, g.GameID); err != nil && !isNotFound(err) {
			failed[g.GameID] = true
			errs = append(errs, fmt.Errorf("%s: %w", g.GameID, err))
		}
	}
	if r.stateErr != nil {
		errs = append(errs, r.stateErr)
		return coded(errors.Join(errs...))
	}
	s.mu.Lock()
	known := map[string]bool{}
	for k := range s.state.Games {
		known[k] = true
	}
	for _, k := range s.state.SteamOn {
		known[k] = true
	}
	for k := range s.state.SteamHandOver {
		known[k] = true
	}
	keys := make([]string, 0, len(known))
	for k := range known {
		if !failed[k] {
			keys = append(keys, k)
		}
	}
	s.mu.Unlock()
	if err := s.drop(keys); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return coded(errors.Join(errs...))
	}
	s.mu.Lock()
	s.statuses = map[string]GameStatus{}
	s.usage.UsedBytes = 0
	s.usage.Games = nil
	s.mu.Unlock()
	s.record("", outcome{state: StateSkipped, code: codeRemoved})
	return nil
}
