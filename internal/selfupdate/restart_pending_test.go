package selfupdate

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestRestartPendingAfterAnUpdateOfThisRun(t *testing.T) {
	restartBudget(t, time.Hour, time.Hour)
	captureWorkerStarts(t)
	s := readyService(t)
	if s.RestartPending() {
		t.Fatal("RestartPending before any update was asked")
	}
	if err := s.ApplyUpdate("en"); err != nil {
		t.Fatalf("ApplyUpdate() error = %v", err)
	}
	if !s.RestartPending() {
		t.Fatal("RestartPending = false after ApplyUpdate handed the launcher to its worker")
	}
}

func TestRestartPendingAfterARollbackOfThisRun(t *testing.T) {
	restartBudget(t, time.Hour, time.Hour)
	f := newRollbackFixture(t)
	s := rollbackService(t, f, "1.3.0")
	captureWorkerStarts(t)
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown: %v", err)
		}
	})
	if err := s.ApplyRollback("en"); err != nil {
		t.Fatalf("ApplyRollback() error = %v", err)
	}
	if !s.RestartPending() {
		t.Fatal("RestartPending = false after ApplyRollback handed the launcher to its worker")
	}
}

// The worker's spec outlives a worker that never started; a later quit the
// player asks for must not count as a restart because of it.
func TestRestartPendingIgnoresASpecAFailedStartLeft(t *testing.T) {
	restartBudget(t, time.Hour, time.Hour)
	s := readyService(t)
	restore := startWorker
	startWorker = func(string, string) error { return errors.New("spawn refused") }
	t.Cleanup(func() { startWorker = restore })

	if err := s.ApplyUpdate("en"); err == nil {
		t.Fatal("ApplyUpdate() succeeded with a worker that could not start")
	}
	spec, err := SpecPath(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(spec); err != nil {
		t.Fatalf("the failed start left no spec to ignore: %v", err)
	}
	if s.RestartPending() {
		t.Fatal("RestartPending = true for a spec left on disk with no worker running")
	}
}
