package cloudsaves

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/library"
	"typhon/internal/uierr"
)

func gamesFor(st Status, gameID string) []GameStatus {
	var out []GameStatus
	for _, g := range st.Games {
		if g.GameID == gameID {
			out = append(out, g)
		}
	}
	return out
}

func wantListedConflict(t *testing.T, st Status, want *Conflict) {
	t.Helper()
	got := gamesFor(st, gameLocal)
	if len(got) != 1 || got[0].State != StateConflict || got[0].Conflict == nil {
		t.Fatalf("status games for %s = %+v, want one conflict with its details", gameLocal, got)
	}
	if !sameListedConflict(*got[0].Conflict, *want) {
		t.Fatalf("listed conflict = %+v, want the recorded %+v", *got[0].Conflict, *want)
	}
}

// sameListedConflict compares the times as instants: a time read from a file and
// the same time read back from the state file differ in their location, which
// == on the struct would count (it did on a Windows runner in UTC).
func sameListedConflict(a, b Conflict) bool {
	if !a.LocalUpdatedAt.Equal(b.LocalUpdatedAt) || !a.RemoteUpdatedAt.Equal(b.RemoteUpdatedAt) {
		return false
	}
	a.LocalUpdatedAt, b.LocalUpdatedAt = time.Time{}, time.Time{}
	a.RemoteUpdatedAt, b.RemoteUpdatedAt = time.Time{}, time.Time{}
	return a == b
}

// A conflict recorded in an earlier session is what the launch hook blocks
// on from the first Play: the status shows it from the start, with the
// details the dialog needs, without a pass and without the network.
func TestStatusListsAConflictRecordedEarlierBeforeAnyPass(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"cloud unreachable", func(h *harness) {
			h.client.listErr = &account.Error{Code: account.CodeNetwork}
			h.pass()
		}},
		{"cloud never asked", func(*harness) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			want := h.persisted(gameCloud).Conflict
			h.restart()
			calls := h.client.calls()
			tc.arm(h)

			st := h.svc.Status()

			wantListedConflict(t, st, want)
			if tc.name == "cloud never asked" && h.client.calls() != calls {
				t.Fatalf("%d cloud requests for the status, want none", h.client.calls()-calls)
			}
			if tc.name == "cloud unreachable" && st.Error != codeNetwork {
				t.Fatalf("status error = %q, want %s from the failed pass", st.Error, codeNetwork)
			}
			for _, ev := range h.drain() {
				if ev.GameID == gameLocal {
					t.Fatalf("event %+v: reading the status announces nothing", ev)
				}
			}
		})
	}
}

// The status follows the stored credential's account, as the launch gate
// does: another account's recorded conflict is not shown.
func TestStatusDoesNotListAnotherAccountsConflict(t *testing.T) {
	t.Run("conflict recorded for the other account", func(t *testing.T) {
		h := newHarness(t)
		writeTree(t, h.saves(), baseFiles)
		h.pass()
		st := syncState{DeviceID: "device", Games: map[string]gameState{
			gameCloud: {Conflict: &Conflict{LocalDigest: "local", RemoteDigest: "remote"}},
		}}
		if err := h.svc.store.save(otherAccount, st); err != nil {
			t.Fatalf("write the other account's state: %v", err)
		}
		h.restart()

		if got := gamesFor(h.svc.Status(), gameLocal); len(got) != 0 {
			t.Fatalf("status games = %+v, want none: the conflict belongs to another account", got)
		}
	})
	// The state of the account the session ran with stays in memory when the
	// stored credential changes without a restart: the status must not read
	// it for the new account. The gate does not hold the game either.
	for _, inMemory := range []bool{false, true} {
		t.Run(fmt.Sprintf("stored credential names another account, session unconfirmed, state in memory %v", inMemory), func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			h.restart()
			if inMemory {
				// A pass that loads the state and fails at the listing leaves
				// no status of the game: only the state holds the conflict.
				h.client.listErr = &account.Error{Code: account.CodeNetwork}
				h.pass()
			}
			h.setStored(otherAccount)
			h.setAccountErr(errors.New("account id is not bound to the session yet"))

			if got := gamesFor(h.svc.Status(), gameLocal); len(got) != 0 {
				t.Fatalf("status games = %+v, want none: the conflict belongs to %s", got, ownerID)
			}
			wantStarts(t, h.starting(gameLocal))
		})
	}
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"signed out", func(h *harness) { h.setToken("") }},
		{"credential rejected", func(h *harness) { h.setStored("") }},
		{"cloud saves off", func(h *harness) { h.setEnabled(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			h.restart()
			tc.arm(h)

			if got := gamesFor(h.svc.Status(), gameLocal); len(got) != 0 {
				t.Fatalf("status games = %+v, want none: the launch gate does not hold the game either", got)
			}
		})
	}
}

