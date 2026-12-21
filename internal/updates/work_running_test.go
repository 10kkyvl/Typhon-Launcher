package updates

import (
	"testing"
	"time"

	"typhon/internal/download"
	"typhon/internal/install"
	"typhon/internal/usagestats"
)

// blockingInstaller holds every unpack of a patch until release is closed.
type blockingInstaller struct {
	*patchInstaller
	entered chan string
	release chan struct{}
}

func (b *blockingInstaller) Start(downloadID string, opts install.StartOptions) (install.Installation, error) {
	select {
	case b.entered <- downloadID:
	default:
	}
	<-b.release
	return b.patchInstaller.Start(downloadID, opts)
}

// newPatchRun is a two-patch chain whose download of hang never ends and
// whose unpacking waits for the returned installer's release.
func newPatchRun(t *testing.T, hang string) (*Service, *blockingInstaller) {
	t.Helper()
	svc, _, _ := newPatchScenario(t, "")
	svc.releases = &fakeReleases{list: chainReleases()}
	svc.downloads = &hangingDownloads{fakeDownloads: newFakeDownloads(), hang: hang}
	inner, ok := svc.installs.(*patchInstaller)
	if !ok {
		t.Fatalf("setup: installer is %T", svc.installs)
	}
	b := &blockingInstaller{patchInstaller: inner, entered: make(chan string, 1), release: make(chan struct{})}
	svc.installs = b
	prepareChain(t, svc)
	return svc, b
}

// A patch being unpacked and applied writes the game's folder; the launcher's
// shutdown would cancel it and wait for the files to be put back, so it is
// work the self-update must not quit the launcher under.
func TestWorkRunningWhileAPatchIsApplied(t *testing.T) {
	svc, inst := newPatchRun(t, "")
	if svc.WorkRunning() {
		t.Fatal("WorkRunning() = true before the update started")
	}
	if err := svc.StartUpdate("g1"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-inst.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the update did not reach its first patch")
	}
	running := svc.WorkRunning()
	close(inst.release)
	// The update ends before any verdict: newPatchScenario's cleanup would
	// otherwise race a job still polling.
	waitUpdate(t, svc, "g1", func(u Update) bool { return u.State == StateIdle && !svc.Busy("g1") })
	if !running {
		t.Fatal("WorkRunning() = false while a patch is unpacked")
	}
	if svc.WorkRunning() {
		t.Fatal("WorkRunning() = true after the update finished")
	}
}

// An update waiting on its download is not work: the download resumes after
// a restart, and the update's job stops at once.
func TestAnUpdateWaitingOnItsDownloadIsNotWork(t *testing.T) {
	svc, inst := newPatchRun(t, "p1")
	close(inst.release)
	if err := svc.StartUpdate("g1"); err != nil {
		t.Fatal(err)
	}
	waitUpdate(t, svc, "g1", func(u Update) bool { return u.DownloadID == "task-p1" && u.Step == StepDownload })
	busy, running := svc.Busy("g1"), svc.WorkRunning()
	if err := svc.CancelUpdate("g1"); err != nil {
		t.Fatal(err)
	}
	waitUpdate(t, svc, "g1", func(Update) bool { return !svc.Busy("g1") })
	if !busy {
		t.Fatal("setup: the update's job was not running")
	}
	if running {
		t.Fatal("WorkRunning() = true for an update that waits on its download")
	}
}

// startDownloadingUpdate starts the harness's update with the given strategy
// and returns once its download of r2 runs and never ends.
func startDownloadingUpdate(t *testing.T, strategy StrategyType) *harness {
	t.Helper()
	h := newHarness(t)
	h.service.downloads = &hangingDownloads{fakeDownloads: h.downloads, hang: "r2"}
	h.plan(t)
	h.service.mustMutate(t, "local-1", func(u *Update) {
		plan := *u.Plan
		plan.Strategy = strategy
		u.Plan = &plan
	})
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	waitUpdate(t, h.service, "local-1", func(u Update) bool { return u.DownloadID != "" && u.Step == StepDownload })
	return h
}

