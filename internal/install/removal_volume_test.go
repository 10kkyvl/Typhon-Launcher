package install

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"typhon/internal/library"
	"typhon/internal/storage"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The drive of a pending removal is not plugged in at startup: its folder is
// missing because its whole location is, not because it was deleted. The entry
// stays and the card is left as it is; once the drive is back, the next start
// deletes the files and settles the card.
func TestPendingRemovalOnAMissingDriveWaitsForIt(t *testing.T) {
	dir := t.TempDir()
	drive := filepath.Join(t.TempDir(), "Drive")
	game := filepath.Join(drive, "Games", "Game")
	staged := game + removingSuffix
	lib := &fakeRegistrar{}
	putOwnedCard(t, lib, "g1", game)
	writeJournal(t, dir, journalEntry(t, staged, "g1", game, false))

	newJournalRig(t, dir, lib).restart(t)

	if _, err := lib.Find("g1"); err != nil {
		t.Fatalf("card = %v, want it kept while its drive is away", err)
	}
	requireJournalHolds(t, dir, staged)

	mkFile(t, filepath.Join(staged, "data", "content.pak"), 64)
	newJournalRig(t, dir, lib).restart(t)

	if !missing(t, staged) {
		t.Fatal("the staged folder survived the start after the drive came back")
	}
	if _, err := lib.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("card = %v, want it removed once the removal finished", err)
	}
	requireJournalClear(t, dir)
}

// startedWithInstall is a running service on config dir whose library has an
// owned card for game and whose installations list has its finished install.
// It returns the bytes of installations.json as the start left them.
func startedWithInstall(t *testing.T, dir, game string) (journalRig, []byte) {
	t.Helper()
	installs, err := json.Marshal([]map[string]any{{
		"id": "i1", "gameId": "g1", "name": "Game", "status": string(StatusCompleted), "destination": game,
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "installations.json")
	if err := storage.WriteAtomic(path, installs); err != nil {
		t.Fatal(err)
	}
	lib := &fakeRegistrar{}
	putOwnedCard(t, lib, "g1", game)
	r := newJournalRig(t, dir, lib)
	if err := r.s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		if err := r.s.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	if items := r.s.List(); len(items) != 1 || items[0].ID != "i1" {
		t.Fatalf("installations at start = %+v, want i1", items)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return r, before
}

// A game whose drive is not plugged in: its folder is missing because its
// whole location is, and its files are still on that drive. The dialog must
// not take the folder for one that is gone, and removing the game with its
// files is refused with a code of its own; the card, the installation record
// and the journal stay as they were.
func TestRemoveGameOnAMissingDriveIsRefused(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "remove the card", true: "keep the card"}[keep], func(t *testing.T) {
			dir := t.TempDir()
			game := filepath.Join(t.TempDir(), "Drive", "Games", "Game")
			r, installs := startedWithInstall(t, dir, game)
			card, err := r.registrar.Find("g1")
			if err != nil {
				t.Fatal(err)
			}

			info, err := r.s.InspectRemoval("g1")
			if err != nil {
				t.Fatalf("inspect: %v", err)
			}
			if info.DirMissing {
				t.Errorf("inspect = %+v, want the folder of an unplugged drive not taken for one that is gone", info)
			}

			err = r.s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, KeepInLibrary: keep})
			if code := uierr.Code(err); code != "install.drive_missing" {
				t.Fatalf("remove = %v, code %q, want install.drive_missing", err, code)
			}
			after, findErr := r.registrar.Find("g1")
			if findErr != nil || !reflect.DeepEqual(after, card) {
				t.Fatalf("card = %+v, %v, want it as before: %+v", after, findErr, card)
			}
			if items := r.s.List(); len(items) != 1 || items[0].ID != "i1" {
				t.Fatalf("installations = %+v, want i1 kept", items)
			}
			now, err := os.ReadFile(filepath.Join(dir, "installations.json"))
			if err != nil || string(now) != string(installs) {
				t.Fatalf("installations.json = %s, %v, want it untouched: %s", now, err, installs)
			}
			requireJournalEmpty(t, r.s)
			requireJournalClear(t, dir)
		})
	}
}

