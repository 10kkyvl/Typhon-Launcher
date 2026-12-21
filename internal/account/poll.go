package account

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"time"
)

// PollLoop serializes periodic API work with coalesced wakeups. The caller
// retains ownership of its service context and shutdown wait group.
type PollLoop struct {
	Interval  time.Duration
	NewTicker func(time.Duration) (<-chan time.Time, func())
	Kick      <-chan struct{}
	Immediate bool
	// A burst of kicks waits once from its first signal. A recent manual
	// sync can extend the wait without delaying ordinary periodic work.
	KickDelay time.Duration
	GapLeft   func() time.Duration
}

// Spread background traffic without increasing the requested frequency.
// Pick once per loop. User actions and the initial poll are never jittered.
func PollTicker(interval time.Duration) (<-chan time.Time, func()) {
	spread := min(interval/10, 5*time.Second, time.Duration(math.MaxInt64)-interval)
	if spread > 0 {
		offset, err := rand.Int(rand.Reader, big.NewInt(int64(spread)))
		if err != nil {
			slog.Debug("poll without jitter", "error", err)
		} else {
			interval += 1 + time.Duration(offset.Int64())
		}
	}
	ticker := time.NewTicker(interval)
	return ticker.C, ticker.Stop
}

// WakePoll keeps at most one wakeup pending while the request runs.
func WakePoll(kick chan<- struct{}) {
	select {
	case kick <- struct{}{}:
	default:
	}
}

func (p PollLoop) Run(ctx context.Context, poll func(context.Context)) {
	if ctx.Err() != nil {
		return
	}
	ticker := p.NewTicker
	if ticker == nil {
		ticker = PollTicker
	}
	ticks, stop := ticker(p.Interval)
	defer stop()
	if p.Immediate {
		poll(ctx)
	}
	var timer *time.Timer
	var waiting <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		case <-p.Kick:
			if waiting != nil {
				continue
			}
			if p.KickDelay > 0 {
				if timer == nil {
					timer = time.NewTimer(p.KickDelay)
				} else {
					timer.Reset(p.KickDelay)
				}
				waiting = timer.C
				continue
			}
		case <-waiting:
			if p.GapLeft != nil {
				if left := p.GapLeft(); left > 0 {
					timer.Reset(left)
					continue
				}
			}
			waiting = nil
		}
		if ctx.Err() != nil {
			return
		}
		poll(ctx)
	}
}

// PollBackoff belongs to one serial poll loop. A wakeup can change the
// pending state, but cannot bypass an outstanding server deadline.
type PollBackoff struct {
	until time.Time
	delay time.Duration
}

func (b *PollBackoff) Ready(now time.Time) bool { return !now.Before(b.until) }

func (b *PollBackoff) Record(now time.Time, interval time.Duration, err error) {
	reply, ok := errors.AsType[*StatusError](err)
	if !ok || (reply.Status != http.StatusTooManyRequests && (reply.Status < 500 || reply.Status >= 600)) {
		*b = PollBackoff{}
		return
	}
	// Back off by full periods, capped at ten minutes. A longer explicit
	// Retry-After is honored without inflating the next fallback delay.
	const limit = 10 * time.Minute
	b.delay = 2 * min(max(interval, b.delay), limit/2)
	b.until = now.Add(max(b.delay, reply.RetryAfter))
}
