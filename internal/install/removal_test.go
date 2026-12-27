package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"typhon/internal/download"
	"typhon/internal/library"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (f *fakeDownloads) deletedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...)
}

func (f *fakeDownloads) stoppedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stopped...)
}

func (f *fakeDownloads) setSeeding(id string, seeding bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.items[id]
	d.Seeding = seeding
	f.items[id] = d
}

func (f *fakeDownloads) record(id string) (download.Download, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.items[id]
	return d, ok
}

func requireStoppedButKept(t *testing.T, downloads *fakeDownloads, id string) {
	t.Helper()
	if got := downloads.stoppedIDs(); len(got) != 1 || got[0] != id {
		t.Fatalf("stopped downloads = %v, want [%s]", got, id)
	}
	d, ok := downloads.record(id)
	if !ok {
		t.Fatal("the download record is gone although the game stayed")
	}
	if d.Seeding {
		t.Fatal("the download still seeds")
	}
	if got := downloads.deletedIDs(); len(got) != 0 {
		t.Fatalf("download data deleted = %v, want none", got)
	}
}

func gameDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	mkFile(t, filepath.Join(dir, name+".exe"), 1024)
	mkFile(t, filepath.Join(dir, "data", "content.pak"), 2048)
	return dir
}

func missing(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return false
}

func TestRemoveGameDeletesOwnedDir(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Game")
	registrar.put(library.Game{
		ID:          "g1",
		Title:       "Game",
		InstallDir:  dir,
		Executable:  filepath.Join(dir, "Game.exe"),
		Owned:       true,
		InstallType: string(TypePortable),
	})
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "i1", GameID: "g1", Status: StatusCompleted, Destination: dir})
	s.mu.Unlock()

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !missing(t, dir) {
		t.Fatal("install dir still present")
	}
	if _, err := registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("library record kept: %v", err)
	}
	if items := s.List(); len(items) != 0 {
		t.Fatalf("installations kept: %+v", items)
	}
	if pending, err := s.removals.load(); err != nil || len(pending) != 0 {
		t.Fatalf("pending removals = %v, err = %v", pending, err)
	}
}

func TestRemoveGameKeepsRecordInLibrary(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Freed")
	registrar.put(library.Game{
		ID:          "g1",
		Title:       "Freed",
		InstallDir:  dir,
		Executable:  filepath.Join(dir, "Freed.exe"),
		Owned:       true,
		InstallType: string(TypePortable),
	})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, KeepInLibrary: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !missing(t, dir) {
		t.Fatal("install dir still present")
	}
	game, err := registrar.Find("g1")
	if err != nil {
		t.Fatalf("library record dropped: %v", err)
	}
	if !game.Uninstalled {
		t.Fatalf("record not marked as uninstalled: %+v", game)
	}
	if len(registrar.removed) != 0 {
		t.Fatalf("record removed from library: %v", registrar.removed)
	}
	if items := s.List(); len(items) != 0 {
		t.Fatalf("installations kept: %+v", items)
	}
	if ids := downloads.deletedIDs(); len(ids) != 0 {
		t.Fatalf("downloads deleted: %v", ids)
	}
}

func TestRemoveGameRejectsKeepWithNothingToDelete(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Foreign")
	registrar.put(library.Game{ID: "g1", Title: "Foreign", InstallDir: dir, Source: library.SourceDiscovered})

	if err := s.RemoveGame("g1", RemoveOptions{KeepInLibrary: true}); !errors.Is(err, errNothingToRemove) {
		t.Fatalf("remove: %v", err)
	}
	game, err := registrar.Find("g1")
	if err != nil {
		t.Fatalf("library record dropped: %v", err)
	}
	if game.Uninstalled {
		t.Fatal("record marked as uninstalled without removing anything")
	}
	if missing(t, dir) {
		t.Fatal("files deleted")
	}
}

func TestRemoveGameKeepsFilesWithoutOwnership(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Foreign")
	registrar.put(library.Game{ID: "g1", Title: "Foreign", InstallDir: dir, Source: library.SourceDiscovered})

	info, err := s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Method != RemovalRecord {
		t.Fatalf("method = %s", info.Method)
	}
	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, errUnsafeRemoval) {
		t.Fatalf("remove with files: %v", err)
	}
	if err := s.RemoveGame("g1", RemoveOptions{}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if missing(t, dir) {
		t.Fatal("files of a foreign install were deleted")
	}
	if _, err := registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("library record kept: %v", err)
	}
}

func TestRemoveGameTrustsMarker(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Marked")
	if err := library.WriteMarker(dir, library.Marker{GameID: "g1", Title: "Marked", InstallType: string(TypePortable), Owned: true, InstalledAt: time.Now()}); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	registrar.put(library.Game{ID: "g1", Title: "Marked", InstallDir: dir})

	info, err := s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Method != RemovalFiles || !info.Owned {
		t.Fatalf("method = %s, owned = %v", info.Method, info.Owned)
	}
	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !missing(t, dir) {
		t.Fatal("marked install dir still present")
	}
}

