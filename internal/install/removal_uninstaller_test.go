package install

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"typhon/internal/library"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// startServiceAt starts a service on the state in dir with the given library
// and runner, as a launcher start does.
func startServiceAt(t *testing.T, dir string, lib *fakeRegistrar, run runner) *Service {
	t.Helper()
	s := mustServiceAt(t, dir)
	s.settings = newTestSettings(t)
	s.downloads = newFakeDownloads()
	s.library = lib
	s.runner = run
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	return s
}

func stopService(t *testing.T, s *Service) {
	t.Helper()
	if err := s.ServiceShutdown(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

func uninstallerGame(t *testing.T, owned bool) (library.Game, string) {
	t.Helper()
	dir := gameDir(t, "External")
	uninstaller := filepath.Join(dir, "unins000.exe")
	mkFile(t, uninstaller, 512)
	return library.Game{
		ID: "g1", Title: "External", InstallDir: dir, InstallType: string(TypeExeInstaller), Owned: owned,
		Uninstall: library.Uninstall{Command: `"` + uninstaller + `"`},
	}, uninstaller
}

// The uninstaller finished, then the library could not forget the card. A
// second try, after a restart too, settles the card without running the
// uninstaller again: its own uninstall data is gone, and a second run either
// fails or prompts.
func TestRemovalRetryDoesNotRunTheUninstallerAgain(t *testing.T) {
	stateDir := t.TempDir()
	lib := &fakeRegistrar{}
	game, _ := uninstallerGame(t, false)
	lib.put(game)
	run := &fakeRunner{}
	cause := errors.New("library list cannot be saved")
	lib.libraryErr = cause

	s := startServiceAt(t, stateDir, lib, run)
	if err := s.RemoveGame("g1", RemoveOptions{}); !errors.Is(err, cause) {
		t.Fatalf("first removal = %v, want the library failure", err)
	}
	if calls := run.calls(); len(calls) != 1 {
		t.Fatalf("uninstaller runs after the first removal = %d, want 1", len(calls))
	}
	if paths, err := s.PendingRemovals(); err != nil || len(paths) != 0 {
		t.Fatalf("pending removals = %v, %v, want none: no folder waits to be deleted", paths, err)
	}
	stopService(t, s)

	lib.libraryErr = nil
	s = startServiceAt(t, stateDir, lib, run)
	t.Cleanup(func() { stopService(t, s) })
	if err := s.RemoveGame("g1", RemoveOptions{}); err != nil {
		t.Fatalf("second removal: %v", err)
	}
	if calls := run.calls(); len(calls) != 1 {
		t.Fatalf("uninstaller runs after the retry = %d, want 1", len(calls))
	}
	if _, err := lib.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("card after the retry: %v", err)
	}
	if pending, err := s.removals.load(); err != nil || len(pending) != 0 {
		t.Fatalf("removal journal = %+v, %v, want empty once the removal is done", pending, err)
	}
}

// A game installed again since the uninstaller ran has an uninstaller of its
// own: its removal runs it.
func TestRemovalRunsTheUninstallerOfAGameInstalledAgain(t *testing.T) {
	stateDir := t.TempDir()
	lib := &fakeRegistrar{}
	game, uninstaller := uninstallerGame(t, false)
	lib.put(game)
	run := &fakeRunner{}
	cause := errors.New("library list cannot be saved")
	lib.libraryErr = cause

	s := startServiceAt(t, stateDir, lib, run)
	t.Cleanup(func() { stopService(t, s) })
	if err := s.RemoveGame("g1", RemoveOptions{}); !errors.Is(err, cause) {
		t.Fatalf("first removal = %v, want the library failure", err)
	}
	lib.libraryErr = nil
	// The library binds a new install in the folder to the card it had; the
	// fake hands out a new card, so the old one goes first.
	if err := lib.RemoveGame("g1"); err != nil {
		t.Fatalf("drop the old card: %v", err)
	}

	// The new install's registration goes through the service, as a finished
	// install does.
	registered, err := s.register(context.Background(), Installation{
		Name: "External", Destination: game.InstallDir, Executable: filepath.Join(game.InstallDir, "External.exe"),
		Type: TypeExeInstaller, Uninstall: library.Uninstall{Command: `"` + uninstaller + `"`},
	}, "", "")
	if err != nil {
		t.Fatalf("register again: %v", err)
	}
	if err := s.RemoveGame(registered.ID, RemoveOptions{}); err != nil {
		t.Fatalf("removal of the new install: %v", err)
	}
	if calls := run.calls(); len(calls) != 2 {
		t.Fatalf("uninstaller runs = %d, want 2: one per installation", len(calls))
	}
}