// A game folder deleted by hand while the folder it lay in is still there is
// gone for good: the dialog says so, and removing the game takes the card and
// its installation record.
func TestRemoveGameWhoseFolderWasDeletedByHand(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(t.TempDir(), "Games")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(parent, "Game")
	r, _ := startedWithInstall(t, dir, game)

	info, err := r.s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !info.DirMissing {
		t.Fatalf("inspect = %+v, want the folder reported gone", info)
	}
	if err := r.s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := r.registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("card = %v, want it removed", err)
	}
	if items := r.s.List(); len(items) != 0 {
		t.Fatalf("installations = %+v, want none", items)
	}
	requireJournalEmpty(t, r.s)
}

// The dialog shows no folder for a card without one; that card is removed as a
// record.
func TestInspectRemovalOfACardWithoutAFolder(t *testing.T) {
	s, _, registrar := newTestService(t)
	registrar.put(library.Game{ID: "g1", Title: "Game"})

	info, err := s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !info.DirMissing {
		t.Fatalf("inspect = %+v, want no folder", info)
	}
}

// The uninstaller of a game in a vendor folder its setup made deletes the
// game folder and the emptied vendor folder too. The removal found the folder
// in place before it ran, and the drive is still there: the game is gone and
// so are its card and its installation record.
func TestRemoveGameWhoseUninstallerTookTheParentFolderToo(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "remove the card", true: "keep the card"}[keep], func(t *testing.T) {
			dir := t.TempDir()
			vendor := filepath.Join(t.TempDir(), "Games", "Vendor")
			game := filepath.Join(vendor, "Game")
			uninstaller := filepath.Join(game, "unins000.exe")
			mkFile(t, uninstaller, 512)
			r, _ := startedWithInstall(t, dir, game)
			r.registrar.put(library.Game{
				ID: "g1", Title: "Game", InstallDir: game, Executable: filepath.Join(game, "Game.exe"),
				Owned: true, InstallType: string(TypePortable), Uninstall: library.Uninstall{Command: uninstaller},
			})
			r.s.runner = &fakeRunner{act: func(runSpec) {
				if err := os.RemoveAll(vendor); err != nil {
					t.Errorf("uninstall: %v", err)
				}
			}}

			if err := r.s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, KeepInLibrary: keep}); err != nil {
				t.Fatalf("remove = %v, code %q, want the game removed", err, uierr.Code(err))
			}
			card, err := r.registrar.Find("g1")
			switch {
			case keep && (err != nil || !card.Uninstalled):
				t.Fatalf("card = %+v, %v, want it kept and uninstalled", card, err)
			case !keep && !errors.Is(err, errFakeNoGame):
				t.Fatalf("card = %+v, %v, want it gone", card, err)
			}
			if items := r.s.List(); len(items) != 0 {
				t.Fatalf("installations = %+v, want none", items)
			}
			requireJournalEmpty(t, r.s)
			requireJournalClear(t, dir)
		})
	}
}

// The refusal comes before anything of the removal runs: a download that seeds
// from the game's drive keeps seeding once the drive is back.
func TestRemoveGameOnAMissingDriveLeavesItsSeedingAlone(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	game := filepath.Join(t.TempDir(), "Drive", "Games", "Game")
	downloads.add("d1", "Game", filepath.Dir(game))
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{
		ID: "g1", Title: "Game", InstallDir: game, Executable: filepath.Join(game, "Game.exe"),
		Owned: true, InstallType: string(TypePortable), SourceDownloadID: "d1",
	})

	err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true})
	if code := uierr.Code(err); code != "install.drive_missing" {
		t.Fatalf("remove = %v, code %q, want install.drive_missing", err, code)
	}
	if got := downloads.stoppedIDs(); len(got) != 0 {
		t.Fatalf("stopped downloads = %v, want none", got)
	}
	if got := downloads.deletedIDs(); len(got) != 0 {
		t.Fatalf("deleted downloads = %v, want none", got)
	}
}