func TestRemoveGameRefusesRunning(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Running")
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true})
	registrar.setRunning("g1", true)

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, errGameRunning) {
		t.Fatalf("remove: %v", err)
	}
	if missing(t, dir) {
		t.Fatal("files deleted while the game was running")
	}
}

// The update service is asked before the library's hold is taken: an update
// that starts between the two is refused by the hold, with the same code.
func TestRemoveGameRefusesAnUpdateThatStartedAfterTheBusyCheck(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Updating")
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true})
	registrar.setUpdating("g1", true)

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, errGameBusy) {
		t.Fatalf("remove = %v, want install.game_busy", err)
	}
	if missing(t, dir) {
		t.Fatal("files deleted while an update wrote the game")
	}
}

func TestRemoveGameRefusesBusy(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Busy")
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true})
	s.SetBusyCheck(func(id string) bool { return id == "g1" })

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, errGameBusy) {
		t.Fatalf("remove: %v", err)
	}
	if missing(t, dir) {
		t.Fatal("files deleted while an update was running")
	}
}

func TestRemoveGameRefusesActiveInstallInSameDir(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Installing")
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true})
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "i1", Status: StatusExtracting, Destination: dir})
	s.mu.Unlock()

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, errGameBusy) {
		t.Fatalf("remove: %v", err)
	}
	if missing(t, dir) {
		t.Fatal("files deleted while an install was writing into them")
	}
}

func TestRemoveGameStopsSeedingFromInstallDir(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Seeded")
	downloads.add("d1", "Seeded", filepath.Dir(dir))
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	requireStoppedButKept(t, downloads, "d1")
	if !missing(t, dir) {
		t.Fatal("files kept after seeding was stopped")
	}
}

func TestRemoveGameKeepsDownloadWhenTheGameStays(t *testing.T) {
	filesLocked := func(t *testing.T, dir string) {
		t.Helper()
		for attempt := 0; attempt < maxSuffixAttempt; attempt++ {
			busy := dir + removingSuffix
			if attempt > 0 {
				busy = fmt.Sprintf("%s-%d", busy, attempt)
			}
			if err := os.MkdirAll(busy, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	table := []struct {
		name  string
		code  int
		setup func(t *testing.T, dir string)
		want  error
	}{
		{name: "uninstaller cancelled", code: msiCancelled, want: errUninstallCancelled},
		{name: "uninstaller failed", code: 5, want: errUninstallFailed},
		{name: "folder busy", setup: filesLocked, want: errFilesLocked},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			s, downloads, registrar := newTestService(t)
			s.runner = &fakeRunner{code: tc.code}
			dir := gameDir(t, "Seeded")
			game := library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"}
			if tc.setup != nil {
				tc.setup(t, dir)
			} else {
				uninstaller := filepath.Join(dir, "unins000.exe")
				mkFile(t, uninstaller, 512)
				game.Uninstall = library.Uninstall{Command: uninstaller}
			}
			downloads.add("d1", "Seeded", filepath.Dir(dir))
			downloads.setSeeding("d1", true)
			registrar.put(game)

			err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true})
			if !errors.Is(err, tc.want) {
				t.Fatalf("remove: %v, want %v", err, tc.want)
			}
			requireStoppedButKept(t, downloads, "d1")
			if missing(t, dir) {
				t.Fatal("game files deleted although the game stayed")
			}
			if _, err := registrar.Find("g1"); err != nil {
				t.Fatalf("library record dropped: %v", err)
			}
		})
	}
}

func TestRemoveGameDeletesWholeDownloadAroundTheInstallDir(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "Pack", "Game")
	mkFile(t, filepath.Join(dir, "Game.exe"), 1024)
	mkFile(t, filepath.Join(parent, "Pack", "readme.txt"), 16)
	downloads.add("d1", "Pack", parent)
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.stoppedIDs(); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("stopped downloads = %v, want [d1]", got)
	}
	if got := downloads.deletedIDs(); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("deleted downloads = %v, want [d1]: the rest of the download needs DeleteData", got)
	}
	if _, ok := downloads.record("d1"); ok {
		t.Fatal("the download record survived")
	}
}

