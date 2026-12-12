package updates

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/download"
	"typhon/internal/install"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

type emittedState struct {
	name  string
	state VerifyState
}

type emitRecorder struct {
	mu       sync.Mutex
	events   []emittedState
	degraded []degradedStatus
}

// recordEmits records every verify and repair payload the window is sent. Its
// cleanup stops the harness first, so no job goroutine reads emit while it is
// put back.
func recordEmits(t *testing.T, h *harness) *emitRecorder {
	t.Helper()
	r := &emitRecorder{}
	original := emit
	emit = func(name string, data any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		switch payload := data.(type) {
		case VerifyState:
			r.events = append(r.events, emittedState{name: name, state: payload})
		case degradedStatus:
			r.degraded = append(r.degraded, payload)
		}
	}
	t.Cleanup(func() {
		h.service.cancel()
		h.service.wg.Wait()
		emit = original
	})
	return r
}

func (r *emitRecorder) named(name string) []VerifyState {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []VerifyState
	for _, e := range r.events {
		if e.name == name {
			out = append(out, e.state)
		}
	}
	return out
}

func (r *emitRecorder) last(t *testing.T, name string) VerifyState {
	t.Helper()
	list := r.named(name)
	if len(list) == 0 {
		t.Fatalf("no %s event was sent", name)
	}
	return list[len(list)-1]
}

// stopAt asks to stop the game's check or repair from inside the run, the
// moment it reports usageType, and hands back what each stop call returned.
func (h *harness) stopAt(usageType string, calls int) <-chan error {
	errs := make(chan error, calls)
	h.service.SetUsageRecorder(func(ev usagestats.Event) {
		if ev.Type != usageType {
			return
		}
		for range calls {
			errs <- h.service.CancelVerify("local-1")
		}
	})
	return errs
}

func receiveStop(t *testing.T, errs <-chan error) error {
	t.Helper()
	select {
	case err := <-errs:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the stop was never asked")
		return nil
	}
}

func (h *harness) verdict(t *testing.T) VerifyState {
	t.Helper()
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.CheckedAt == nil {
		t.Fatalf("the first check left no verdict: %+v", state)
	}
	return state
}

func (h *harness) verifyFile(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(h.service.store.path("verify.json"))
	if err != nil {
		t.Fatalf("read verify state file: %v", err)
	}
	return body
}

// reloadedVerdict reads the verify state the way the next start does.
func (h *harness) reloadedVerdict(t *testing.T) (VerifyState, bool) {
	t.Helper()
	fresh, err := newServiceAt(h.configDir, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	list, err := fresh.store.loadVerifications()
	if err != nil {
		t.Fatalf("load verifications: %v", err)
	}
	for _, v := range list {
		if v.GameID == "local-1" {
			return v, true
		}
	}
	return VerifyState{}, false
}

func sameVerdict(t *testing.T, label string, got, want VerifyState) {
	t.Helper()
	if got.CheckedAt == nil || want.CheckedAt == nil || !got.CheckedAt.Equal(*want.CheckedAt) {
		t.Fatalf("%s: checkedAt = %v, want %v", label, got.CheckedAt, want.CheckedAt)
	}
	if got.Method != want.Method || got.Repairable != want.Repairable || got.MissingFiles != want.MissingFiles ||
		got.CorruptedPieces != want.CorruptedPieces || got.Ratio != want.Ratio || got.Error != want.Error {
		t.Fatalf("%s: verdict = %+v, want %+v", label, got, want)
	}
	if got.Running || got.Repairing {
		t.Fatalf("%s: still running: %+v", label, got)
	}
}

func installHashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	manifest, err := BuildManifest(context.Background(), dir, nil)
	if err != nil {
		t.Fatalf("hash %s: %v", dir, err)
	}
	out := map[string]string{}
	for _, e := range manifest.Entries {
		out[e.Path] = e.Hash
	}
	return out
}

func sameHashes(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for path, hash := range want {
		if got[path] != hash {
			t.Fatalf("%s hash = %q, want %q", path, got[path], hash)
		}
	}
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s is still there (stat error %v)", path, err)
	}
}

