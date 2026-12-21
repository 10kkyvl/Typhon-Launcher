package updates

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/download"
	"typhon/internal/install"
	"typhon/internal/uierr"
)

// closeGamesDir takes the right to look into the folder that holds the game
// and its copy, so a Stat of the copy fails with a permission error rather
// than "not found"; the returned call gives the right back.
func closeGamesDir(t *testing.T, dir string) func() {
	t.Helper()
	return closeDirAs(t, dir, 0o600)
}

// closeDirAs gives dir mode until the returned call opens it again.
func closeDirAs(t *testing.T, dir string, mode os.FileMode) func() {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil { //nolint:gosec // G302: the folder is closed for a moment to fail what the test names
		t.Errorf("close %s: %v", dir, err)
	}
	var once sync.Once
	open := func() {
		once.Do(func() {
			if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // G302: the rights closed above are given back
				t.Errorf("open %s: %v", dir, err)
			}
		})
	}
	t.Cleanup(open)
	return open
}

func readGameFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "game.exe"))
	if err != nil {
		t.Fatalf("read game.exe in %s: %v", dir, err)
	}
	return string(data)
}

func journalsOnDisk(t *testing.T, s *Service) []SwapJournal {
	t.Helper()
	list, err := s.store.loadJournals()
	if err != nil {
		t.Fatalf("load journals: %v", err)
	}
	return list
}

// A copy that cannot be looked at is not a missing copy: putting a stopped
// repair back fails with the cause, the journal stays, nothing is touched, and
// the next start, with the rights back, puts the copy in place.
func TestPutBackOfARepairTellsAnUnreadableCopyFromAMissingOne(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	before := installHashes(t, h.installDir)
	if err := install.CopyDirVerified(t.Context(), h.installDir, repairCopy(h), nil); err != nil {
		t.Fatalf("set the copy aside: %v", err)
	}
	if err := h.service.setJournal(SwapJournal{
		GameID: "local-1", Kind: JournalInplace, InstallDir: h.installDir, Previous: repairCopy(h), Version: "1.0", StartedAt: time.Now(),
	}); err != nil {
		t.Fatalf("journal: %v", err)
	}
	writeFile(t, h.installDir, "game.exe", "half written")
	open := closeGamesDir(t, filepath.Dir(h.installDir))

	err := h.service.putBackRepair("local-1", h.installDir, "", repairCopy(h))

	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("put back with an unreadable copy = %v, want the permission error as its cause", err)
	}
	if got := journalsOnDisk(t, h.service); len(got) != 1 {
		t.Fatalf("journals = %+v, want the repair's journal kept", got)
	}
	open()
	if got := readGameFile(t, h.installDir); got != "half written" {
		t.Fatalf("game.exe = %q, want the game folder untouched", got)
	}
	if _, err := os.Stat(repairCopy(h)); err != nil {
		t.Fatalf("the copy is gone: %v", err)
	}

	next, err := newServiceAt(h.configDir, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	next.library = h.library
	next.releases = h.releases
	next.downloads = h.downloads
	if err := next.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		if err := next.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	sameHashes(t, installHashes(t, h.installDir), before)
	absent(t, repairCopy(h))
	if got := journalsOnDisk(t, next); len(got) != 0 {
		t.Fatalf("journal left after recovery: %+v", got)
	}
}

// lockingDownloads writes into the game folder as an in-place download does,
// then takes the rights on a folder and refuses the task. By default that is
// the folder that holds the game and its copy, so the undo that follows
// cannot see the copy; stateDir names the state folder instead, and with
// both set both folders are closed.
type lockingDownloads struct {
	*fakeDownloads
	t        *testing.T
	refusal  error
	stateDir string
	both     bool
	mu       sync.Mutex
	open     func()
}

func (d *lockingDownloads) AddTask(_ context.Context, req download.AddRequest) (download.Download, error) {
	if err := os.WriteFile(filepath.Join(req.Destination, "game.exe"), []byte("half written"), 0o644); err != nil {
		return download.Download{}, err
	}
	var open func()
	if d.stateDir == "" || d.both {
		open = closeGamesDir(d.t, filepath.Dir(req.Destination))
	}
	if d.stateDir != "" && !d.both {
		open = closeDirAs(d.t, d.stateDir, 0o500)
	}
	if d.both {
		games, state := open, closeDirAs(d.t, d.stateDir, 0o500)
		open = func() {
			games()
			state()
		}
	}
	d.mu.Lock()
	d.open = open
	d.mu.Unlock()
	return download.Download{}, d.refusal
}

func (d *lockingDownloads) opener(t *testing.T) func() {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		t.Fatal("the download was never asked for")
	}
	return d.open
}

