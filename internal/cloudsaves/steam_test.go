package cloudsaves

import (
	"context"
	"errors"
	"testing"
	"time"

	"typhon/internal/library"
	"typhon/internal/uierr"
)

const wantSteamOff = "cloud.steam_off"

// steamGame leaves gameLocal a game imported from Steam with saves on this
// device and, from another device, a different copy in the cloud.
func (h *harness) steamGame() {
	h.t.Helper()
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(h.t, h.saves(), baseFiles)
	h.seedRemote(otherDevice, "other-device")
}

func (h *harness) wantNoTransfers(what string) {
	h.t.Helper()
	if up, down := h.client.transfers(); up != 0 || down != 0 {
		h.t.Fatalf("%s: uploads %d downloads %d, want none", what, up, down)
	}
}

func (h *harness) wantSteamOff() {
	h.t.Helper()
	if got := h.status(gameLocal); got.State != StateSkipped || got.Code != wantSteamOff {
		h.t.Fatalf("status = %+v, want skipped %s", got, wantSteamOff)
	}
}

// Steam keeps its own cloud for most of its games: a second copy here would
// fight it, so the launcher leaves a Steam game alone until the player turns
// sync on for it.
func TestPassLeavesASteamGameAloneUntilThePlayerTurnsItOn(t *testing.T) {
	h := newHarness(t)
	h.steamGame()

	h.pass()
	h.pass()

	h.wantNoTransfers("passes over a Steam game")
	h.wantSteamOff()
	if st := h.recorded(gameCloud); st.Conflict != nil {
		t.Fatalf("a conflict was recorded for a game left alone: %+v", st)
	}
	if got := readTree(t, h.saves()); !mapsEqual(got, baseFiles) {
		t.Fatalf("saves changed to %v", got)
	}
	for _, ev := range h.drain() {
		if ev.Status == StateFailed || ev.Status == StateConflict {
			t.Fatalf("event %+v for a game left alone", ev)
		}
	}
}

// A launch of such a game asks the cloud nothing, as for an excluded game;
// so does one with a conflict recorded before it was ever synced.
func TestLaunchOfASteamGameThatIsOffAsksTheCloudNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"newer copy in the cloud", func(h *harness) { h.steamGame() }},
		{"conflict recorded before any sync", func(h *harness) {
			writeTree(h.t, h.saves(), baseFiles)
			h.seedRemote(otherDevice, "other-device")
			h.pass()
			if h.recorded(gameCloud).Conflict == nil {
				h.t.Fatal("setup: the pass recorded no conflict")
			}
			h.markExternal(gameLocal, library.ProviderSteam)
			h.restart()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.open()
			tc.arm(h)
			limitLaunch(h, time.Minute)
			h.drain()
			calls := h.client.calls()
			before := h.stateBytes()

			err := h.starting(gameLocal)

			if err != nil {
				t.Fatalf("SessionStarting = %v, want nil", err)
			}
			if n := h.client.calls() - calls; n != 0 {
				t.Fatalf("%d cloud requests, want none", n)
			}
			if got := readTree(t, h.saves()); !mapsEqual(got, baseFiles) {
				t.Fatalf("saves changed to %v", got)
			}
			if got := h.stateBytes(); string(got) != string(before) {
				t.Fatalf("state file changed:\n%s", got)
			}
			for _, g := range h.svc.Status().Games {
				if g.GameID == gameLocal && g.State == StateConflict {
					t.Fatalf("status shows a conflict for a game left alone: %+v", g)
				}
			}
			if err := h.svc.AllowLaunchOnce(gameLocal); uierr.Code(err) != codeNoConflict {
				t.Fatalf("AllowLaunchOnce = %v, want %s", err, codeNoConflict)
			}
		})
	}
}

// A pass that does not reach the game, nudged for another one, does not put
// back on the status a conflict recorded before the game was ever synced.
func TestPassForAnotherGameShowsNoConflictOfASteamGameThatIsOff(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.addGame("typhon-2", "cloud-2"), baseFiles)
	writeTree(t, h.saves(), baseFiles)
	h.seedRemote(otherDevice, "other-device")
	h.pass()
	if h.recorded(gameCloud).Conflict == nil {
		t.Fatal("setup: the pass recorded no conflict")
	}
	h.markExternal(gameLocal, library.ProviderSteam)
	h.restart()

	h.svc.pass(context.Background(), map[string]struct{}{"typhon-2": {}})

	for _, g := range h.svc.Status().Games {
		if g.GameID == gameLocal && g.State == StateConflict {
			t.Fatalf("status shows a conflict for a game left alone: %+v", g)
		}
	}
}