func repairCopy(h *harness) string { return h.installDir + previousSuffix + ".repair" }

func noJournal(t *testing.T, h *harness) {
	t.Helper()
	list, err := h.service.store.loadJournals()
	if err != nil {
		t.Fatalf("load journals: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("journal left on disk: %+v", list)
	}
}

func stoppedPayload(t *testing.T, label string, got VerifyState) {
	t.Helper()
	if !got.Stopped || got.Error != "" || got.Running || got.Repairing {
		t.Fatalf("%s: payload = %+v, want stopped with no error", label, got)
	}
}

func TestCancelVerifyKeepsThePreviousVerdict(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *harness)
	}{
		{name: "torrent", setup: func(_ *testing.T, h *harness) { h.withTorrent(damagedTorrentReport()) }},
		{name: "manifest", setup: func(t *testing.T, h *harness) { h.seedManifest(t) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			tc.setup(t, h)
			prior := h.verdict(t)
			onDisk := h.verifyFile(t)
			events := recordEmits(t, h)
			errs := h.stopAt(usagestats.TypeVerifyStarted, 1)

			if err := h.service.VerifyGame("local-1"); err != nil {
				t.Fatalf("verify: %v", err)
			}
			if err := receiveStop(t, errs); err != nil {
				t.Fatalf("stop a running check: %v", err)
			}
			h.awaitJob(t, "local-1")

			state, err := h.service.GetVerifyState("local-1")
			if err != nil {
				t.Fatalf("verify state: %v", err)
			}
			sameVerdict(t, "state after the stop", state, prior)
			if after := h.verifyFile(t); !bytes.Equal(after, onDisk) {
				t.Fatalf("a stopped check rewrote the state file:\nbefore %s\nafter  %s", onDisk, after)
			}
			reloaded, ok := h.reloadedVerdict(t)
			if !ok {
				t.Fatal("the verdict is gone after a reload")
			}
			sameVerdict(t, "state after a reload", reloaded, prior)

			completed := events.last(t, eventVerifyCompleted)
			stoppedPayload(t, "verify:completed", completed)
			sameVerdict(t, "verify:completed", completed, prior)
		})
	}
}

// A stop whose put-back of the verify state cannot be saved leaves memory as
// the disk has it and sends no stopped event that the disk does not back.
func TestStoppedCheckRollsBackOnPersistFailure(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	before := h.service.verifyBefore("local-1")
	h.service.emitVerify("local-1", eventVerifyStarted, func(v *VerifyState) {
		*v = VerifyState{GameID: "local-1", Method: MethodTorrent, Running: true}
	})
	onDisk := h.verifyFile(t)
	events := recordEmits(t, h)
	makeDirUnwritable(t, h.service.store.dir)

	h.service.settleStopped(h.library.games[0], eventVerifyCompleted, before)

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if !state.Running || state.CheckedAt != nil {
		t.Fatalf("memory = %+v after a failed save, want the state on disk", state)
	}
	if after := h.verifyFile(t); !bytes.Equal(after, onDisk) {
		t.Fatalf("state file changed:\nbefore %s\nafter  %s", onDisk, after)
	}
	if sent := events.named(eventVerifyCompleted); len(sent) != 0 {
		t.Fatalf("verify:completed sent without a saved state: %+v", sent)
	}
	events.mu.Lock()
	degraded := append([]degradedStatus(nil), events.degraded...)
	events.mu.Unlock()
	if len(degraded) == 0 || !degraded[len(degraded)-1].Degraded {
		t.Fatalf("update:degraded = %+v, want degraded", degraded)
	}
}

func TestCancelVerifyLeavesANeverCheckedGameUnchecked(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	events := recordEmits(t, h)
	errs := h.stopAt(usagestats.TypeVerifyStarted, 1)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop a running check: %v", err)
	}
	h.awaitJob(t, "local-1")

	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Method != MethodPending || state.CheckedAt != nil || state.Running || state.Error != "" {
		t.Fatalf("a never checked game reads as %+v after a stopped check", state)
	}
	if reloaded, ok := h.reloadedVerdict(t); ok {
		t.Fatalf("a stopped check left a stored state: %+v", reloaded)
	}
	completed := events.last(t, eventVerifyCompleted)
	stoppedPayload(t, "verify:completed", completed)
	if completed.Method != MethodPending || completed.CheckedAt != nil {
		t.Fatalf("verify:completed = %+v, want the never checked state", completed)
	}
}