// An in-place update whose download is refused puts the copy back; when the
// copy cannot be looked at, the update's error carries both causes with the
// code that says the files were not put back, the journal stays and the next
// start finishes the job.
func TestFailedUndoOfAnInPlaceUpdateKeepsItsJournal(t *testing.T) {
	skipOnWindowsPermissions(t)
	svc, lib, downloads, installDir := newInPlaceScenario(t)
	refusal := errors.New("the tracker refused the task")
	locking := &lockingDownloads{fakeDownloads: downloads, t: t, refusal: refusal}
	svc.downloads = locking

	err := svc.applyTorrentReuse(context.Background(), inPlacePlan("g1"))

	if !errors.Is(err, refusal) || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("update = %v, want both the refusal and the failed put-back", err)
	}
	if code := uierr.Code(err); code != "updates.put_back_failed" {
		t.Fatalf("code = %q (%v), want updates.put_back_failed", code, err)
	}
	if got := journalsOnDisk(t, svc); len(got) != 1 {
		t.Fatalf("journals = %+v, want the update's journal kept", got)
	}
	locking.opener(t)()
	if got := readGameFile(t, installDir); got != "half written" {
		t.Fatalf("game.exe = %q, want the game folder untouched by the failed put-back", got)
	}
	if got := readGameFile(t, installDir+previousSuffix); got != "v1.0" {
		t.Fatalf("copy game.exe = %q, want the copy kept", got)
	}

	next, err := newServiceAt(filepath.Join(filepath.Dir(filepath.Dir(installDir)), "config"), nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	next.library = lib
	next.downloads = downloads
	if err := next.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		if err := next.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	if got := readGameFile(t, installDir); got != "v1.0" {
		t.Fatalf("game.exe after recovery = %q, want the copy back", got)
	}
	absent(t, installDir+previousSuffix)
	if got := journalsOnDisk(t, next); len(got) != 0 {
		t.Fatalf("journal left after recovery: %+v", got)
	}
}

// The same for a repair: the player reads that the files were not put back,
// with both causes behind it, and the journal stays for the next start.
func TestFailedUndoOfARepairSaysTheFilesWereNotPutBack(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	refusal := errors.New("the tracker refused the task")
	locking := &lockingDownloads{fakeDownloads: h.downloads, t: t, refusal: refusal}
	h.service.downloads = locking

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	h.awaitJob(t, "local-1")
	locking.opener(t)()

	end := events.last(t, EventRepairCompleted)
	if !strings.HasPrefix(end.Error, "typhon:updates.put_back_failed:") || !strings.Contains(end.Error, refusal.Error()) ||
		!strings.Contains(end.Error, "permission denied") {
		t.Fatalf("repair:completed error = %q, want updates.put_back_failed with both causes", end.Error)
	}
	if got := journalsOnDisk(t, h.service); len(got) != 1 {
		t.Fatalf("journals = %+v, want the repair's journal kept", got)
	}
	if got := readGameFile(t, h.installDir); got != "half written" {
		t.Fatalf("game.exe = %q, want the game folder untouched by the failed put-back", got)
	}
}

// An undo that put the files back but could not clear its journal is not a
// failed undo: the update answers its own failure alone, the files are back,
// and the next start clears the journal it finds with the copy already gone.
func TestUndoThatCannotClearItsJournalStillReportsTheFailureItUndid(t *testing.T) {
	skipOnWindowsPermissions(t)
	svc, lib, downloads, installDir := newInPlaceScenario(t)
	configDir := filepath.Join(filepath.Dir(filepath.Dir(installDir)), "config")
	refusal := errors.New("the tracker refused the task")
	locking := &lockingDownloads{fakeDownloads: downloads, t: t, refusal: refusal, stateDir: configDir}
	svc.downloads = locking

	err := svc.applyTorrentReuse(context.Background(), inPlacePlan("g1"))

	if !errors.Is(err, refusal) || errors.Is(err, errSwapFailed) || uierr.Code(err) == "updates.put_back_failed" {
		t.Fatalf("update = %v, want the refusal alone: the files are back", err)
	}
	locking.opener(t)()
	if got := readGameFile(t, installDir); got != "v1.0" {
		t.Fatalf("game.exe = %q, want the copy back", got)
	}
	absent(t, installDir+previousSuffix)
	if got := journalsOnDisk(t, svc); len(got) != 1 {
		t.Fatalf("journals = %+v, want the journal the clear could not remove", got)
	}

	next, err := newServiceAt(configDir, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	next.library = lib
	next.downloads = downloads
	if err := next.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		if err := next.ServiceShutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	if got := readGameFile(t, installDir); got != "v1.0" {
		t.Fatalf("game.exe after the next start = %q, want the files left as they were", got)
	}
	if got := journalsOnDisk(t, next); len(got) != 0 {
		t.Fatalf("journal left after the next start: %+v", got)
	}
}

// A repair whose undo failed and whose end cannot be saved either still says
// first that the files were not put back; the unsaved state comes after.
func TestUnsavedEndOfAFailedUndoSaysTheFilesWereNotPutBackFirst(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	refusal := errors.New("the tracker refused the task")
	locking := &lockingDownloads{fakeDownloads: h.downloads, t: t, refusal: refusal, stateDir: h.service.store.dir, both: true}
	h.service.downloads = locking

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	end := events.last(t, EventRepairCompleted)
	if !strings.Contains(end.Error, refusal.Error()) || !strings.Contains(end.Error, "permission denied") {
		t.Fatalf("repair:completed error = %q, want both causes of the failed undo", end.Error)
	}
	endedUnsaved(t, h, events, EventRepairCompleted, "updates.put_back_failed", locking.opener(t), true)
}