// Once a pass reaches the cloud the entry is the one the pass records: one
// entry, its details refreshed from the saves as they are now.
func TestPassAfterAListedConflictKeepsOneEntry(t *testing.T) {
	h := newHarness(t)
	h.recordConflict()
	h.restart()
	wantListedConflict(t, h.svc.Status(), h.persisted(gameCloud).Conflict)

	writeTree(t, h.saves(), map[string]string{"slot1.sav": "one, played even further", "profile/slot2.sav": "two"})
	h.pass()

	refreshed := h.persisted(gameCloud).Conflict
	if refreshed == nil || refreshed.LocalDigest == "" {
		t.Fatalf("persisted conflict = %+v, want it kept", refreshed)
	}
	wantListedConflict(t, h.svc.Status(), refreshed)
}

// The invariant behind the dialog: whenever the launch gate holds a game on
// its recorded conflict, the status lists that game as a conflict with the
// recorded details, whatever this session has seen of the game meanwhile.
func TestStatusListsEveryConflictTheLaunchGateBlocksOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"restarted, no pass", func(h *harness) { h.restart() }},
		{"restarted, the pass could not reach the cloud", func(h *harness) {
			h.restart()
			h.client.listErr = &account.Error{Code: account.CodeNetwork}
			h.pass()
		}},
		{"the pass failed for the game: saves folder unreadable", func(h *harness) {
			h.lib.mu.Lock()
			h.lib.results[gameLocal] = library.SavesResult{Unreadable: 1}
			h.lib.mu.Unlock()
			h.pass()
		}},
		{"the pass failed for the game: network lost during its download", func(h *harness) {
			writeTree(h.t, h.saves(), baseFiles)
			h.client.downloadErr = &account.Error{Code: account.CodeNetwork}
			h.pass()
		}},
		{"the pass skipped the game: saves folder not found", func(h *harness) {
			h.lib.mu.Lock()
			h.lib.results[gameLocal] = library.SavesResult{}
			h.lib.mu.Unlock()
			h.pass()
		}},
		{"the pass skipped the game: it was running", func(h *harness) {
			h.lib.setRunning(gameLocal, true)
			h.pass()
			h.lib.setRunning(gameLocal, false)
		}},
		{"stored credential names another account, the confirmed one holds the conflict", func(h *harness) {
			h.restart()
			h.setStored(otherAccount)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			h.open()
			limitLaunch(h, time.Minute)
			tc.arm(h)
			recorded := h.persisted(gameCloud).Conflict
			if recorded == nil {
				t.Fatal("setup: the conflict is no longer recorded")
			}

			st := h.svc.Status()
			wantBlock(t, h.starting(gameLocal), wantConflictCode)

			wantListedConflict(t, st, recorded)
		})
	}
}

// A pass records what it found for a game; the listing only adds the
// recorded conflict over what does not show it.
func TestPassOutcomesOfAConflictedGameStayAsRecorded(t *testing.T) {
	h := newHarness(t)
	h.recordConflict()
	h.open()
	h.lib.mu.Lock()
	h.lib.results[gameLocal] = library.SavesResult{Unreadable: 1}
	h.lib.mu.Unlock()

	h.pass()

	evs := eventsFor(h.drain(), gameLocal)
	if len(evs) != 1 || evs[0].Status != StateFailed || evs[0].Code != codeSavesUnread {
		t.Fatalf("events = %+v, want the pass's one failed %s", evs, codeSavesUnread)
	}
	if err := h.svc.SyncNow(gameLocal); uierr.Code(err) != codeSavesUnread {
		t.Fatalf("SyncNow = %v, want %s as the pass records it", err, codeSavesUnread)
	}
}

