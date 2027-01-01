package updates

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"typhon/internal/download"
	"typhon/internal/settings"
)

type stepClock struct {
	mu    sync.Mutex
	at    time.Time
	ticks chan time.Time
}

func newStepClock() *stepClock {
	return &stepClock{at: time.Unix(1000, 0), ticks: make(chan time.Time)}
}

func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

func (c *stepClock) poll() (<-chan time.Time, func()) {
	return c.ticks, func() {}
}

func (c *stepClock) install(svc *Service) {
	svc.now = c.now
	svc.poll = c.poll
}

func TestWaitDownloadStallTimeoutFiresWhenProgressFreezes(t *testing.T) {
	previousStall := updateStallTimeout
	updateStallTimeout = 30 * time.Second
	t.Cleanup(func() { updateStallTimeout = previousStall })

	downloads := newFakeDownloads()
	downloads.tasks["d1"] = &download.Download{ID: "d1", Status: download.StatusDownloading, Downloaded: 100}

	svc, err := newServiceAt(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.downloads = downloads
	svc.updates["g1"] = &Update{GameID: "g1"}
	clock := newStepClock()
	clock.install(svc)

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			clock.advance(10 * time.Second)
			select {
			case clock.ticks <- clock.now():
			case <-done:
				return
			}
		}
	}()

	err = svc.waitDownload(context.Background(), "g1", "d1")
	if !errors.Is(err, errDownloadStalled) {
		t.Fatalf("err = %v, want errDownloadStalled", err)
	}
}

func TestWaitDownloadStallTimeoutResetsOnProgress(t *testing.T) {
	previousStall := updateStallTimeout
	updateStallTimeout = 40 * time.Second
	t.Cleanup(func() { updateStallTimeout = previousStall })

	downloads := newFakeDownloads()
	downloads.tasks["d1"] = &download.Download{ID: "d1", Status: download.StatusDownloading, Downloaded: 100}

	svc, err := newServiceAt(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.downloads = downloads
	svc.updates["g1"] = &Update{GameID: "g1"}
	clock := newStepClock()
	clock.install(svc)

	done := make(chan struct{})
	defer close(done)
	go func() {
		downloaded := int64(100)
		clock.ticks <- clock.now()
		for step := 1; step <= 4; step++ {
			downloaded += 50
			downloads.mu.Lock()
			downloads.tasks["d1"].Downloaded = downloaded
			if step == 4 {
				downloads.tasks["d1"].Status = download.StatusCompleted
			}
			downloads.mu.Unlock()
			clock.advance(30 * time.Second)
			select {
			case clock.ticks <- clock.now():
			case <-done:
				return
			}
		}
	}()

	if err := svc.waitDownload(context.Background(), "g1", "d1"); err != nil {
		t.Fatalf("waitDownload: %v, want nil: progress should keep resetting the stall clock", err)
	}
}

func TestWaitDownloadFailsWithoutStallingOnDownloadsError(t *testing.T) {
	previousPoll := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = previousPoll })

	downloads := newFakeDownloads()
	svc, err := newServiceAt(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.downloads = downloads
	svc.updates["g1"] = &Update{GameID: "g1"}

	if err := svc.waitDownload(context.Background(), "g1", "missing"); !errors.Is(err, errDownloadFailed) {
		t.Fatalf("err = %v, want errDownloadFailed", err)
	}
}

// Poll once while active, twice while held, once on resuming at the
// same byte count, then report the completed task.
type interruptedDownloads struct {
	*fakeDownloads
	clock          *stepClock
	step           int
	status         download.Status
	throttle       download.PlayThrottleState
	ignoreSchedule bool
}

func (d *interruptedDownloads) Get(id string) (download.Download, error) {
	task, err := d.fakeDownloads.Get(id)
	if err != nil {
		return task, err
	}
	d.step++
	if d.step == 3 {
		d.clock.advance(updateStallTimeout + time.Second)
	}
	if d.step < 5 {
		task.Progress, task.Downloaded = 0.5, 100
		task.IgnoreSchedule = d.ignoreSchedule
		task.Status = download.StatusDownloading
		if d.step == 2 || d.step == 3 {
			task.Status = d.status
		}
	}
	return task, nil
}

func (d *interruptedDownloads) PlayThrottle() download.PlayThrottleState {
	if d.step == 2 || d.step == 3 {
		return d.throttle
	}
	return download.PlayThrottleState{}
}

func TestPrefetchStallClockCountsOnlyActiveDownloads(t *testing.T) {
	scheduled := download.PlayThrottleState{Active: true, Schedule: &download.ScheduleState{Blocked: true}}
	for _, tc := range []struct {
		name              string
		status            download.Status
		throttle          download.PlayThrottleState
		override, stalled bool
	}{
		{"manual pause", download.StatusPaused, download.PlayThrottleState{}, false, false},
		{"queued again", download.StatusQueued, download.PlayThrottleState{}, false, false},
		{"playing", download.StatusDownloading, download.PlayThrottleState{Active: true, Mode: settings.PlayDownloadPause}, false, false},
		{"outside schedule", download.StatusDownloading, scheduled, false, false},
		{"download now", download.StatusDownloading, scheduled, true, true},
		{"speed limit", download.StatusDownloading, download.PlayThrottleState{Active: true, Mode: settings.PlayDownloadLimit}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.plan(t)
			clock := newStepClock()
			close(clock.ticks)
			clock.install(h.service)
			h.service.downloads = &interruptedDownloads{
				fakeDownloads: h.downloads, clock: clock, status: tc.status,
				throttle: tc.throttle, ignoreSchedule: tc.override,
			}
			if err := h.service.PrefetchUpdate("local-1"); err != nil {
				t.Fatal(err)
			}
			h.awaitJob(t, "local-1")
			u, err := h.service.GetUpdate("local-1")
			if err != nil {
				t.Fatal(err)
			}
			if tc.stalled {
				if u.State != StateAvailable || u.Error != errDownloadStalled.Error() {
					t.Fatalf("expected a stalled transfer, got %s %q", u.State, u.Error)
				}
			} else if u.State != StateReady || u.Error != "" || u.Progress != 1 {
				t.Fatalf("expected ready after resuming, got %s %q", u.State, u.Error)
			}
		})
	}
}
