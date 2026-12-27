package torrent

import (
	"testing"
	"testing/synctest"
	"time"
)

// The webseed timer's function reads Client.webseedRequestTimer. Nothing ordered that read after
// the assignment in init for a client left alone until the timer's first run, and the race
// detector said so in any test that kept such a client for five seconds.
func TestWebseedTimerFieldIsSetBeforeItsFunctionRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := TestingConfig(t)
		cfg.DisableTCP = true
		cfg.DisableUTP = true
		cl, err := NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(webseedRequestUpdateTimerInterval + time.Second)
		synctest.Wait()
		if errs := cl.Close(); len(errs) != 0 {
			t.Fatal(errs)
		}
	})
}

// An immediate timer can start before the scheduling goroutine releases
// the client lock. Its reason must stay owned by that lock throughout.
func TestWebseedTimerKeepsTheScheduledReasonUnderLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := TestingConfig(t)
		cfg.DisableTCP = true
		cfg.DisableUTP = true
		cl, err := NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		cl.lock()
		cl.scheduleImmediateWebseedRequestUpdate("peer added")
		reason := cl.webseedUpdateReason
		cl.unlock()
		if reason != "peer added" {
			t.Fatalf("scheduled reason = %q", reason)
		}
		synctest.Wait()
		cl.lock()
		reason = cl.webseedUpdateReason
		cl.unlock()
		if reason != "" {
			t.Fatalf("timer left the reason %q pending", reason)
		}
		if errs := cl.Close(); len(errs) != 0 {
			t.Fatal(errs)
		}
	})
}