// The card is gone by the time DeleteData runs: the player hears that the
// game was removed with something left, by code, and a coded cause keeps its
// own code behind it.
func TestRemoveGameReportsADownloadThatCannotBeDeleted(t *testing.T) {
	uncoded := errors.New("disk busy")
	for _, tc := range []struct {
		cause   error
		seeding bool
		keep    bool
	}{
		{cause: download.ErrNotFound},
		{cause: download.ErrNotFound, seeding: true},
		{cause: uncoded},
		{cause: uncoded, keep: true},
	} {
		t.Run(fmt.Sprintf("%v seeding=%v keep=%v", tc.cause, tc.seeding, tc.keep), func(t *testing.T) {
			s, downloads, registrar := newTestService(t)
			dir := gameDir(t, "Seeded")
			downloads.add("d1", "Seeded", filepath.Dir(dir))
			downloads.setSeeding("d1", tc.seeding)
			downloads.deleteErr = tc.cause
			registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

			err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true, KeepInLibrary: tc.keep})
			if !errors.Is(err, tc.cause) {
				t.Fatalf("remove: %v, want the DeleteData failure", err)
			}
			if got := uierr.Code(err); got != "install.removed_with_leftovers" {
				t.Fatalf("remove: %v, code %q, want install.removed_with_leftovers", err, got)
			}
			if code := uierr.Code(tc.cause); code != "" && !slices.Contains(uierr.Codes(err), code) {
				t.Fatalf("codes = %v, want the cause's %s behind the outer one", uierr.Codes(err), code)
			}
			if !missing(t, dir) {
				t.Fatal("install dir still present")
			}
			card, findErr := registrar.Find("g1")
			switch {
			case tc.keep && (findErr != nil || !card.Uninstalled):
				t.Fatalf("card = %+v, %v, want it kept and uninstalled", card, findErr)
			case !tc.keep && !errors.Is(findErr, errFakeNoGame):
				t.Fatalf("card = %+v, %v, want it gone", card, findErr)
			}
		})
	}
}

func TestRemoveGameKeepsFilesWhenSeedingWillNotStop(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Seeded")
	downloads.add("d1", "Seeded", filepath.Dir(dir))
	downloads.setSeeding("d1", true)
	cause := errors.New("engine busy")
	downloads.stopErr = cause
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true})
	if !errors.Is(err, errRemoveSeeding) || !errors.Is(err, cause) {
		t.Fatalf("remove: %v, want errRemoveSeeding wrapping the cause", err)
	}
	if missing(t, dir) {
		t.Fatal("files deleted although seeding was not stopped")
	}
	if _, err := registrar.Find("g1"); err != nil {
		t.Fatalf("library record dropped: %v", err)
	}
}

func TestRemoveGameKeepsSeedingWhenNoFilesGo(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Seeded")
	downloads.add("d1", "Seeded", filepath.Dir(dir))
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.stoppedIDs(); len(got) != 0 {
		t.Fatalf("stopped downloads = %v, want none", got)
	}
	if missing(t, dir) {
		t.Fatal("files deleted although the user kept them")
	}
}

func TestRemoveGameDeletesSeedingDownloadOnRequest(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Seeded")
	downloads.add("d1", "Seeded", t.TempDir())
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.deletedIDs(); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("deleted downloads = %v, want [d1]", got)
	}
	if got := downloads.stoppedIDs(); len(got) != 0 {
		t.Fatalf("stopped downloads = %v, want none: DeleteData stops seeding itself", got)
	}
}

func TestRemoveGameWithSeedingDownloadAndDeleteDownload(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "Seeded")
	downloads.add("d1", "Seeded", filepath.Dir(dir))
	downloads.setSeeding("d1", true)
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.stoppedIDs(); len(got) != 1 {
		t.Fatalf("stopped downloads = %v, want one", got)
	}
	if got := downloads.deletedIDs(); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("deleted downloads = %v, want [d1]", got)
	}
	if !missing(t, dir) {
		t.Fatal("files kept")
	}
}

func TestRemoveGameDeletesDownloadOnRequest(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "WithDownload")
	downloads.add("d1", "WithDownload", t.TempDir())
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, DeleteDownload: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.deletedIDs(); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("deleted downloads = %v", got)
	}
}

func TestRemoveGameKeepsDownloadWithoutRequest(t *testing.T) {
	s, downloads, registrar := newTestService(t)
	dir := gameDir(t, "KeepDownload")
	downloads.add("d1", "KeepDownload", t.TempDir())
	registrar.put(library.Game{ID: "g1", InstallDir: dir, Owned: true, SourceDownloadID: "d1"})

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := downloads.deletedIDs(); len(got) != 0 {
		t.Fatalf("deleted downloads = %v", got)
	}
}

