package cloudsaves

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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
	if h.svc.steamTurnedOn(gameLocal) {
		t.Fatal("memory kept the turn-on after the write failed")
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

// A completed sync is not the player's turn-on: a Steam game synced before
// the rule, with no turn-on recorded, waits for the player like any other,
// and Sync now turns it on.
func TestSteamGameSyncedBeforeWaitsForThePlayer(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	h.markExternal(gameLocal, library.ProviderSteam)
	h.restart()

	writeTree(t, h.saves(), changedBase)
	h.pass()

	if len(h.client.uploads) != 1 {
		t.Fatalf("%d uploads, want the change left alone", len(h.client.uploads))
	}
	h.wantSteamOff()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if len(h.client.uploads) != 2 {
		t.Fatalf("%d uploads, want the change synced once turned on", len(h.client.uploads))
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

const steamEntry = "steam-1"

// replaceWithSteamEntry takes gameLocal out of the library and adds a Steam
// entry id of the same catalog game holding files, as a player who removed
// one copy and imported the game from Steam would.
func (h *harness) replaceWithSteamEntry(id string, files map[string]string) string {
	h.t.Helper()
	h.removeGame(gameLocal)
	saves := h.addGame(id, gameCloud)
	h.markExternal(id, library.ProviderSteam)
	writeTree(h.t, saves, files)
	return saves
}

func (h *harness) wantOff(id string) {
	h.t.Helper()
	if got := h.status(id); got.State != StateSkipped || got.Code != wantSteamOff {
		h.t.Fatalf("%s status = %+v, want skipped %s", id, got, wantSteamOff)
	}
}

func (h *harness) uploadsOf(key string) int {
	h.client.mu.Lock()
	defer h.client.mu.Unlock()
	n := 0
	for _, up := range h.client.uploads {
		if up.key == key {
			n++
		}
	}
	return n
}

// The player turns sync on for one library entry. Another entry of the same
// catalog game that synced, here a copy installed apart from Steam and then
// removed, does not turn on the Steam entry that took its place: the pass,
// the launch, the status and the manual transfers all leave it alone.
func TestSteamEntryIsOffAfterAnotherEntryOfTheGameSynced(t *testing.T) {
	h := newHarness(t)
	h.open()
	h.recordConflict()
	if st := h.recorded(gameCloud); st.SyncedAt.IsZero() || st.Conflict == nil {
		t.Fatalf("setup: record %+v, want a sync and a conflict", st)
	}
	saves := h.replaceWithSteamEntry(steamEntry, changedBase)
	limitLaunch(h, time.Minute)
	h.drain()
	calls := h.client.calls()
	up, down := h.client.transfers()
	before := h.stateBytes()

	h.wantOff(steamEntry)
	if err := h.starting(steamEntry); err != nil {
		t.Fatalf("SessionStarting = %v, want nil", err)
	}
	if n := h.client.calls() - calls; n != 0 {
		t.Fatalf("launch made %d cloud requests, want none", n)
	}
	if err := h.svc.AllowLaunchOnce(steamEntry); uierr.Code(err) != codeNoConflict {
		t.Fatalf("AllowLaunchOnce = %v, want %s", err, codeNoConflict)
	}
	h.pass()
	h.wantOff(steamEntry)
	if err := h.svc.PullRemote(steamEntry); uierr.Code(err) != wantSteamOff {
		t.Fatalf("PullRemote = %v, want %s", err, wantSteamOff)
	}
	for _, keepLocal := range []bool{true, false} {
		if err := h.svc.ResolveConflict(steamEntry, keepLocal); uierr.Code(err) != wantSteamOff {
			t.Fatalf("ResolveConflict(keepLocal %v) = %v, want %s", keepLocal, err, wantSteamOff)
		}
	}

	if u, d := h.client.transfers(); u != up || d != down {
		t.Fatalf("uploads %d downloads %d after the swap, want none", u-up, d-down)
	}
	if got := readTree(t, saves); !mapsEqual(got, changedBase) {
		t.Fatalf("saves changed to %v", got)
	}
	if got := h.stateBytes(); string(got) != string(before) {
		t.Fatalf("state file changed:\n%s", got)
	}

	if err := h.svc.SyncNow(steamEntry); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if got := h.status(steamEntry); got.State != StateConflict {
		t.Fatalf("status = %+v, want the recorded conflict once turned on", got)
	}
}

// A turn-on belongs to the entry it was given for: a new Steam entry of the
// same catalog game that replaces it starts off, also after a restart, until
// the player turns it on.
func TestSteamEntryThatReplacedATurnedOnEntryIsOff(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	saves := h.replaceWithSteamEntry("steam-2", changedBase)
	limitLaunch(h, time.Minute)

	h.pass()
	h.wantOff("steam-2")
	h.restart()
	h.pass()
	h.wantOff("steam-2")
	calls := h.client.calls()
	if err := h.starting("steam-2"); err != nil {
		t.Fatalf("SessionStarting = %v, want nil", err)
	}
	if n := h.client.calls() - calls; n != 0 {
		t.Fatalf("launch made %d cloud requests, want none", n)
	}
	if n := len(h.client.uploads); n != 1 {
		t.Fatalf("%d uploads, want only the first entry's", n)
	}

	if err := h.svc.SyncNow("steam-2"); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	writeTree(t, saves, otherDevice)
	h.pass()
	if n := len(h.client.uploads); n != 3 {
		t.Fatalf("%d uploads, want the new entry synced once turned on and kept on", n)
	}
	if got := h.status("steam-2"); got.State != StateSynced {
		t.Fatalf("status = %+v, want synced", got)
	}
}

// Uninstalling a Steam game keeps its library entry, and with it the
// player's turn-on: the game syncs again once it is back.
func TestSteamEntryKeepsItsTurnOnAcrossAReinstall(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	h.markGame(gameLocal, true, false)
	h.pass()
	h.markGame(gameLocal, false, false)
	h.restart()
	writeTree(t, h.saves(), changedBase)
	h.pass()

	if n := len(h.client.uploads); n != 2 {
		t.Fatalf("%d uploads, want the reinstalled game synced", n)
	}
}

// The turn-on was given for the entry's saves and one cloud copy: an entry
// matched anew to another catalog game is off for that game's copy.
func TestSteamEntryMatchedToAnotherGameIsOff(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}

	h.rematch(gameLocal, "cloud-other")
	h.pass()

	if n := h.uploadsOf("cloud-other"); n != 0 {
		t.Fatalf("%d uploads of the other game, want none", n)
	}
	h.wantSteamOff()
}

// Version 1 recorded the turn-on per catalog game, and only Sync now on a
// Steam entry wrote it. It carries over to the one Steam entry of that game
// and to no later one; a game synced without a turn-on starts off.
func TestVersion1TurnOnCarriesOverToItsSteamEntryOnly(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	writeTree(t, h.addGame("typhon-2", "cloud-2"), baseFiles)
	h.markExternal("typhon-2", library.ProviderSteam)
	digest := contractDigest(baseFiles)
	v1 := `{"version":1,"data":{"deviceId":"device-1","games":{` +
		`"cloud-1":{"localDigest":"","remoteDigest":"","syncedAt":"0001-01-01T00:00:00Z","steamOptIn":true},` +
		`"cloud-2":{"localDigest":"` + digest + `","remoteDigest":"` + digest + `","syncedAt":"2026-10-01T00:00:00Z"}}}}`
	if err := os.WriteFile(h.svc.store.path(ownerID), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}

	h.open()
	h.pass()

	if n := h.uploadsOf(gameCloud); n != 1 {
		t.Fatalf("%d uploads of %s, want the turned-on game synced", n, gameCloud)
	}
	if n := h.uploadsOf("cloud-2"); n != 0 {
		t.Fatalf("%d uploads of cloud-2, want a game synced without a turn-on left off", n)
	}
	h.wantOff("typhon-2")
	var doc struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(h.stateBytes(), &doc); err != nil || doc.Version != 2 {
		t.Fatalf("state file version %d (err %v), want it rewritten at 2", doc.Version, err)
	}

	h.replaceWithSteamEntry("steam-2", changedBase)
	h.restart()
	h.pass()
	h.wantOff("steam-2")
	if n := h.uploadsOf(gameCloud); n != 1 {
		t.Fatalf("%d uploads of %s, want none from the entry that replaced it", n, gameCloud)
	}
}

// With an older entry of the game uninstalled, the turn-on goes to the one
// installed; the older entry, back later in place of it, starts off.
func TestVersion1TurnOnGoesToTheInstalledSteamEntry(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	old := h.addGame("steam-old", gameCloud)
	h.markExternal("steam-old", library.ProviderSteam)
	h.markGame("steam-old", true, false)
	v1 := `{"version":1,"data":{"deviceId":"device-1","games":{"cloud-1":{"syncedAt":"0001-01-01T00:00:00Z","steamOptIn":true}}}}`
	if err := os.WriteFile(h.svc.store.path(ownerID), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open()

	h.pass()
	if n := h.uploadsOf(gameCloud); n != 1 {
		t.Fatalf("%d uploads, want the installed entry synced", n)
	}
	h.removeGame(gameLocal)
	h.markGame("steam-old", false, false)
	writeTree(t, old, changedBase)
	h.pass()
	h.wantOff("steam-old")
	if n := h.uploadsOf(gameCloud); n != 1 {
		t.Fatalf("%d uploads, want none from the older entry", n)
	}
}

// A version 1 file the migration cannot read fails the load like any broken
// state: nothing is synced and the bytes stay as they were.
func TestVersion1StateTheMigrationCannotReadIsLeftAsItIs(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	broken := []byte(`{"version":1,"data":{"deviceId":"device-1","games":{"cloud-1":{"steamOptIn":"yes"}}}}`)
	if err := os.WriteFile(h.svc.store.path(ownerID), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	h.open()

	h.pass()

	if n := h.client.calls(); n != 0 {
		t.Fatalf("%d cloud requests on an unreadable state, want none", n)
	}
	if got := h.stateBytes(); string(got) != string(broken) {
		t.Fatalf("state file rewritten:\n%s", got)
	}
	if st := h.svc.Status(); st.Error != codeStateBroken {
		t.Fatalf("status error = %q, want %s", st.Error, codeStateBroken)
	}
	if err := h.svc.SyncNow(gameLocal); uierr.Code(err) != codeStateBroken {
		t.Fatalf("SyncNow = %v, want %s", err, codeStateBroken)
	}
}

// Removing everything from the cloud takes the turn-ons with it, as it took
// the records that held them before.
func TestForgetTurnsASteamGameOffAgain(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	h.open()
	if err := h.svc.SyncNow(gameLocal); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}

	if err := h.svc.Forget(); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	h.pass()

	if n := len(h.client.uploads); n != 1 {
		t.Fatalf("%d uploads, want none after Forget", n-1)
	}
	h.wantSteamOff()
}

// While a version 1 turn-on waits for its entry it counts for the heir only.
// Two uninstalled Steam entries leave it waiting; once one is installed it
// is that one's, and the launch hook of the other, reached before any pass
// writes the hand-over, asks the cloud nothing.
func TestVersion1TurnOnWaitingForItsEntryCountsForTheHeirOnly(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	writeTree(t, h.addGame("steam-other", gameCloud), changedBase)
	h.markExternal("steam-other", library.ProviderSteam)
	h.markGame(gameLocal, true, false)
	h.markGame("steam-other", true, false)
	v1 := `{"version":1,"data":{"deviceId":"device-1","games":{"cloud-1":{"syncedAt":"0001-01-01T00:00:00Z","steamOptIn":true}}}}`
	if err := os.WriteFile(h.svc.store.path(ownerID), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open()
	limitLaunch(h, time.Minute)

	h.pass()
	h.markGame(gameLocal, false, false)
	calls := h.client.calls()
	if err := h.starting("steam-other"); err != nil {
		t.Fatalf("SessionStarting = %v, want nil", err)
	}
	if n := h.client.calls() - calls; n != 0 {
		t.Fatalf("launch of the other entry before the pass made %d cloud requests, want none", n)
	}
	h.pass()

	if n := h.uploadsOf(gameCloud); n != 1 {
		t.Fatalf("%d uploads, want the installed entry synced", n)
	}
	if got := h.status(gameLocal); got.State != StateSynced {
		t.Fatalf("status = %+v, want synced", got)
	}
	calls = h.client.calls()
	if err := h.starting("steam-other"); err != nil {
		t.Fatalf("SessionStarting = %v, want nil", err)
	}
	if n := h.client.calls() - calls; n != 0 {
		t.Fatalf("launch of the other entry made %d cloud requests, want none", n)
	}
	h.markGame(gameLocal, true, false)
	h.markGame("steam-other", false, false)
	h.pass()
	h.wantOff("steam-other")
}

// The launch check decides again under opMu from the state as it is then:
// a waiting turn-on that lost its heir while the listing ran (a second
// Steam entry of the game came in) no longer lets the check replace the
// saves.
func TestLaunchCheckDecidesTheTurnOnAgainBeforeItDownloads(t *testing.T) {
	h := newHarness(t)
	h.markExternal(gameLocal, library.ProviderSteam)
	writeTree(t, h.saves(), baseFiles)
	digest := contractDigest(baseFiles)
	st := syncState{
		DeviceID:      "device-1",
		Games:         map[string]gameState{gameCloud: {LocalDigest: digest, RemoteDigest: digest, SyncedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}},
		SteamHandOver: map[string]bool{gameCloud: true},
	}
	if err := h.svc.store.save(ownerID, st); err != nil {
		t.Fatalf("write the state: %v", err)
	}
	h.seedRemote(otherDevice, "other-device")
	h.open()
	limitLaunch(h, time.Minute)
	release := h.client.hold(listKey)
	defer release()

	done := h.startingAsync(context.Background(), gameLocal)
	h.client.waitHeld(t, listKey)
	h.addGame("steam-2", gameCloud)
	h.markExternal("steam-2", library.ProviderSteam)
	release()

	if err := await(t, done, "SessionStarting"); err != nil {
		t.Fatalf("SessionStarting = %v, want nil", err)
	}
	if _, down := h.client.transfers(); down != 0 {
		t.Fatalf("%d downloads, want none for an entry no longer turned on", down)
	}
	if got := readTree(t, h.saves()); !mapsEqual(got, baseFiles) {
		t.Fatalf("saves changed to %v", got)
	}
}