// The gate lets every entry of a duplicated catalog id start, so the
// listing does not show their recorded conflict; a pass reports them as
// duplicates, as before.
func TestStatusDoesNotListAConflictOfADuplicatedGame(t *testing.T) {
	h := newHarness(t)
	h.recordConflict()
	writeTree(t, h.addGame("local-2", gameCloud), baseFiles)
	h.restart()

	for _, id := range []string{gameLocal, "local-2"} {
		if got := gamesFor(h.svc.Status(), id); len(got) != 0 {
			t.Fatalf("status games for %s = %+v, want none: the gate lets a duplicated game start", id, got)
		}
		wantStarts(t, h.starting(id))
	}

	h.pass()
	for _, id := range []string{gameLocal, "local-2"} {
		if g := h.status(id); g.State != StateSkipped || g.Code != codeDuplicate || g.Conflict != nil {
			t.Fatalf("status of %s after a pass = %+v, want skipped %s", id, g, codeDuplicate)
		}
	}
}

// A game the passes leave alone shows why on its page before any pass has
// reached it, as the pass would record it, without asking the cloud; once
// the pass reaches it the game keeps one entry.
func TestStatusListsAGameLeftAloneBeforeAnyPass(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
		code string
	}{
		{"steam game never synced", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
		}, wantSteamOff},
		{"steam game never synced, restarted", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
			h.restart()
		}, wantSteamOff},
		{"steam game synced before, never turned on", func(h *harness) {
			writeTree(h.t, h.saves(), baseFiles)
			h.pass()
			h.markExternal(gameLocal, library.ProviderSteam)
			h.restart()
		}, wantSteamOff},
		{"cloud copy deleted, restarted", func(h *harness) {
			writeTree(h.t, h.saves(), baseFiles)
			h.pass()
			if err := h.svc.DeleteRemote(gameLocal); err != nil {
				h.t.Fatalf("DeleteRemote: %v", err)
			}
			h.restart()
		}, codeExcluded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.open()
			tc.arm(h)
			h.drain()
			calls := h.client.calls()

			got := gamesFor(h.svc.Status(), gameLocal)

			if len(got) != 1 || got[0].State != StateSkipped || got[0].Code != tc.code || got[0].Message == "" {
				t.Fatalf("status games for %s = %+v, want one skipped %s with a message", gameLocal, got, tc.code)
			}
			if n := h.client.calls() - calls; n != 0 {
				t.Fatalf("%d cloud requests for the status, want none", n)
			}
			if evs := eventsFor(h.drain(), gameLocal); len(evs) != 0 {
				t.Fatalf("events = %+v: reading the status announces nothing", evs)
			}

			h.pass()
			got = gamesFor(h.svc.Status(), gameLocal)
			if len(got) != 1 || got[0].State != StateSkipped || got[0].Code != tc.code {
				t.Fatalf("status games after a pass = %+v, want one skipped %s", got, tc.code)
			}
		})
	}
}

// Only a game a pass would leave alone is listed ahead of the pass.
func TestStatusListsNoOtherGameBeforeAnyPass(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"steam game the player turned on", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
			st := syncState{DeviceID: "device", Games: map[string]gameState{gameCloud: {}}, SteamOn: map[string]string{gameLocal: gameCloud}}
			if err := h.svc.store.save(ownerID, st); err != nil {
				h.t.Fatalf("write the state: %v", err)
			}
			h.restart()
		}},
		{"steam game turned on by version 1, not yet handed over", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
			st := syncState{DeviceID: "device", Games: map[string]gameState{gameCloud: {}}, SteamHandOver: map[string]bool{gameCloud: true}}
			if err := h.svc.store.save(ownerID, st); err != nil {
				h.t.Fatalf("write the state: %v", err)
			}
			h.restart()
		}},
		{"game not from steam", func(*harness) {}},
		{"steam game uninstalled", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
			h.markGame(gameLocal, true, false)
		}},
		{"steam game sharing its catalog id", func(h *harness) {
			h.markExternal(gameLocal, library.ProviderSteam)
			h.addGame("local-2", gameCloud)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			tc.arm(h)

			if got := gamesFor(h.svc.Status(), gameLocal); len(got) != 0 {
				t.Fatalf("status games for %s = %+v, want none before a pass", gameLocal, got)
			}
		})
	}
}

