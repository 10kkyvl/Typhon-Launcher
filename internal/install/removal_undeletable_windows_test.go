//go:build windows

package install

import (
	"errors"
	"path/filepath"
	"testing"

	"typhon/internal/library"
	"typhon/internal/uierr"
)

// undeletable makes one file of dir refuse deletion the way files an elevated
// installer left behind do, while dir itself still renames. The returned
// function lifts it, wherever the folder is by then.
func undeletable(t *testing.T, dir string) func(at string) {
	t.Helper()
	sub := filepath.Join(dir, "data")
	file := filepath.Join(sub, "content.pak")
	setDACL(t, file, "D:P(D;;SD;;;WD)(A;;FA;;;WD)")
	setDACL(t, sub, "D:P(D;;DT;;;WD)(A;OICI;FA;;;WD)")
	lift := func(at string) {
		if !exists(filepath.Join(at, "data")) {
			return
		}
		setDACL(t, filepath.Join(at, "data"), "D:P(A;OICI;FA;;;WD)")
		setDACL(t, filepath.Join(at, "data", "content.pak"), "D:P(A;;FA;;;WD)")
	}
	return lift
}

// A file that cannot be deleted stops the removal after the folder was
// renamed aside. The card must not be left naming a folder that is gone: what
// is left goes back under the card's folder, the journal forgets it, and the
// player gets a code the window can say.
func TestRemoveGameThatCannotDeleteAFilePutsTheFolderBack(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Game")
	registrar.put(library.Game{
		ID: "g1", Title: "Game", InstallDir: dir, Executable: filepath.Join(dir, "Game.exe"),
		Owned: true, InstallType: string(TypePortable),
	})
	lift := undeletable(t, dir)
	t.Cleanup(func() {
		lift(dir)
		lift(dir + removingSuffix)
	})

	err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true})
	if err == nil {
		t.Fatal("RemoveGame succeeded with a file it could not delete")
	}
	if code := uierr.Code(err); code != "install.files_locked" {
		t.Fatalf("code = %q (%v), want install.files_locked", code, err)
	}
	if missing(t, dir) {
		t.Fatal("the game folder is gone while its card stays")
	}
	if !missing(t, dir+removingSuffix) {
		t.Fatal("the staged folder is still there")
	}
	if !exists(filepath.Join(dir, "data", "content.pak")) {
		t.Fatal("the undeletable file did not come back with the folder")
	}
	game, err := registrar.Find("g1")
	if err != nil {
		t.Fatalf("card: %v", err)
	}
	if game.Uninstalled || game.InstallDir != dir {
		t.Fatalf("card = %+v, want it as before the removal", game)
	}
	if pending, err := s.removals.load(); err != nil || len(pending) != 0 {
		t.Fatalf("pending removals = %v, err = %v, want none for a folder back in place", pending, err)
	}

	lift(dir)
	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("second removal: %v", err)
	}
	if !missing(t, dir) {
		t.Fatal("the game folder survived the second removal")
	}
	if _, err := registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("card after the second removal: %v", err)
	}
}