func TestRemoveGameRunsUninstaller(t *testing.T) {
	s, _, registrar := newTestService(t)
	runner := &fakeRunner{}
	s.runner = runner

	dir := gameDir(t, "External")
	uninstaller := filepath.Join(dir, "unins000.exe")
	mkFile(t, uninstaller, 512)
	registrar.put(library.Game{
		ID:          "g1",
		InstallDir:  dir,
		InstallType: string(TypeExeInstaller),
		Uninstall:   library.Uninstall{Command: `"` + uninstaller + `" /SILENT`},
	})

	info, err := s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Method != RemovalInstaller {
		t.Fatalf("method = %s", info.Method)
	}
	if err := s.RemoveGame("g1", RemoveOptions{}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	calls := runner.calls()
	if len(calls) != 1 {
		t.Fatalf("runner calls = %+v", calls)
	}
	if calls[0].Path != uninstaller {
		t.Fatalf("path = %s", calls[0].Path)
	}
	if len(calls[0].Args) != 1 || calls[0].Args[0] != "/SILENT" {
		t.Fatalf("args = %v", calls[0].Args)
	}
	if _, err := registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("library record kept: %v", err)
	}
}

func TestRemoveGameKeepsRecordWhenUninstallerFails(t *testing.T) {
	table := []struct {
		name string
		code int
		want error
	}{
		{name: "cancelled", code: msiCancelled, want: errUninstallCancelled},
		{name: "failed", code: 5, want: errUninstallFailed},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			s, _, registrar := newTestService(t)
			s.runner = &fakeRunner{code: tc.code}
			dir := gameDir(t, "External")
			uninstaller := filepath.Join(dir, "unins000.exe")
			mkFile(t, uninstaller, 512)
			registrar.put(library.Game{
				ID:         "g1",
				InstallDir: dir,
				Owned:      true,
				Uninstall:  library.Uninstall{Command: uninstaller},
			})

			if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); !errors.Is(err, tc.want) {
				t.Fatalf("remove: %v", err)
			}
			if _, err := registrar.Find("g1"); err != nil {
				t.Fatalf("library record dropped: %v", err)
			}
			if missing(t, dir) {
				t.Fatal("files deleted after a failed uninstall")
			}
		})
	}
}

func TestSweepRemovalsFinishesPending(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(t.TempDir(), "Game"+removingSuffix)
	mkFile(t, filepath.Join(staged, "leftover.bin"), 64)
	kept := filepath.Join(t.TempDir(), "Library")
	mkFile(t, filepath.Join(kept, "game.exe"), 64)

	first := mustServiceAt(t, dir)
	if err := first.removals.add(removalEntry{Path: staged}); err != nil {
		t.Fatalf("add staged: %v", err)
	}
	if err := first.removals.add(removalEntry{Path: kept}); err != nil {
		t.Fatalf("add kept: %v", err)
	}

	second := mustServiceAt(t, dir)
	second.settings = newTestSettings(t)
	if err := second.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	second.wg.Wait()
	if err := second.ServiceShutdown(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	if !missing(t, staged) {
		t.Fatal("staged directory survived the sweep")
	}
	if missing(t, kept) {
		t.Fatal("sweep deleted a path outside the removal staging")
	}
}

func TestStageForRemovalRecordsIntentBeforeRename(t *testing.T) {
	s := mustServiceAt(t, t.TempDir())
	dir := gameDir(t, "Staged")

	staged, err := s.stageForRemoval(removalEntry{InstallDir: dir})
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if !missing(t, dir) {
		t.Fatal("source directory still in place")
	}
	pending, err := s.removals.load()
	if err != nil {
		t.Fatalf("load pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Path != staged {
		t.Fatalf("pending = %v, staged = %s", pending, staged)
	}
}

func TestRemovableDirRejectsUnsafeTargets(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "link")
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	symlinks := true
	if err := os.Symlink(target, link); err != nil {
		symlinks = false
	}
	file := filepath.Join(root, "file.txt")
	mkFile(t, file, 16)

	table := []struct {
		name string
		path string
		skip bool
	}{
		{name: "empty", path: ""},
		{name: "relative", path: "Games/Title"},
		{name: "volume root", path: filepath.VolumeName(root) + string(filepath.Separator)},
		{name: "symlink", path: link, skip: !symlinks},
		{name: "file", path: file},
	}
	for _, tc := range table {
		if tc.skip {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			if err := removableDir(tc.path); err == nil {
				t.Fatalf("removableDir(%q) accepted", tc.path)
			}
		})
	}
	if err := removableDir(target); err != nil {
		t.Fatalf("removableDir(%q): %v", target, err)
	}
}

