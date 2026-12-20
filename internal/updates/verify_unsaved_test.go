package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/download"
	"typhon/internal/usagestats"
)

// closeStateDir makes the state folder refuse writes and hands back the call
// that opens it again; the cleanup opens it in any case. Unlike
// makeDirUnwritable it may be called from a job's goroutine.
func closeStateDir(t *testing.T, h *harness) func() {
	t.Helper()
	return lockStateDir(t, h, 0o500)
}

// lockStateDir gives the state folder mode until the returned call opens it
// again: 0o500 refuses writes, 0o000 reads as well.
func lockStateDir(t *testing.T, h *harness, mode os.FileMode) func() {
	t.Helper()
	dir := h.service.store.dir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil { //nolint:gosec // G302: the folder is closed for a moment to fail the state's save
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

// closeStateDirAt closes the state folder the moment the run reports
// usageType, after the state it started with is on disk.
func (h *harness) closeStateDirAt(t *testing.T, usageType string) <-chan func() {
	opened := make(chan func(), 1)
	var once sync.Once
	h.service.SetUsageRecorder(func(ev usagestats.Event) {
		if ev.Type == usageType {
			once.Do(func() { opened <- closeStateDir(t, h) })
		}
	})
	return opened
}

// closedBy is the opener of the folder the run closed; the run has ended.
func closedBy(t *testing.T, opened <-chan func()) func() {
	t.Helper()
	select {
	case open := <-opened:
		return open
	default:
		t.Fatal("the run ended without closing the state folder")
		return nil
	}
}

// restartedState is what the next start shows for the game, read by a new
// service on the same state folder.
func (h *harness) restartedState(t *testing.T) VerifyState {
	t.Helper()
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
	state, err := next.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state after a restart: %v", err)
	}
	return state
}

// tsCode is the code the window reads from an error text: the first one in
// it (frontend/src/lib/i18n/errors.ts).
var tsCode = regexp.MustCompile(`typhon:([a-z0-9_]+(?:\.[a-z0-9_]+)*)`)

func firstCode(text string) string {
	if m := tsCode.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// endedUnsaved checks a check or a repair whose end could not be saved: the
// window hears event once, the run over, the player reading code first and
// updates.verify_state_unsaved among the codes, with what GetVerifyState
// answers right after; update:degraded goes out; memory shows what a restart
// shows; and a new check is accepted, unless the run also left its journal,
// which holds every job of the game until the next start finishes it.
func endedUnsaved(t *testing.T, h *harness, events *emitRecorder, event, code string, open func(), journalLeft bool) {
	t.Helper()
	sent := events.named(event)
	if len(sent) != 1 {
		t.Fatalf("%s sent %d time(s): %+v, want once", event, len(sent), sent)
	}
	end := sent[0]
	if got := firstCode(end.Error); got != code || !strings.Contains(end.Error, "typhon:updates.verify_state_unsaved:") {
		t.Fatalf("%s error = %q, want %s first and updates.verify_state_unsaved among the codes", event, end.Error, code)
	}
	if end.Running || end.Repairing || end.Stopped {
		t.Fatalf("%s = %+v, want the run over and reported as an error", event, end)
	}
	events.mu.Lock()
	degraded := append([]DegradedStatus(nil), events.degraded...)
	events.mu.Unlock()
	if len(degraded) == 0 || !degraded[len(degraded)-1].Degraded {
		t.Fatalf("update:degraded = %+v, want degraded", degraded)
	}
	h.awaitJob(t, "local-1")
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	if state.Running || state.Repairing {
		t.Fatalf("memory = %+v, want the run over", state)
	}
	shown := state
	shown.Error = end.Error
	if !reflect.DeepEqual(end, shown) {
		t.Fatalf("%s = %+v,\nGetVerifyState right after = %+v", event, end, state)
	}

	open()
	if restarted := h.restartedState(t); !reflect.DeepEqual(state, restarted) {
		t.Fatalf("memory = %+v,\nafter a restart %+v", state, restarted)
	}
	err = h.service.VerifyGame("local-1")
	if journalLeft {
		if !errors.Is(err, errBusy) {
			t.Fatalf("a new check with the journal left = %v, want updates.busy", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("a new check after the unsaved end = %v", err)
	}
	h.awaitJob(t, "local-1")
}

func TestFinishedCheckEndsWhenItsStateCannotBeSaved(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	events := recordEmits(t, h)
	opened := h.closeStateDirAt(t, usagestats.TypeVerifyStarted)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	endedUnsaved(t, h, events, eventVerifyCompleted, "updates.verify_state_unsaved", closedBy(t, opened), false)
}

// The repair fails at its first write in the closed folder, the journal of
// its copy.
func TestFailedRepairEndsWhenItsStateCannotBeSaved(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	opened := h.closeStateDirAt(t, usagestats.TypeRepairStarted)

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	h.awaitJob(t, "local-1")

	endedUnsaved(t, h, events, eventRepairCompleted, "updates.verify_state_unsaved", closedBy(t, opened), false)
}

// closingDownloads closes the state folder when the repair sees its download
// done, before the repair writes its end.
type closingDownloads struct {
	*fakeDownloads
	close func()
}

func (d *closingDownloads) Get(id string) (download.Download, error) {
	got, err := d.fakeDownloads.Get(id)
	if err == nil && got.Status == download.StatusCompleted {
		d.close()
	}
	return got, err
}

// The download of the repair is done when the folder closes: the repair's end
// (clearing its journal, then its state) cannot be written.
func TestFinishedRepairEndsWhenItsStateCannotBeSaved(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	events := recordEmits(t, h)
	var once sync.Once
	var open func()
	h.service.downloads = &closingDownloads{fakeDownloads: h.downloads, close: func() {
		once.Do(func() { open = closeStateDir(t, h) })
	}}

	if err := h.service.RepairGame("local-1"); err != nil {
		t.Fatalf("repair: %v", err)
	}
	h.awaitJob(t, "local-1")
	if open == nil {
		t.Fatal("the repair never saw its download done")
	}

	endedUnsaved(t, h, events, eventRepairCompleted, "updates.verify_state_unsaved", open, true)
}

// closeStateDirOnEvent closes the state folder once the window has been sent
// name, after the state that event carries is on disk.
func closeStateDirOnEvent(t *testing.T, h *harness, name string) <-chan func() {
	opened := make(chan func(), 1)
	var once sync.Once
	recorded := emit
	emit = func(event string, data any) {
		recorded(event, data)
		if event == name {
			once.Do(func() { opened <- closeStateDir(t, h) })
		}
	}
	t.Cleanup(func() { emit = recorded })
	return opened
}

// The other ends of a run go through the same place: a check that fails, a
// check by the manifest, and the manifest a check builds.
func TestOtherEndsOfACheckEndWhenTheirStateCannotBeSaved(t *testing.T) {
	for _, tc := range []struct {
		name      string
		firstCode string
		setup     func(t *testing.T, h *harness)
		start     func(h *harness) error
	}{
		{"failed check", "updates.verify_failed", func(_ *testing.T, h *harness) {
			h.withTorrent(damagedTorrentReport())
			h.downloads.reuseErr = errors.New("the torrent cannot be read")
		}, func(h *harness) error { return h.service.VerifyGame("local-1") }},
		{"check by the manifest", "updates.verify_state_unsaved", func(t *testing.T, h *harness) { h.seedManifest(t) },
			func(h *harness) error { return h.service.VerifyGame("local-1") }},
		{"manifest build", "updates.manifest_unsaved", func(_ *testing.T, h *harness) { h.withTorrent(damagedTorrentReport()) },
			func(h *harness) error { return h.service.BuildManifest("local-1") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skipOnWindowsPermissions(t)
			h := newHarness(t)
			tc.setup(t, h)
			events := recordEmits(t, h)
			opened := closeStateDirOnEvent(t, h, eventVerifyStarted)

			if err := tc.start(h); err != nil {
				t.Fatalf("start: %v", err)
			}
			h.awaitJob(t, "local-1")

			endedUnsaved(t, h, events, eventVerifyCompleted, tc.firstCode, closedBy(t, opened), false)
		})
	}
}

// A start that cannot be saved is handled as before: it is rolled back and
// not sent; only the end of the run is told.
func TestUnsavedStartOfACheckIsNotSent(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	events := recordEmits(t, h)
	open := closeStateDir(t, h)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	if sent := events.named(eventVerifyStarted); len(sent) != 0 {
		t.Fatalf("verify:started sent without a saved state: %+v", sent)
	}
	endedUnsaved(t, h, events, eventVerifyCompleted, "updates.verify_state_unsaved", open, false)
}

// A verdict saved for an earlier version of the game is not shown as the end
// of a check of the current one: the payload is what GetVerifyState answers,
// pending, with the error.
func TestUnsavedEndShowsNoVerdictOfAnotherVersion(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.verdict(t)
	h.library.mu.Lock()
	h.library.games[0].Version = "2.0"
	h.library.mu.Unlock()
	events := recordEmits(t, h)
	open := closeStateDir(t, h)

	if err := h.service.VerifyGame("local-1"); !errors.Is(err, errNoIdentity) {
		t.Fatalf("verify of a version with no identity = %v, want updates.no_identity", err)
	}

	end := events.last(t, eventVerifyCompleted)
	if end.Method != MethodPending || end.CheckedAt != nil || end.CorruptedPieces != 0 || end.Repairable {
		t.Fatalf("verify:completed = %+v, want no verdict of version 1.0", end)
	}
	if !strings.HasPrefix(end.Error, "typhon:updates.verify_state_unsaved:") {
		t.Fatalf("verify:completed error = %q, want updates.verify_state_unsaved", end.Error)
	}
	state, err := h.service.GetVerifyState("local-1")
	if err != nil {
		t.Fatalf("verify state: %v", err)
	}
	shown := state
	shown.Error = end.Error
	if !reflect.DeepEqual(end, shown) {
		t.Fatalf("verify:completed = %+v,\nGetVerifyState right after = %+v", end, state)
	}
	open()
	if restarted := h.restartedState(t); !reflect.DeepEqual(state, restarted) {
		t.Fatalf("memory = %+v,\nafter a restart %+v", state, restarted)
	}
}

// A run that failed with its own code says that code first; the unsaved state
// comes after it.
func TestUnsavedEndOfAFailedCheckSaysItsOwnFailureFirst(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	h.downloads.reuseErr = fmt.Errorf("%w: the torrent cannot be read", errDownloadFailed)
	events := recordEmits(t, h)
	opened := closeStateDirOnEvent(t, h, eventVerifyStarted)

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	endedUnsaved(t, h, events, eventVerifyCompleted, "updates.download_failed", closedBy(t, opened), false)
}

// When the state file cannot even be read back, memory takes the entry as it
// stood before this end, run flags cleared, and the run still ends once.
func TestUnsavedEndWhenTheStateFileCannotBeRead(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	h.withTorrent(damagedTorrentReport())
	events := recordEmits(t, h)
	opened := make(chan func(), 1)
	var once sync.Once
	h.service.SetUsageRecorder(func(ev usagestats.Event) {
		if ev.Type == usagestats.TypeVerifyStarted {
			once.Do(func() { opened <- lockStateDir(t, h, 0o000) })
		}
	})

	if err := h.service.VerifyGame("local-1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	h.awaitJob(t, "local-1")

	h.service.mu.Lock()
	entry, ok := h.service.verifications["local-1"]
	var memory VerifyState
	if ok {
		memory = *entry
	}
	h.service.mu.Unlock()
	if !ok || memory.Method != MethodTorrent || memory.Running || memory.CheckedAt != nil {
		t.Fatalf("memory = %+v (present %v), want the started entry with its run over", memory, ok)
	}
	endedUnsaved(t, h, events, eventVerifyCompleted, "updates.verify_state_unsaved", closedBy(t, opened), false)
}
