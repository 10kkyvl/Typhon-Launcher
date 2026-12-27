package account

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestPollLoopDoesNotStartWorkAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := PollLoop{Interval: time.Minute, NewTicker: PollTicker, Immediate: true}
	p.Run(ctx, func(context.Context) { t.Error("poll started with cancelled context") })
}

func TestPollTickerStaggersPeriodicRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, d := range []time.Duration{30 * time.Second, 5 * time.Minute} {
			start := time.Now()
			ticks, stop := PollTicker(d)
			tick := <-ticks
			stop()
			if gap := tick.Sub(start); gap <= d || gap > d+min(d/10, 5*time.Second) {
				t.Fatalf("periodic delay for %s = %s, want bounded positive jitter", d, gap)
			}
		}
	})
}

func TestPollBackoffCapsFallbackAndResetsAfterRecovery(t *testing.T) {
	var b PollBackoff
	now := time.Now()
	if !b.Ready(now) {
		t.Fatal("first request held")
	}
	failure := fmt.Errorf("wrapped: %w", &StatusError{Status: http.StatusServiceUnavailable})
	for _, delay := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute} {
		b.Record(now, 30*time.Second, failure)
		now = now.Add(delay)
		if b.Ready(now.Add(-time.Nanosecond)) || !b.Ready(now) {
			t.Fatalf("wrong deadline after %s", delay)
		}
	}
	for _, recovered := range []error{nil, context.Canceled, &StatusError{Status: http.StatusUnauthorized}, &StatusError{Status: http.StatusNotFound}} {
		b.Record(now, 30*time.Second, recovered)
		if !b.Ready(now) {
			t.Fatal("ordinary response held")
		}
		b.Record(now, 30*time.Second, failure)
		if !b.Ready(now.Add(time.Minute)) {
			t.Fatalf("no reset after %v", recovered)
		}
	}
}

func TestPollBackoffHonorsLongerServerDeadlineOnce(t *testing.T) {
	var b PollBackoff
	now := time.Now()
	b.Record(now, time.Minute, &StatusError{Status: http.StatusTooManyRequests, RetryAfter: time.Hour})
	if b.Ready(now.Add(time.Hour - time.Nanosecond)) {
		t.Fatal("server deadline ignored")
	}
	now = now.Add(time.Hour)
	b.Record(now, time.Minute, &StatusError{Status: http.StatusTooManyRequests})
	if !b.Ready(now.Add(4 * time.Minute)) {
		t.Fatal("server deadline reused for next response")
	}
}

func TestPollLoopCoalescesWakeupsAndStopsBeforeQueuedWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		kick := make(chan struct{}, 1)
		p := PollLoop{Interval: time.Minute, Kick: kick}
		calls := 0
		go p.Run(ctx, func(context.Context) {
			calls++
			if calls == 1 {
				for range 20 {
					WakePoll(kick)
				}
				return
			}
			WakePoll(kick)
			cancel()
		})
		synctest.Wait()
		if calls != 0 {
			t.Fatalf("unexpected startup poll: %d", calls)
		}
		WakePoll(kick)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("got %d polls, want one wakeup plus one queued", calls)
		}
	})
}

func TestPollLoopWaitsOncePerBurstAndRechecksTheGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		kick := make(chan struct{}, 1)
		ticks := make(chan time.Time, 1)
		calls := make(chan struct{}, 10)
		earliest := time.Now().Add(5 * time.Second)
		p := PollLoop{
			Interval: time.Minute, Kick: kick, KickDelay: 3 * time.Second,
			GapLeft:   func() time.Duration { return time.Until(earliest) },
			NewTicker: func(time.Duration) (<-chan time.Time, func()) { return ticks, func() {} },
		}
		go p.Run(ctx, func(context.Context) { calls <- struct{}{} })
		WakePoll(kick)
		<-time.After(2 * time.Second)
		WakePoll(kick)
		<-time.After(2 * time.Second)
		synctest.Wait()
		if len(calls) != 0 {
			t.Fatalf("early poll during the minimum gap: %d", len(calls))
		}
		ticks <- time.Now()
		synctest.Wait()
		if len(calls) != 1 {
			t.Fatalf("periodic work blocked by a kick: %d", len(calls))
		}
		<-time.After(time.Second)
		synctest.Wait()
		if len(calls) != 2 {
			t.Fatalf("polls at the deadline = %d, want 2", len(calls))
		}
		WakePoll(kick)
		<-time.After(2 * time.Second)
		WakePoll(kick)
		<-time.After(time.Second)
		synctest.Wait()
		if len(calls) != 3 {
			t.Fatalf("next burst extended the waiting period: %d", len(calls))
		}
	})
}
