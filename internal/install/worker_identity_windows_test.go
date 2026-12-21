//go:build windows

package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// ownCreation is this test process's start time as the OS records it: the test
// process stands in for a process that holds the worker's recorded pid.
func ownCreation(t *testing.T) int64 {
	t.Helper()
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		t.Fatalf("own process times: %v", err)
	}
	return creation.Nanoseconds()
}

// writeRawWorkerState writes the state file as the worker does, with the start
// time the worker recorded for itself.
func writeRawWorkerState(t *testing.T, path string, pid int, started int64) {
	t.Helper()
	data := fmt.Sprintf(`{"pid": %d, "started": %d, "phase": "installing", "code": 0, "done": false, "error": ""}`, pid, started)
	if err := writeWorkerFile(path, []byte(data)); err != nil {
		t.Fatalf("write worker state: %v", err)
	}
}

// The worker writes its own start time next to its pid, and that pair reads
// back as a live worker.
func TestWorkerRecordsTheStartTimeItIsKnownBy(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	install := workerInstall
	var seen workerState
	workerInstall = func(context.Context, workerSpec, []string) (int, error) {
		got, found, err := readWorkerState(state)
		if err != nil || !found {
			t.Errorf("state while installing = %+v found = %v err = %v", got, found, err)
		}
		seen = got
		return 0, nil
	}
	t.Cleanup(func() { workerInstall = install })

	if err := runWorkerSpec(withInstaller(t, workerSpec{ID: "w1", Run: "r1", StatePath: state, Destination: t.TempDir()})); err != nil {
		t.Fatalf("runWorkerSpec: %v", err)
	}
	if seen.PID != os.Getpid() || seen.Started != ownCreation(t) {
		t.Fatalf("state while installing = pid %d started %d, want pid %d started %d", seen.PID, seen.Started, os.Getpid(), ownCreation(t))
	}
	alive, err := workerProcessAlive(seen.PID, seen.Started)
	if err != nil || !alive {
		t.Fatalf("workerProcessAlive(recorded) = %v, %v, want alive", alive, err)
	}
}

func (r *rig) seedElevatedInstall(id string, prepare func()) {
	r.t.Helper()
	dest := r.games + string(os.PathSeparator) + "Game"
	r.seedWith(prepare, Installation{
		ID: id, DownloadID: "d1", Name: "Game", Type: TypeExeInstaller, Status: StatusInstalling,
		Destination: dest, Engine: EngineInno, Silent: true, OwnedDestination: dest,
	})
}

// The worker died while the launcher was down and Windows gave its pid to an
// unrelated process. That process is not the worker: the record must end as
// interrupted at startup, and Dismiss must not be refused for ever.
func TestStartupTellsTheWorkerFromAStrangerWithItsPid(t *testing.T) {
	r := newRig(t)
	r.fastResumePolling()
	const id = "reused"
	stranger := os.Getpid()
	workerStarted := ownCreation(t) - int64(time.Minute)
	r.seedElevatedInstall(id, func() {
		writeRawWorkerState(t, workerStatePath(r.dir, id), stranger, workerStarted)
	})

	got := r.s.waitStatus(t, id, StatusInterrupted)
	if got.Error != errInterrupted.Error() {
		t.Fatalf("error = %q, want the interrupted text", got.Error)
	}
	if disk := r.diskItem(id); disk.Status != StatusInterrupted {
		t.Fatalf("installations.json holds %s, want interrupted", disk.Status)
	}
	if err := r.s.Dismiss(id); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	if _, ok := r.s.snapshot(id); ok {
		t.Fatal("the dismissed install is still listed")
	}
	if exists(workerStatePath(r.dir, id)) {
		t.Fatal("the worker state of a dead worker was kept after Dismiss")
	}
}

// The same pid with the start time the worker recorded is the worker itself:
// the install keeps waiting for it.
func TestStartupWaitsForTheWorkerWhoseStartTimeMatches(t *testing.T) {
	r := newRig(t)
	r.fastResumePolling()
	const id = "same"
	r.seedElevatedInstall(id, func() {
		writeRawWorkerState(t, workerStatePath(r.dir, id), os.Getpid(), ownCreation(t))
	})
	if got := r.get(id); got.Status != StatusInstalling {
		t.Fatalf("status after startup = %s, want the install to wait for its live worker", got.Status)
	}
	if err := r.s.Dismiss(id); err == nil {
		t.Fatal("Dismiss of an install whose worker runs succeeded")
	}
	if !exists(workerStatePath(r.dir, id)) {
		t.Fatal("the state file of a live worker is gone")
	}
}