func TestSplitCommand(t *testing.T) {
	table := []struct {
		name string
		in   string
		path string
		args []string
		fail bool
	}{
		{name: "quoted", in: `"C:\Games\unins000.exe" /SILENT /NORESTART`, path: `C:\Games\unins000.exe`, args: []string{"/SILENT", "/NORESTART"}},
		{name: "unquoted with spaces", in: `C:\Program Files\Game\unins000.exe /S`, path: `C:\Program Files\Game\unins000.exe`, args: []string{"/S"}},
		{name: "msiexec", in: `MsiExec.exe /I{2C3F1A0B-0000-0000-0000-000000000001}`, path: "MsiExec.exe", args: []string{"/I{2C3F1A0B-0000-0000-0000-000000000001}"}},
		{name: "quoted arg", in: `"unins.exe" "/dir=C:\Program Files\Game"`, path: "unins.exe", args: []string{`/dir=C:\Program Files\Game`}},
		{name: "empty", in: "   ", fail: true},
		{name: "unbalanced quote", in: `"C:\Games\unins000.exe /S`, fail: true},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			path, args, err := splitCommand(tc.in)
			if tc.fail {
				if err == nil {
					t.Fatalf("splitCommand(%q) = %q %v", tc.in, path, args)
				}
				return
			}
			if err != nil {
				t.Fatalf("splitCommand(%q): %v", tc.in, err)
			}
			if path != tc.path {
				t.Fatalf("path = %q, want %q", path, tc.path)
			}
			if len(args) != len(tc.args) {
				t.Fatalf("args = %v, want %v", args, tc.args)
			}
			for i := range args {
				if args[i] != tc.args[i] {
					t.Fatalf("args = %v, want %v", args, tc.args)
				}
			}
		})
	}
}

func TestUninstallSpecPrefersProductCode(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	spec, err := uninstallSpec(library.Uninstall{
		ProductCode: "{2C3F1A0B-0000-0000-0000-000000000001}",
		Command:     `"C:\Games\unins000.exe"`,
	})
	if err != nil {
		t.Fatalf("uninstallSpec: %v", err)
	}
	if !filepath.IsAbs(spec.Path) {
		t.Fatalf("path = %q, want absolute", spec.Path)
	}
	if len(spec.Args) < 2 || spec.Args[0] != "/x" || spec.Args[1] != "{2C3F1A0B-0000-0000-0000-000000000001}" {
		t.Fatalf("args = %v", spec.Args)
	}
	if !slices.Contains(spec.Args, "/qn") || !spec.Background {
		t.Fatalf("msi removal must be quiet: args = %v background = %v", spec.Args, spec.Background)
	}
}

func TestUninstallerOutlivesTheLauncher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unins000.exe")
	if err := os.WriteFile(path, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, ok, err := usableUninstallSpec(library.Uninstall{Command: `"` + path + `"`})
	if err != nil || !ok {
		t.Fatalf("usableUninstallSpec = %v, %v", ok, err)
	}
	if !spec.Outlive {
		t.Fatal("an uninstaller killed with the launcher leaves a half-removed game behind")
	}
}

func TestPickUninstall(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "Game")
	before := map[string]uninstallEntry{
		"HKLM\\Old": {Key: "HKLM\\Old", DisplayName: "Old", Command: "old.exe"},
	}
	table := []struct {
		name  string
		after map[string]uninstallEntry
		want  string
		ok    bool
	}{
		{
			name: "by install location",
			after: map[string]uninstallEntry{
				"HKLM\\Old":    before["HKLM\\Old"],
				"HKLM\\Game":   {Key: "HKLM\\Game", DisplayName: "Something", Command: "unins.exe", InstallLocation: dest},
				"HKLM\\Redist": {Key: "HKLM\\Redist", DisplayName: "VC++ Runtime", Command: "vc.exe"},
			},
			want: "HKLM\\Game",
			ok:   true,
		},
		{
			name: "by name",
			after: map[string]uninstallEntry{
				"HKLM\\Old":    before["HKLM\\Old"],
				"HKLM\\Title":  {Key: "HKLM\\Title", DisplayName: "My Game", Command: "unins.exe"},
				"HKLM\\Redist": {Key: "HKLM\\Redist", DisplayName: "VC++ Runtime", Command: "vc.exe"},
			},
			want: "HKLM\\Title",
			ok:   true,
		},
		{
			name: "system components ignored",
			after: map[string]uninstallEntry{
				"HKLM\\Old":    before["HKLM\\Old"],
				"HKLM\\Hidden": {Key: "HKLM\\Hidden", DisplayName: "Update", Command: "u.exe", SystemComponent: true},
				"HKLM\\Single": {Key: "HKLM\\Single", DisplayName: "Whatever", Command: "unins.exe"},
			},
			want: "HKLM\\Single",
			ok:   true,
		},
		{
			name:  "nothing new",
			after: before,
		},
		{
			name: "ambiguous",
			after: map[string]uninstallEntry{
				"HKLM\\A": {Key: "HKLM\\A", DisplayName: "Alpha", Command: "a.exe"},
				"HKLM\\B": {Key: "HKLM\\B", DisplayName: "Beta", Command: "b.exe"},
			},
		},
		{
			name: "no command",
			after: map[string]uninstallEntry{
				"HKLM\\C": {Key: "HKLM\\C", DisplayName: "My Game"},
			},
		},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := pickUninstall(before, tc.after, dest, "My Game")
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, tc.ok, got)
			}
			if ok && got.Key != tc.want {
				t.Fatalf("key = %q, want %q", got.Key, tc.want)
			}
		})
	}
}

