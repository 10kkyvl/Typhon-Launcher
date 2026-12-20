//go:build windows

package install

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"

	"typhon/internal/library"
	"typhon/internal/uierr"
)

func freeDriveLetter(t *testing.T) string {
	t.Helper()
	for letter := 'Z'; letter >= 'D'; letter-- {
		root := string(letter) + `:\`
		if _, err := os.Stat(root); err != nil {
			return root
		}
	}
	t.Skip("no free drive letter")
	return ""
}

// A drive letter that is not there at all, as after a USB drive is unplugged.
func TestPendingRemovalOnAnUnpluggedDriveLetterIsKept(t *testing.T) {
	dir := t.TempDir()
	game := filepath.Join(freeDriveLetter(t), "Games", "Game")
	staged := game + removingSuffix
	lib := &fakeRegistrar{}
	putOwnedCard(t, lib, "g1", game)
	writeJournal(t, dir, journalEntry(t, staged, "g1", game, false))

	newJournalRig(t, dir, lib).restart(t)

	if _, err := lib.Find("g1"); err != nil {
		t.Fatalf("card = %v, want it kept while its drive is away", err)
	}
	requireJournalHolds(t, dir, staged)
}

// A game on a drive letter that is not there, in a folder of its own or right
// under the drive's root: removing it with its files is refused and the card
// stays.
func TestRemoveGameOnAnUnpluggedDriveLetterIsRefused(t *testing.T) {
	root := freeDriveLetter(t)
	for _, game := range []string{filepath.Join(root, "Games", "Game"), filepath.Join(root, "Game")} {
		t.Run(game, func(t *testing.T) {
			s, _, registrar := newTestService(t)
			putOwnedCard(t, registrar, "g1", game)

			info, err := s.InspectRemoval("g1")
			if err != nil {
				t.Fatalf("inspect: %v", err)
			}
			if info.DirMissing {
				t.Errorf("inspect = %+v, want the folder of an unplugged drive not taken for one that is gone", info)
			}
			err = s.RemoveGame("g1", RemoveOptions{DeleteFiles: true})
			if code := uierr.Code(err); code != "install.drive_missing" {
				t.Fatalf("remove = %v, code %q, want install.drive_missing", err, code)
			}
			card, err := registrar.Find("g1")
			if err != nil || card.Uninstalled || card.InstallDir != game {
				t.Fatalf("card = %+v, %v, want it as before the removal", card, err)
			}
			requireJournalEmpty(t, s)
		})
	}
}

// pluggedDrive maps a free drive letter onto a temporary folder, the way subst
// does, and returns its root and the function that takes the letter away
// again, as unplugging a drive does. The letter is taken away at the end of
// the test in any case.
func pluggedDrive(t *testing.T) (string, func()) {
	t.Helper()
	root := freeDriveLetter(t)
	letter, err := windows.UTF16PtrFromString(root[:2])
	if err != nil {
		t.Fatal(err)
	}
	target, err := windows.UTF16PtrFromString(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.DefineDosDevice(0, letter, target); err != nil {
		t.Skipf("map a drive letter: %v", err)
	}
	var once sync.Once
	unplug := func() {
		once.Do(func() {
			if err := windows.DefineDosDevice(windows.DDD_REMOVE_DEFINITION, letter, nil); err != nil {
				t.Errorf("take the drive letter %s away: %v", root, err)
			}
		})
	}
	t.Cleanup(unplug)
	return root, unplug
}

// The drive goes away while the uninstaller runs, after the removal found the
// game folder in place: the folder and its parent are missing because the
// whole drive is, so the card stays and the player hears that the drive is not
// connected.
func TestRemoveGameWhoseDriveIsUnpluggedDuringTheRemovalKeepsTheCard(t *testing.T) {
	root, unplug := pluggedDrive(t)
	game := filepath.Join(root, "Games", "Game")
	uninstaller := filepath.Join(game, "unins000.exe")
	mkFile(t, uninstaller, 512)
	s, _, registrar := newTestService(t)
	card := library.Game{
		ID: "g1", Title: "Game", InstallDir: game, Executable: filepath.Join(game, "Game.exe"),
		Owned: true, InstallType: string(TypePortable), Uninstall: library.Uninstall{Command: uninstaller},
	}
	registrar.put(card)
	s.runner = &fakeRunner{act: func(runSpec) { unplug() }}

	err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true})
	if code := uierr.Code(err); code != "install.drive_missing" {
		t.Fatalf("remove = %v, code %q, want install.drive_missing", err, code)
	}
	after, err := registrar.Find("g1")
	if err != nil || after.Uninstalled || after.InstallDir != game {
		t.Fatalf("card = %+v, %v, want it as before the removal", after, err)
	}
}