// cancelUpdate stops the update and checks that its one download went where
// the strategy puts it: into the installation or not.
func cancelUpdate(t *testing.T, h *harness, inPlace bool) {
	t.Helper()
	if err := h.service.CancelUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	waitUpdate(t, h.service, "local-1", func(Update) bool { return !h.service.Busy("local-1") })
	h.downloads.mu.Lock()
	defer h.downloads.mu.Unlock()
	if len(h.downloads.requests) != 1 || h.downloads.requests[0].InPlace != inPlace {
		t.Fatalf("setup: download requests = %+v, want one with InPlace %v", h.downloads.requests, inPlace)
	}
}

// A torrent-reuse update downloads straight into the live installation: the
// launcher's shutdown stops that download and the next start does not resume
// it, so the self-update must wait for it.
func TestWorkRunningWhileAnInPlaceUpdateDownloads(t *testing.T) {
	h := startDownloadingUpdate(t, StrategyTorrentReuse)
	running := h.service.WorkRunning()
	cancelUpdate(t, h, true)
	if !running {
		t.Fatal("WorkRunning() = false while a torrent-reuse update downloads into the installation")
	}
	if h.service.WorkRunning() {
		t.Fatal("WorkRunning() = true after the in-place update stopped")
	}
}

// A full release downloads into the downloads folder, which resumes after a
// restart: the self-update need not wait for it.
func TestAFullReleaseDownloadIsNotWork(t *testing.T) {
	h := startDownloadingUpdate(t, StrategyFullRelease)
	running := h.service.WorkRunning()
	cancelUpdate(t, h, false)
	if running {
		t.Fatal("WorkRunning() = true for a full-release download into the downloads folder")
	}
}

// A repair writes corrected pieces into the live installation; the launcher's
// shutdown would stop it and put the files back, losing the repair.
func TestWorkRunningWhileARepairWrites(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	if h.service.WorkRunning() {
		t.Fatal("WorkRunning() = true before the repair started")
	}
	running := make(chan bool, 1)
	errs := make(chan error, 1)
	downloads := &writingDownloads{fakeDownloads: h.downloads}
	downloads.onAdd = func(download.AddRequest) {
		running <- h.service.WorkRunning()
		errs <- h.service.CancelVerify("local-1")
	}
	h.service.downloads = downloads

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop the repair: %v", err)
	}
	h.awaitJob(t, "local-1")
	if !<-running {
		t.Fatal("WorkRunning() = false while a repair writes into the installation")
	}
	if h.service.WorkRunning() {
		t.Fatal("WorkRunning() = true after the repair stopped")
	}
}

// A file check only reads the installation and is stopped at no cost: it is
// not work, and CancelVerify still stops it.
func TestAFileCheckIsNotWork(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	running := make(chan bool, 1)
	errs := make(chan error, 1)
	h.service.SetUsageRecorder(func(ev usagestats.Event) {
		if ev.Type == usagestats.TypeVerifyStarted {
			running <- h.service.WorkRunning()
			errs <- h.service.CancelVerify("local-1")
		}
	})

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop the check: %v", err)
	}
	h.awaitJob(t, "local-1")
	if <-running {
		t.Fatal("WorkRunning() = true for a file check")
	}
}

// workAtRollbackHold asks WorkRunning when the rollback asks the library for
// its hold, after the update's own hold: the rollback is under way and about
// to rename the game's folder.
type workAtRollbackHold struct {
	*fakeLibrary
	service *Service
	asked   int
	running bool
}

func (w *workAtRollbackHold) BeginUpdate(id string) (func(), error) {
	w.asked++
	if w.asked == 2 {
		w.running = w.service.WorkRunning()
	}
	return w.fakeLibrary.BeginUpdate(id)
}

// A rollback renames the game's folder away and the previous version into
// its place; the self-update must not quit the launcher in between.
func TestWorkRunningWhileARollbackRuns(t *testing.T) {
	h := newHarness(t)
	probe := &workAtRollbackHold{fakeLibrary: h.library, service: h.service}
	h.useLibrary(probe)
	h.plan(t)
	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, StateIdle)
	if h.service.WorkRunning() {
		t.Fatal("WorkRunning() = true before the rollback started")
	}

	if err := h.service.Rollback(t.Context(), "local-1"); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if probe.asked != 2 {
		t.Fatalf("library asked for %d hold(s), want the update's and the rollback's", probe.asked)
	}
	if !probe.running {
		t.Fatal("WorkRunning() = false while a rollback swaps the game's folder")
	}
	if h.service.WorkRunning() {
		t.Fatal("WorkRunning() = true after the rollback finished")
	}
}