func TestCancelVerifyStopsARepairBeforeTheBackup(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	prior := h.verdict(t)
	before := installHashes(t, h.installDir)
	events := recordEmits(t, h)
	errs := h.stopAt(usagestats.TypeRepairStarted, 1)

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop a running repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	if len(h.downloads.requests) != 0 {
		t.Fatalf("a repair stopped before its backup still downloaded: %+v", h.downloads.requests)
	}
	sameHashes(t, installHashes(t, h.installDir), before)
	absent(t, repairCopy(h))
	noJournal(t, h)
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	sameVerdict(t, "state after the stop", state, prior)
	completed := events.last(t, eventRepairCompleted)
	stoppedPayload(t, "repair:completed", completed)
	sameVerdict(t, "repair:completed", completed, prior)
	if held := h.library.holdsLeft(); held != 0 {
		t.Fatalf("the game folder is still held %d times", held)
	}
}

// writingDownloads starts the repair's download, writes part of it into the
// game folder and then lets the test act while the task still runs.
type writingDownloads struct {
	*fakeDownloads
	onAdd     func(req download.AddRequest)
	mu        sync.Mutex
	cancelled int
}

func (d *writingDownloads) AddTask(ctx context.Context, req download.AddRequest) (download.Download, error) {
	task, err := d.fakeDownloads.AddTask(ctx, req)
	if err != nil {
		return task, err
	}
	d.fakeDownloads.mu.Lock()
	d.tasks[task.ID].Status = download.StatusDownloading
	d.tasks[task.ID].Progress = 0.5
	d.fakeDownloads.mu.Unlock()
	if err := os.WriteFile(filepath.Join(req.Destination, "game.exe"), []byte("half written"), 0o644); err != nil {
		return download.Download{}, err
	}
	d.onAdd(req)
	return task, nil
}

func (d *writingDownloads) Cancel(string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cancelled++
	return nil
}

func (d *writingDownloads) cancels() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cancelled
}

func TestCancelVerifyPutsARepairedGameBack(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	prior := h.verdict(t)
	before := installHashes(t, h.installDir)
	events := recordEmits(t, h)
	errs := make(chan error, 1)
	downloads := &writingDownloads{fakeDownloads: h.downloads}
	downloads.onAdd = func(download.AddRequest) {
		if _, err := os.Stat(repairCopy(h)); err != nil {
			t.Errorf("the download started before the copy was set aside: %v", err)
		}
		errs <- h.service.CancelVerify("local-1")
	}
	h.service.downloads = downloads

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop a running repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	if downloads.cancels() == 0 {
		t.Fatal("the repair's download was left running")
	}
	sameHashes(t, installHashes(t, h.installDir), before)
	absent(t, repairCopy(h))
	absent(t, h.installDir+replacedSuffix)
	noJournal(t, h)
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	sameVerdict(t, "state after the stop", state, prior)
	reloaded, ok := h.reloadedVerdict(t)
	if !ok {
		t.Fatal("the verdict is gone after a reload")
	}
	sameVerdict(t, "state after a reload", reloaded, prior)
	completed := events.last(t, eventRepairCompleted)
	stoppedPayload(t, "repair:completed", completed)
	sameVerdict(t, "repair:completed", completed, prior)
}

