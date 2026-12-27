package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/library"
	"typhon/internal/uierr"
)

// launchDuringRollback presses Play when the rollback registers the restored
// version, after both renames. Neither version holds the card's executable, so
// a launch the hold lets through stops at the missing file instead of
// preparing a real runtime.
type launchDuringRollback struct {
	*library.Service
	fail   error
	launch error
	held   bool
}

func (l *launchDuringRollback) ApplyInstalledUpdate(ctx context.Context, u library.InstalledUpdate) (library.Game, error) {
	game, err := l.Find(u.ID)
	if err != nil {
		return library.Game{}, err
	}
	l.held = l.FolderHeld(game.InstallDir)
	l.launch = l.PlayGame(u.ID) //nolint:contextcheck // the binding PlayGame takes no ctx; the player's press is what is simulated
	if l.fail != nil {
		return library.Game{}, l.fail
	}
	return l.Service.ApplyInstalledUpdate(ctx, u)
}

// A rollback renames the game's folder away and the previous version into
// its place: a launch in between is refused with library.updating, the game
// is not started, and once the rollback ends, done or failed, the hold is gone
// and a launch is no longer refused for it.
func TestRollbackHoldsItsGameAgainstALaunch(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail error
	}{
		{"done", nil},
		{"failed", errors.New("library persistence failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, "Game")
			previous := current + previousSuffix
			mkTree(t, current, "new")
			writeFile(t, current, "game.exe", "new executable")
			mkTree(t, previous, "old")
			lib, err := library.NewServiceAt(filepath.Join(root, "library.json"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := lib.ServiceShutdown(); err != nil {
					t.Errorf("library shutdown: %v", err)
				}
			})
			game, err := lib.RegisterInstalled(t.Context(), library.InstalledGame{
				Title: "Game", InstallDir: current,
				Executable: filepath.Join(current, "game.exe"),
				Version:    "2",
				Provenance: library.Provenance{ReleaseID: "r2", SourceID: "s", DistributionID: "d"},
			})
			if err != nil {
				t.Fatal(err)
			}
			s, err := newServiceAt(filepath.Join(root, "updates"), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.wg.Wait)
			probe := &launchDuringRollback{Service: lib, fail: tc.fail}
			s.library = probe
			s.downloads = newFakeDownloads()
			s.rollbacks[game.ID] = &Rollback{GameID: game.ID, Path: previous, InstallDir: current, Executable: filepath.Join(current, "old.exe"), Version: "1", ReleaseID: "r1", SourceID: "s", DistributionID: "d"}
			s.updates[game.ID] = &Update{GameID: game.ID}
			if err := s.persistRollbacksLocked(); err != nil {
				t.Fatal(err)
			}

			err = s.Rollback(t.Context(), game.ID)

			if tc.fail == nil && err != nil {
				t.Fatalf("rollback = %v", err)
			}
			if tc.fail != nil && !errors.Is(err, tc.fail) {
				t.Fatalf("rollback = %v, want the library's failure", err)
			}
			if readMarker(t, current) != "old" {
				t.Fatal("the launch was not pressed after the renames")
			}
			if code := uierr.Code(probe.launch); code != "library.updating" {
				t.Fatalf("launch during the rollback = %v, want library.updating", probe.launch)
			}
			if !probe.held {
				t.Fatal("the game's folder was not held during the rollback")
			}
			if lib.IsRunning(game.ID) {
				t.Fatal("a launch refused during the rollback left the game running or starting")
			}
			if lib.FolderHeld(current) {
				t.Fatal("the rollback left the game's folder held")
			}
			if code := uierr.Code(lib.PlayGame(game.ID)); code != "library.executable_missing" {
				t.Fatalf("launch after the rollback = %q, want it past the hold, stopped at the missing executable", code)
			}
		})
	}
}

// A rollback of a game launched after its own "is it running" check is
// refused by the hold with that check's words, before any rename, and leaves
// no hold, no journal and nothing busy behind.
func TestRollbackRefusesAGameLaunchedBeforeTheHold(t *testing.T) {
	h := newHarness(t)
	// Installed before the update: the recheck the update leaves running reads
	// the library, so it is not swapped afterwards.
	launcher := &launchesBeforeTheHold{fakeLibrary: h.library, skip: 1}
	h.service.library = launcher
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)

	err := h.service.Rollback(t.Context(), "local-1")

	if !errors.Is(err, errGameRunning) || uierr.Code(err) != "updates.game_running" {
		t.Fatalf("rollback of a game launched before the hold = %v, want updates.game_running", err)
	}
	h.library.mu.Lock()
	asked := launcher.asked
	h.library.mu.Unlock()
	if asked != 2 {
		t.Fatalf("library asked for %d hold(s), want the update's and the rollback's", asked)
	}
	if data, err := os.ReadFile(filepath.Join(h.installDir, "game.exe")); err != nil || string(data) != "new executable" {
		t.Fatalf("a refused rollback touched the installation: %q %v", data, err)
	}
	if left := h.library.holdsLeft(); left != 0 {
		t.Fatalf("%d library holds left", left)
	}
	noJournal(t, h)
	if h.service.Busy("local-1") {
		t.Fatal("the refused rollback left the game busy")
	}
	if !h.service.HasRollback("local-1") {
		t.Fatal("the refused rollback dropped the previous version")
	}
}