func TestDownloadRootRespectsLayout(t *testing.T) {
	dest := filepath.Join("C:", "Torrents")
	cases := []struct {
		name string
		d    download.Download
		want string
	}{
		{"shown name differs from the folder", download.Download{Destination: dest, Name: "Shown"}.WithRoot("Real"), filepath.Join(dest, "Real")},
		{"no destination", download.Download{Name: "Game"}.WithRoot("Game"), ""},
		{"flat download occupies its destination", download.Download{Destination: dest, Name: "Game", Flat: true}.WithRoot("Game"), dest},
		{"in-place download occupies its destination", download.Download{Destination: dest, Name: "Game", InPlace: true}.WithRoot("Game"), dest},
		{"folder unknown", download.Download{Destination: dest, Name: "Game"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := downloadRoot(c.d); got != c.want {
				t.Fatalf("root = %q, want %q", got, c.want)
			}
		})
	}
}

func fakeUninstaller(t *testing.T, marker string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "unins000.exe")
	mkInstaller(t, path, marker)
	return path
}

func TestUninstallSpecUsesQuietCommandForUnknownEngine(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	path := fakeUninstaller(t, "nothing recognizable here")
	spec, err := uninstallSpec(library.Uninstall{
		Command:      `"` + path + `"`,
		QuietCommand: `"` + path + `" /quiet /norestart`,
	})
	if err != nil {
		t.Fatalf("uninstallSpec: %v", err)
	}
	if !samePath(spec.Path, path) {
		t.Fatalf("path = %q, want %q", spec.Path, path)
	}
	if !slices.Equal(spec.Args, []string{"/quiet", "/norestart"}) {
		t.Fatalf("args = %v", spec.Args)
	}
	if !spec.Background {
		t.Fatal("quiet command must run as background process")
	}
}

// Запись GOG в реестре: QuietUninstallString там есть, но это /SILENT без _?=,
// то есть окно прогресса и возврат управления до конца удаления.
func TestUninstallSpecOverridesVendorQuietCommand(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	path := fakeUninstaller(t, "Inno Setup Setup Data (5.6.2) (u)")
	spec, err := uninstallSpec(library.Uninstall{
		Command:      `"` + path + `"`,
		QuietCommand: `"` + path + `" /SILENT`,
	})
	if err != nil {
		t.Fatalf("uninstallSpec: %v", err)
	}
	want := []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "_?=" + filepath.Dir(path)}
	if !slices.Equal(spec.Args, want) {
		t.Fatalf("args = %v, want %v", spec.Args, want)
	}
	if !spec.Background {
		t.Fatal("silent uninstaller must run as background process")
	}
}

func TestUninstallSpecAddsSilentFlagsByEngine(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	cases := []struct {
		name   string
		marker string
		want   []string
	}{
		{"inno", "Inno Setup Setup Data (5.6.2) (u)", []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}},
		{"nsis", "NullsoftInst", []string{"/S"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := fakeUninstaller(t, tc.marker)
			spec, err := uninstallSpec(library.Uninstall{Command: `"` + path + `"`})
			if err != nil {
				t.Fatalf("uninstallSpec: %v", err)
			}
			if !spec.Background {
				t.Fatal("silent uninstaller must run as background process")
			}
			// Установщик может задать вопрос, который ключами тишины не убрать:
			// скрытое окно оставило бы удаление висеть без видимой причины.
			if spec.Hidden {
				t.Fatal("uninstaller window must stay visible")
			}
			want := append(append([]string(nil), tc.want...), "_?="+filepath.Dir(path))
			if !slices.Equal(spec.Args, want) {
				t.Fatalf("args = %v, want %v", spec.Args, want)
			}
		})
	}
}

func TestUninstallSpecKeepsUnknownUninstallerInteractive(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	path := fakeUninstaller(t, "nothing recognizable here")
	spec, err := uninstallSpec(library.Uninstall{Command: `"` + path + `" /keep`})
	if err != nil {
		t.Fatalf("uninstallSpec: %v", err)
	}
	if spec.Background {
		t.Fatal("unknown uninstaller must stay interactive")
	}
	if !slices.Equal(spec.Args, []string{"/keep"}) {
		t.Fatalf("args = %v", spec.Args)
	}
}