// The player's "turn on" is Sync now: it records the choice and syncs the
// game. The choice holds even when that first sync has nothing to send yet,
// and survives a restart.
func TestSyncNowTurnsASteamGameOn(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	h.open()
	h.pass()
	h.wantSteamOff()

	if err := h.svc.SyncNow(gameLocal); uierr.Code(err) != codeEmpty {
		t.Fatalf("SyncNow = %v, want %s for a game with no saves yet", err, codeEmpty)
	}
	h.restart()
	writeTree(t, h.saves(), baseFiles)
	h.pass()

	if len(h.client.uploads) != 1 {
		t.Fatalf("%d uploads, want the choice kept across a restart", len(h.client.uploads))
	}
	writeTree(t, h.saves(), changedBase)
	h.pass()
	if len(h.client.uploads) != 2 {
		t.Fatalf("%d uploads, want the next pass to sync the change", len(h.client.uploads))
	}
	if got := h.status(gameLocal); got.State != StateSynced {
		t.Fatalf("status = %+v, want synced", got)
	}
}

func TestSyncNowSyncsASteamGameThatIsOff(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()

	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}

	if len(h.client.uploads) != 1 {
		t.Fatalf("%d uploads, want the game synced", len(h.client.uploads))
	}
	if got := h.status(gameLocal); got.State != StateSynced {
		t.Fatalf("status = %+v, want synced", got)
	}
}

// A choice that could not be written is not made: the game stays off in
// memory and on disk, and the player learns why.
func TestSteamOptInThatCannotBeSavedLeavesTheGameOff(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	realWrite := h.svc.store.write
	h.svc.store.write = func(string, int, any) error { return errors.New("disk full") }

	if err := h.svc.SyncNow(gameLocal); err == nil {
		t.Fatal("SyncNow reported success although the choice was not saved")
	}

	h.wantNoTransfers("SyncNow whose choice was not saved")
	if st := h.recorded(gameCloud); st != (gameState{}) {
		t.Fatalf("memory kept %+v after the write failed", st)
	}
	if got := h.stateBytes(); got != nil {
		t.Fatalf("state file written:\n%s", got)
	}
	h.svc.store.write = realWrite
	h.pass()
	h.wantNoTransfers("pass after the failed choice")
	h.wantSteamOff()
}

// Deleting the cloud copy takes the choice with it: the game is off again
// until the player turns it on once more.
func TestDeleteRemoteTurnsASteamGameOffAgain(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}

	if err := h.svc.DeleteRemote(gameLocal); err != nil {
		t.Fatalf("DeleteRemote: %v", err)
	}
	h.wantSteamOff()
	writeTree(t, h.saves(), changedBase)
	h.pass()

	if len(h.client.uploads) != 1 {
		t.Fatalf("%d uploads, want none after the delete", len(h.client.uploads)-1)
	}
	if _, ok := h.client.remoteOf(gameCloud); ok {
		t.Fatal("the deleted archive came back")
	}
	h.wantSteamOff()

	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if len(h.client.uploads) != 2 {
		t.Fatal("turning sync on again did not sync the game")
	}
}

// A Steam game this account already synced on this device keeps syncing.
func TestSteamGameSyncedBeforeKeepsSyncing(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	h.markExternal(gameLocal, library.ProviderSteam)
	h.restart()

	writeTree(t, h.saves(), changedBase)
	h.pass()

	if len(h.client.uploads) != 2 {
		t.Fatalf("%d uploads, want the change synced", len(h.client.uploads))
	}
	if got := h.status(gameLocal); got.State != StateSynced {
		t.Fatalf("status = %+v, want synced", got)
	}
}

func TestGamesNotFromSteamAreSyncedWithoutAsking(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderGOG)
	writeTree(t, h.saves(), baseFiles)
	writeTree(t, h.addGame("typhon-2", "cloud-2"), baseFiles)

	h.pass()

	if len(h.client.uploads) != 2 {
		t.Fatalf("%d uploads, want both games synced", len(h.client.uploads))
	}
	for _, id := range []string{gameLocal, "typhon-2"} {
		if got := h.status(id); got.State != StateSynced {
			t.Fatalf("%s status = %+v, want synced", id, got)
		}
	}
}

// Take from cloud and conflict resolution would complete a sync and with it
// switch the game on behind the player's back: they refuse a Steam game that
// is off and touch nothing.
func TestManualTransfersRefuseASteamGameThatIsOff(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.seedRemote(otherDevice, "other-device")
	h.pass()
	if h.recorded(gameCloud).Conflict == nil {
		t.Fatal("setup: the pass recorded no conflict")
	}
	h.markExternal(gameLocal, library.ProviderSteam)
	h.open()
	before := h.stateBytes()

	if err := h.svc.PullRemote(gameLocal); uierr.Code(err) != wantSteamOff {
		t.Fatalf("PullRemote = %v, want %s", err, wantSteamOff)
	}
	for _, keepLocal := range []bool{true, false} {
		if err := h.svc.ResolveConflict(gameLocal, keepLocal); uierr.Code(err) != wantSteamOff {
			t.Fatalf("ResolveConflict(keepLocal %v) = %v, want %s", keepLocal, err, wantSteamOff)
		}
	}

	h.wantNoTransfers("manual transfers of a game that is off")
	if got := readTree(t, h.saves()); !mapsEqual(got, baseFiles) {
		t.Fatalf("saves changed to %v", got)
	}
	if got := h.stateBytes(); string(got) != string(before) {
		t.Fatalf("state file changed:\n%s", got)
	}
}