func TestCancelVerifyReportsAFailedPutBackAsAnError(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	errs := make(chan error, 1)
	downloads := &writingDownloads{fakeDownloads: h.downloads}
	downloads.onAdd = func(download.AddRequest) {
		if err := os.RemoveAll(repairCopy(h)); err != nil {
			t.Errorf("remove the copy: %v", err)
		}
		errs <- h.service.CancelVerify("local-1")
	}
	h.service.downloads = downloads

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if err := receiveStop(t, errs); err != nil {
		t.Fatalf("stop a running repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	completed := events.last(t, eventRepairCompleted)
	if completed.Stopped || !strings.HasPrefix(completed.Error, "typhon:"+uierr.Code(errSwapFailed)+":") {
		t.Fatalf("repair:completed = %+v, want the put-back error with its code", completed)
	}
	list, err := h.service.store.loadJournals()
	if err != nil {
		t.Fatalf("load journals: %v", err)
	}
	if len(list) != 1 || list[0].GameID != "local-1" {
		t.Fatalf("journals = %+v, want the repair's journal kept for the next start", list)
	}
}

// addingDownloads writes part of the repair into the game folder and then
// holds AddTask until the run's context ends, as a download manager does that
// is still adding the task when the stop comes.
type addingDownloads struct {
	*fakeDownloads
	adding chan struct{}
}

func (d *addingDownloads) AddTask(ctx context.Context, req download.AddRequest) (download.Download, error) {
	if err := os.WriteFile(filepath.Join(req.Destination, "game.exe"), []byte("half written"), 0o644); err != nil {
		return download.Download{}, err
	}
	close(d.adding)
	<-ctx.Done()
	return download.Download{}, ctx.Err()
}

func TestCancelVerifyPutsBackARepairStoppedWhileItsDownloadIsAdded(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	prior := h.verdict(t)
	before := installHashes(t, h.installDir)
	events := recordEmits(t, h)
	downloads := &addingDownloads{fakeDownloads: h.downloads, adding: make(chan struct{})}
	h.service.downloads = downloads

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	select {
	case <-downloads.adding:
	case <-time.After(10 * time.Second):
		t.Fatal("the repair never added its download")
	}
	if _, err := os.Stat(repairCopy(h)); err != nil {
		t.Fatalf("the download is added before the copy was set aside: %v", err)
	}
	if err := h.service.CancelVerify("local-1"); err != nil {
		t.Fatalf("stop a running repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	sameHashes(t, installHashes(t, h.installDir), before)
	absent(t, repairCopy(h))
	absent(t, h.installDir+replacedSuffix)
	noJournal(t, h)
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	sameVerdict(t, "state after the stop", state, prior)
	completed := events.last(t, eventRepairCompleted)
	stoppedPayload(t, "repair:completed", completed)
	sameVerdict(t, "repair:completed", completed, prior)
}

// A stored verdict that describes another version or folder is not shown by
// GetVerifyState; a stopped check puts it back on disk as it was and tells the
// window what GetVerifyState gives, never the stale verdict.
func TestCancelVerifyDoesNotShowAVerdictOfAnotherInstall(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, h *harness)
	}{
		{name: "another version", change: func(_ *testing.T, h *harness) {
			h.library.mu.Lock()
			h.library.games[0].Version = "1.1"
			h.library.mu.Unlock()
		}},
		{name: "another folder", change: func(t *testing.T, h *harness) {
			moved := h.installDir + "-moved"
			if err := os.Rename(h.installDir, moved); err != nil {
				t.Fatal(err)
			}
			h.library.mu.Lock()
			h.library.games[0].InstallDir = moved
			h.library.games[0].Executable = filepath.Join(moved, "game.exe")
			h.library.mu.Unlock()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.seedManifest(t)
			prior := h.verdict(t)
			onDisk := h.verifyFile(t)
			tc.change(t, h)
			events := recordEmits(t, h)
			errs := h.stopAt(usagestats.TypeVerifyStarted, 1)

			if err := h.service.VerifyGame("local-1"); err != nil {
				t.Fatalf("verify: %v", err)
			}
			if err := receiveStop(t, errs); err != nil {
				t.Fatalf("stop a running check: %v", err)
			}
			h.awaitJob(t, "local-1")

			completed := events.last(t, eventVerifyCompleted)
			stoppedPayload(t, "verify:completed", completed)
			if completed.Method != MethodPending || completed.CheckedAt != nil || completed.Repairable ||
				completed.TotalBytes != 0 {
				t.Fatalf("verify:completed = %+v, want the pending state of an unchecked install", completed)
			}
			state, err := h.service.GetVerifyState("local-1")
			if err != nil {
				t.Fatalf("verify state: %v", err)
			}
			if state.Method != MethodPending || state.CheckedAt != nil {
				t.Fatalf("verify state = %+v, want pending", state)
			}
			if after := h.verifyFile(t); !bytes.Equal(after, onDisk) {
				t.Fatalf("a stopped check rewrote the state file:\nbefore %s\nafter  %s", onDisk, after)
			}
			reloaded, ok := h.reloadedVerdict(t)
			if !ok {
				t.Fatal("the stored verdict is gone after a reload")
			}
			sameVerdict(t, "stored verdict after a reload", reloaded, prior)
		})
	}
}

func TestCancelVerifyRefusesAnUpdate(t *testing.T) {
	h := newHarness(t)
	h.plan(t)
	h.service.downloads = &blockingDownloads{h.downloads}

	if err := h.service.StartUpdate("local-1"); err != nil {
		t.Fatalf("start update: %v", err)
	}
	err := h.service.CancelVerify("local-1")
	if uierr.Code(err) != uierr.Code(errBusy) {
		t.Fatalf("stop of an update = %v, want code %s", err, uierr.Code(errBusy))
	}
	if !h.service.Busy("local-1") {
		t.Fatal("the refused stop ended the update")
	}
	if err := h.service.CancelUpdate("local-1"); err != nil {
		t.Fatalf("cancel update: %v", err)
	}
	h.awaitJob(t, "local-1")
	if h.service.Busy("local-1") {
		t.Fatal("CancelUpdate no longer stops an update")
	}
}

func TestCancelVerifyWithNothingRunning(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	if err := h.service.CancelVerify("local-1"); uierr.Code(err) != uierr.Code(errNotTracked) {
		t.Fatalf("stop with nothing running = %v, want code %s", err, uierr.Code(errNotTracked))
	}
	h.verdict(t)
	if err := h.service.CancelVerify("local-1"); uierr.Code(err) != uierr.Code(errNotTracked) {
		t.Fatalf("stop after the check ended = %v, want code %s", err, uierr.Code(errNotTracked))
	}
}

func TestCancelVerifyTwice(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	prior := h.verdict(t)
	events := recordEmits(t, h)
	errs := h.stopAt(usagestats.TypeVerifyStarted, 2)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for i := range 2 {
		if err := receiveStop(t, errs); err != nil {
			t.Fatalf("stop %d: %v", i+1, err)
		}
	}
	h.awaitJob(t, "local-1")
	if err := h.service.CancelVerify("local-1"); uierr.Code(err) != uierr.Code(errNotTracked) {
		t.Fatalf("stop after the run ended = %v, want code %s", err, uierr.Code(errNotTracked))
	}
	completed := events.named(eventVerifyCompleted)
	if len(completed) != 1 {
		t.Fatalf("verify:completed sent %d times, want once", len(completed))
	}
	stoppedPayload(t, "verify:completed", completed[0])
	sameVerdict(t, "verify:completed", completed[0], prior)
}

// The stop and the run's own end race in both orders: a stop that lands first
// keeps the old verdict and says stopped, one that lands after the result
// leaves the new verdict and says nothing about a stop. Neither carries an
// error, and the run ends exactly once.
func TestCancelVerifyRacesTheRunsOwnEnd(t *testing.T) {
	t.Run("stop after the end", func(t *testing.T) {
		h := newHarness(t)
		h.withTorrent(damagedTorrentReport())
		prior := h.verdict(t)
		events := recordEmits(t, h)
		state := h.verdict(t)
		if err := h.service.CancelVerify("local-1"); uierr.Code(err) != uierr.Code(errNotTracked) {
			t.Fatalf("stop after the end = %v, want code %s", err, uierr.Code(errNotTracked))
		}
		if state.CheckedAt.Before(*prior.CheckedAt) {
			t.Fatalf("the second check left the first verdict: %+v", state)
		}
		completed := events.last(t, eventVerifyCompleted)
		if completed.Stopped || completed.Error != "" || completed.CheckedAt == nil {
			t.Fatalf("verify:completed = %+v, want a fresh verdict", completed)
		}
	})
	t.Run("stop and end at once", func(t *testing.T) {
		for i := range 20 {
			t.Run(strconv.Itoa(i), func(t *testing.T) { raceStopWithEnd(t) })
		}
	})
}

func raceStopWithEnd(t *testing.T) {
	t.Helper()
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	prior := h.verdict(t)
	events := recordEmits(t, h)
	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.service.CancelVerify("local-1") }()
	err := receiveStop(t, stopped)
	h.awaitJob(t, "local-1")
	if err != nil && uierr.Code(err) != uierr.Code(errNotTracked) {
		t.Fatalf("stop = %v", err)
	}
	completed := events.named(eventVerifyCompleted)
	if len(completed) != 1 {
		t.Fatalf("verify:completed sent %d times, want once", len(completed))
	}
	if completed[0].Error != "" {
		t.Fatalf("verify:completed carries an error: %+v", completed[0])
	}
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if completed[0].Stopped {
		sameVerdict(t, "state after a stop", state, prior)
	} else if state.CheckedAt == nil || state.CheckedAt.Before(*prior.CheckedAt) {
		t.Fatalf("a finished check left %+v", state)
	}
}

func TestShutdownDuringAStoppedRepairEnds(t *testing.T) {
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	before := installHashes(t, h.installDir)
	added := make(chan struct{})
	downloads := &writingDownloads{fakeDownloads: h.downloads}
	downloads.onAdd = func(download.AddRequest) { close(added) }
	h.service.downloads = downloads

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	select {
	case <-added:
	case <-time.After(10 * time.Second):
		t.Fatal("the repair never started its download")
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Go(func() { results <- h.service.CancelVerify("local-1") })
	wg.Go(func() { results <- h.service.ServiceShutdown() })
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown hung behind a stopped repair")
	}
	close(results)
	for err := range results {
		if err != nil && uierr.Code(err) != uierr.Code(errNotTracked) {
			t.Fatalf("stop or shutdown: %v", err)
		}
	}
	sameHashes(t, installHashes(t, h.installDir), before)
	absent(t, repairCopy(h))
	noJournal(t, h)
}

// A launcher killed while a stopped repair puts the files back leaves the
// journal; the next start finishes the put-back from it.
func TestStartupPutsBackARepairKilledInItsStop(t *testing.T) {
	cases := []struct {
		name string
		kill func(t *testing.T, h *harness)
	}{
		{name: "killed between the journal and the put-back", kill: func(*testing.T, *harness) {}},
		{name: "killed between moving the damaged files aside and moving the copy back", kill: func(t *testing.T, h *harness) {
			if err := os.Rename(h.installDir, h.installDir+replacedSuffix); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.withTorrent(damagedTorrentReport())
			prior := h.verdict(t)
			before := installHashes(t, h.installDir)
			if err := install.CopyDirVerified(t.Context(), h.installDir, repairCopy(h), nil); err != nil {
				t.Fatalf("set the copy aside: %v", err)
			}
			if err := h.service.store.saveJournals([]SwapJournal{{
				GameID:     "local-1",
				Kind:       JournalInplace,
				InstallDir: h.installDir,
				Previous:   repairCopy(h),
				Version:    "1.0",
				StartedAt:  time.Now(),
			}}); err != nil {
				t.Fatalf("save journal: %v", err)
			}
			writeFile(t, h.installDir, "game.exe", "half written")
			tc.kill(t, h)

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
			absent(t, h.installDir+replacedSuffix)
			journals, err := next.store.loadJournals()
			if err != nil {
				t.Fatalf("load journals: %v", err)
			}
			if len(journals) != 0 {
				t.Fatalf("journal left after recovery: %+v", journals)
			}
			state, err := next.GetVerifyState("local-1")
			if err != nil {
				t.Fatalf("verify state: %v", err)
			}
			sameVerdict(t, "state after recovery", state, prior)
		})
	}
}
