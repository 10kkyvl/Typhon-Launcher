package updates

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"typhon/internal/handoffgate"
	"typhon/internal/library"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func writeHeldBackUpdates(t *testing.T) (dir, path string, orig []byte) {
	t.Helper()
	dir = t.TempDir()
	if err := newStore(dir).saveUpdates([]Update{{GameID: "g1"}}); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "updates.json")
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return dir, path, orig
}

func assertUpdatesUntouched(t *testing.T, path string, orig []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(orig) {
		t.Fatalf("updates.json = %s\nwant it untouched %s", got, orig)
	}
}

func TestHeldBackUpdatesShutdownKeepsTheList(t *testing.T) {
	dir, path, orig := writeHeldBackUpdates(t)
	s, err := newServiceAt(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	handoffgate.Arm()
	t.Cleanup(handoffgate.Open)
	ctx, cancel := context.WithCancel(t.Context())
	if err := s.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := s.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	assertUpdatesUntouched(t, path, orig)
}

// A check asked for from the successor's window before the start ran would
// save a list holding only that game over the user's.
func TestHeldBackUpdatesRefuseChanges(t *testing.T) {
	h := newHarness(t)
	if err := newStore(h.configDir).saveUpdates([]Update{{GameID: "other"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(h.configDir, "updates.json")
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	handoffgate.Arm()
	t.Cleanup(handoffgate.Open)
	if err := h.service.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.CheckGame("local-1"); err == nil {
		t.Error("CheckGame on a held-back service = nil, want a refusal")
	}
	if err := h.service.PreparePlan("local-1"); err == nil {
		t.Error("PreparePlan on a held-back service = nil, want a refusal")
	}
	h.service.HandleSessionEnded("local-1", 3600)
	if err := h.service.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	assertUpdatesUntouched(t, path, orig)
}

func TestUnstartedUpdatesShutdownKeepsTheList(t *testing.T) {
	dir, path, orig := writeHeldBackUpdates(t)
	s, err := newServiceAt(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	assertUpdatesUntouched(t, path, orig)
}

type heldRollbackLibrary struct {
	*library.Service
	pause *gate
	fail  bool
}

func (l *heldRollbackLibrary) ApplyInstalledUpdate(ctx context.Context, u library.InstalledUpdate) (library.Game, error) {
	l.pause.pass()
	if l.fail {
		return library.Game{}, errors.New("cannot save the restored version")
	}
	return l.Service.ApplyInstalledUpdate(ctx, u)
}

func TestSuccessorChecksRecoveryBeforeChoosingALaunchProfile(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "recovered", true: "pending"}[fail], func(t *testing.T) {
			root := t.TempDir()
			l, err := library.NewServiceAt(filepath.Join(root, "library.json"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := l.ServiceShutdown(); err != nil {
					t.Error(err)
				}
			})
			add := func(name string) library.Game {
				dir := filepath.Join(root, name)
				mkTree(t, dir, "new")
				game, err := l.RegisterInstalled(t.Context(), library.InstalledGame{Title: name, InstallDir: dir, Executable: filepath.Join(dir, "marker.txt"), Version: "2"})
				if err != nil {
					t.Fatal(err)
				}
				return game
			}
			game, other := add("Game"), add("Other")
			backup := game.InstallDir + previousSuffix
			mkTree(t, backup, "old")
			s, err := newServiceAt(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			pause := newGate()
			pause.arm()
			s.library = &heldRollbackLibrary{Service: l, pause: pause, fail: fail}
			entry := &Rollback{GameID: game.ID, Path: backup, InstallDir: game.InstallDir, Executable: game.Executable, Version: "1"}
			j := SwapJournal{GameID: game.ID, Kind: JournalRollback, InstallDir: game.InstallDir, Staging: backup, Previous: game.InstallDir + replacedSuffix, Rollback: entry}
			if err := s.store.saveJournals([]SwapJournal{j}); err != nil {
				t.Fatal(err)
			}

			handoffgate.Arm()
			resume := sync.OnceFunc(func() { close(pause.release) })
			t.Cleanup(func() {
				resume()
				handoffgate.Open()
				if err := s.ServiceShutdown(); err != nil {
					t.Error(err)
				}
			})
			if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			// An absent profile is a safe stop just beyond the recovery check.
			check := func(id, want string) {
				t.Helper()
				if err := l.PlayGameProfile(id, "absent"); uierr.Code(err) != want {
					t.Errorf("launch %s: %v, want %s", id, err, want)
				}
			}
			check(game.ID, "library.updating")
			handoffgate.Open()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			select {
			case <-pause.entered:
			case <-ctx.Done():
				t.Fatal("recovery did not reach the library")
			}
			check(game.ID, "library.updating")
			check(other.ID, "library.profile_not_found")
			resume()
			if err := handoffgate.Settled(ctx); err != nil {
				t.Fatal(err)
			}
			if fail {
				check(game.ID, "library.updating")
			} else {
				check(game.ID, "library.profile_not_found")
			}
			check(other.ID, "library.profile_not_found")
		})
	}
}