// What a pass recorded for the game this session stays over what its record
// says now.
func TestPassEntryStaysOverAGameLeftAloneByItsRecord(t *testing.T) {
	h := newHarness(t)
	h.lib.mu.Lock()
	h.lib.results[gameLocal] = library.SavesResult{Unreadable: 1}
	h.lib.mu.Unlock()
	h.pass()
	h.markExternal(gameLocal, library.ProviderSteam)

	got := gamesFor(h.svc.Status(), gameLocal)

	if len(got) != 1 || got[0].State != StateFailed || got[0].Code != codeSavesUnread {
		t.Fatalf("status games for %s = %+v, want the pass's one failed %s", gameLocal, got, codeSavesUnread)
	}
}

func TestStatusListsNoGameLeftAloneWhileCloudSavesCannotRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		arm  func(h *harness)
	}{
		{"signed out", func(h *harness) { h.setToken("") }},
		{"credential rejected", func(h *harness) { h.setStored("") }},
		{"cloud saves off", func(h *harness) { h.setEnabled(false) }},
		{"state unreadable", func(h *harness) {
			if err := os.WriteFile(h.svc.store.path(ownerID), []byte("{not json"), 0o600); err != nil {
				h.t.Fatalf("write the state: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.markExternal(gameLocal, library.ProviderSteam)
			tc.arm(h)

			if got := gamesFor(h.svc.Status(), gameLocal); len(got) != 0 {
				t.Fatalf("status games for %s = %+v, want none", gameLocal, got)
			}
		})
	}
}

func TestStatusForgetsThePreviousSessionBeforeANewPass(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(h *harness)
	}{
		{"sign out", func(h *harness) { h.setToken("") }},
		{"credential rejected", func(h *harness) { h.setStored("") }},
		{"switch", func(h *harness) {
			h.setToken("other")
			h.setStored(otherAccount)
			h.setAccountErr(errors.New("not confirmed yet"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.recordConflict()
			h.client.listErr = &account.Error{Code: account.CodeNetwork}
			h.pass()
			before := h.svc.Status()
			wantListedConflict(t, before, h.recorded(gameCloud).Conflict)
			if before.Error == "" || before.UsedBytes == 0 {
				t.Fatal("need a previous error and usage")
			}
			tc.change(h)
			if got := h.svc.Status(); len(got.Games) != 0 || got.UsedBytes != 0 || got.QuotaBytes != 0 || got.MaxBytes != 0 || got.Error != "" {
				t.Fatalf("previous session leaked into status: %+v", got)
			}
		})
	}
}

func TestGameEventNamesTheAccountThatSynced(t *testing.T) {
	h := newHarness(t)
	writeTree(t, h.saves(), baseFiles)
	h.pass()
	events := h.drain()
	if len(events) != 1 || events[0].AccountID != ownerID {
		t.Fatalf("event should be bound to %s, got %+v", ownerID, events)
	}
}

func TestManualListingRestoresAccountBeforeConflict(t *testing.T) {
	for _, pending := range []bool{true, false} {
		t.Run(fmt.Sprintf("pending=%v", pending), func(t *testing.T) {
			h := newHarness(t)
			writeTree(t, h.saves(), baseFiles)
			h.pass()
			writeTree(t, h.saves(), changedBase)
			h.seedRemote(otherDevice, "other-device")
			if pending {
				h.setAccountErr(errors.New("not bound yet"))
			} else {
				h.client.listErr = &account.Error{Code: account.CodeNetwork}
			}
			h.pass()
			h.setAccountErr(nil)
			h.open()
			h.client.listErr = &account.Error{Code: account.CodeNetwork}
			if err := h.svc.SyncNow(gameLocal); err == nil {
				t.Fatal("expected listing to fail")
			}
			if st := h.svc.Status(); st.Pending != pending || (!pending && st.Error != codeNetwork) {
				t.Fatalf("failed request cleared the account status: %+v", st)
			}
			h.drain()
			h.client.listErr = nil
			if err := h.svc.SyncNow(gameLocal); err != nil {
				t.Fatal(err)
			}
			st := h.svc.Status()
			if st.Pending || st.Error != "" {
				t.Fatalf("account still offline after a successful listing: %+v", st)
			}
			wantListedConflict(t, st, h.recorded(gameCloud).Conflict)
			got := h.drain()
			if len(got) != 2 || got[0].GameID != "" || got[0].Status != StateSynced ||
				got[1].GameID != gameLocal || got[1].Status != StateConflict {
				t.Fatalf("want account recovery then game conflict, got %+v", got)
			}
		})
	}
}