func TestRemovalPlanFallsBackWhenUninstallerGone(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	s, _, registrar := newTestService(t)
	dir := t.TempDir()
	mkFile(t, filepath.Join(dir, "Game.exe"), 2048)
	registrar.putLocked(library.Game{
		ID:         "g1",
		Title:      "Game",
		InstallDir: dir,
		Owned:      true,
		Uninstall:  library.Uninstall{Command: `"` + filepath.Join(dir, "unins000.exe") + `"`},
	})

	info, err := s.InspectRemoval("g1")
	if err != nil {
		t.Fatalf("inspect removal: %v", err)
	}
	if info.Method != RemovalFiles {
		t.Fatalf("method = %s, want %s", info.Method, RemovalFiles)
	}
	if info.QuietUninstall {
		t.Fatal("missing uninstaller cannot be quiet")
	}
	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove game: %v", err)
	}
	if exists(dir) {
		t.Fatalf("%s left behind", dir)
	}
	if _, err := registrar.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("record still in library: %v", err)
	}
}

// Бутыль CrossOver заводится под каталог установки, поэтому и умирать обязан
// вместе с ним: иначе каждая удалённая игра оставляет сотни мегабайт мусора,
// про который пользователь никогда не узнает.
func TestRemoveGameReleasesRuntimeWithTheFiles(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Game")
	released := []string{}
	s.releaseRuntime = func(installDir string) error {
		released = append(released, installDir)
		return nil
	}
	registrar.put(library.Game{
		ID: "g1", Title: "Game", InstallDir: dir,
		Executable: filepath.Join(dir, "Game.exe"), Owned: true,
		InstallType: string(TypePortable),
	})
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "i1", GameID: "g1", Status: StatusCompleted, Destination: dir})
	s.mu.Unlock()

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(released) != 1 || released[0] != dir {
		t.Fatalf("released = %v, want [%s]", released, dir)
	}
}

// Файлы остались на диске — значит и окружение запуска ещё нужно: игру можно
// вернуть в библиотеку, и бутыль должен её дождаться.
func TestRemoveGameKeepsRuntimeWhenFilesStay(t *testing.T) {
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Kept")
	released := []string{}
	s.releaseRuntime = func(installDir string) error {
		released = append(released, installDir)
		return nil
	}
	registrar.put(library.Game{
		ID: "g1", Title: "Kept", InstallDir: dir,
		Executable: filepath.Join(dir, "Kept.exe"), Owned: false,
		InstallType: string(TypePortable),
	})
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "i1", GameID: "g1", Status: StatusCompleted, Destination: dir})
	s.mu.Unlock()

	if err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: false}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(released) != 0 {
		t.Fatalf("released = %v, want none: файлы остались на месте", released)
	}
}

// TestRemoveGameKeepsLibraryConsistentWhenBookkeepingPersistFails закрывает
// находку 2: RemoveGame стирал каталог установки, и только потом звал
// forgetInstallations, чей persistNowLocked мог упасть (диск полон, нет прав
// на ConfigDir). Ошибка возвращалась раньше library.RemoveGame/MarkUninstalled,
// оставляя запись библиотеки указывающей на уже несуществующий InstallDir.
// s.store подменён на отдельный каталог без прав записи, а s.removals
// (staging при удалении) остаётся на обычном каталоге теста — так падает
// только persist из forgetInstallations, а не сам снос файлов.
func TestRemoveGameKeepsLibraryConsistentWhenBookkeepingPersistFails(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("keep=%v", keep), func(t *testing.T) {
			s, registrar, dir := bookkeepingWillFail(t)

			err := s.RemoveGame("g1", RemoveOptions{DeleteFiles: true, KeepInLibrary: keep})
			if err == nil {
				t.Fatal("RemoveGame error = nil, want the bookkeeping persist failure to reach the caller")
			}
			if got := uierr.Code(err); got != "install.removed_with_leftovers" || !errors.Is(err, fs.ErrPermission) {
				t.Fatalf("RemoveGame error = %v (code %q), want install.removed_with_leftovers wrapping the save failure", err, got)
			}
			if !missing(t, dir) {
				t.Fatal("install dir still present: expected the files to be gone (the persist failure happens after the point of no return)")
			}
			card, findErr := registrar.Find("g1")
			switch {
			case keep && (findErr != nil || !card.Uninstalled):
				t.Fatalf("card = %+v, %v, want it kept and uninstalled", card, findErr)
			case !keep && !errors.Is(findErr, errFakeNoGame):
				t.Fatalf("library record kept = %v, want it gone: files are already deleted from disk, the library must not keep pointing at %s", findErr, dir)
			}
		})
	}
}

// Before the point of no return the failure is a plain refusal: the card
// stays, and nothing says the game was removed.
func TestRemoveGameFromTheLibraryOnlyRefusesWhenBookkeepingPersistFails(t *testing.T) {
	s, registrar, dir := bookkeepingWillFail(t)

	err := s.RemoveGame("g1", RemoveOptions{})
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("RemoveGame error = %v, want the save failure", err)
	}
	if slices.Contains(uierr.Codes(err), "install.removed_with_leftovers") {
		t.Fatalf("RemoveGame error = %v says the game was removed, but the card is kept", err)
	}
	if card, findErr := registrar.Find("g1"); findErr != nil || card.Uninstalled {
		t.Fatalf("card = %+v, %v, want it untouched", card, findErr)
	}
	if missing(t, dir) {
		t.Fatal("files deleted although the player kept them")
	}
}

// A library that cannot drop or mark the card keeps it as it was: the error
// is a plain failure, never a removal that went through.
func TestRemoveGameWhoseLibraryStepFailsSaysNothingWasRemoved(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts RemoveOptions
	}{
		{"from the library", RemoveOptions{}},
		{"from disk only", RemoveOptions{DeleteFiles: true, KeepInLibrary: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, registrar := newTestService(t)
			dir := gameDir(t, "Game")
			before := library.Game{ID: "g1", Title: "Game", InstallDir: dir, Owned: true, InstallType: string(TypePortable)}
			registrar.put(before)
			cause := errors.New("library list cannot be saved")
			registrar.libraryErr = cause

			err := s.RemoveGame("g1", tc.opts)
			if !errors.Is(err, cause) {
				t.Fatalf("RemoveGame error = %v, want the library failure", err)
			}
			if slices.Contains(uierr.Codes(err), "install.removed_with_leftovers") {
				t.Fatalf("RemoveGame error = %v says the game was removed, but the card is still there", err)
			}
			card, findErr := registrar.Find("g1")
			if findErr != nil || !reflect.DeepEqual(card, before) {
				t.Fatalf("card = %+v, %v, want it as it was: %+v", card, findErr, before)
			}
		})
	}
}

// bookkeepingWillFail moves the installs list to a folder that cannot be
// written, while the removal journal stays writable: only the persist of
// forgetInstallations fails, not the removal of the files.
func bookkeepingWillFail(t *testing.T) (*Service, *fakeRegistrar, string) {
	t.Helper()
	s, _, registrar := newTestService(t)
	dir := gameDir(t, "Game")
	registrar.put(library.Game{
		ID:          "g1",
		Title:       "Game",
		InstallDir:  dir,
		Executable:  filepath.Join(dir, "Game.exe"),
		Owned:       true,
		InstallType: string(TypePortable),
	})
	s.mu.Lock()
	s.items = append(s.items, &Installation{ID: "i1", GameID: "g1", Status: StatusCompleted, Destination: dir})
	s.mu.Unlock()

	badStoreDir := t.TempDir()
	requireUnwritableDir(t, badStoreDir)
	s.store = newStore(badStoreDir)
	return s, registrar, dir
}

// Журнал удалений лежит в пользовательском каталоге, поэтому sweep обязан
// проверять каждую запись так же строго, как stageForRemoval проверял путь
// перед записью: только настоящий staging-каталог с суффиксом .removing.
func TestUppercaseStagingSuffixIsReservedButCannotAuthorizeDeletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Game.REMOVING-3")
	mkFile(t, filepath.Join(path, "save.dat"), 64)
	if !IsRemovalFolder(filepath.Base(path)) {
		t.Fatal("discovery would offer a staging folder as a game")
	}
	if err := sweepable(path); !errors.Is(err, errUnsafeRemoval) {
		t.Fatalf("cleanup accepted a name the installer never writes: %v", err)
	}
}

func TestSweepRemovalsRefusesEntriesThatAreNotStagingDirectories(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	lookalike := filepath.Join(outside, "Saves.removing-data")
	mkFile(t, filepath.Join(lookalike, "slot1.sav"), 64)
	target := filepath.Join(outside, "Target")
	mkFile(t, filepath.Join(target, "game.exe"), 64)
	link := filepath.Join(outside, "Link"+removingSuffix)
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	staged := filepath.Join(outside, "Game"+removingSuffix+"-1")
	mkFile(t, filepath.Join(staged, "leftover.bin"), 64)

	first := mustServiceAt(t, dir)
	for _, p := range []string{lookalike, link, "Relative" + removingSuffix, staged} {
		if err := first.removals.add(removalEntry{Path: p}); err != nil {
			t.Fatalf("add %s: %v", p, err)
		}
	}

	second := mustServiceAt(t, dir)
	second.settings = newTestSettings(t)
	if err := second.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	second.wg.Wait()
	if err := second.ServiceShutdown(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	if missing(t, lookalike) {
		t.Fatal("sweep deleted a directory whose name only contains .removing")
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("sweep removed a symlink from the journal: %v", err)
	}
	if missing(t, target) {
		t.Fatal("sweep followed a symlink and deleted its target")
	}
	if !missing(t, staged) {
		t.Fatal("a genuine staging directory with a numbered suffix survived the sweep")
	}
	remaining, err := second.removals.load()
	if err != nil {
		t.Fatalf("load journal: %v", err)
	}
	for _, p := range remaining {
		if p.Path == staged {
			t.Fatal("the finished staging entry is still journaled")
		}
	}
}
