package account

import (
	"context"
	"time"
)

// PollLoop serializes periodic API work with coalesced wakeups. The caller
// retains ownership of its service context and shutdown wait group.
type PollLoop struct {
	Interval  time.Duration
	NewTicker func(time.Duration) (<-chan time.Time, func())
	Kick      <-chan struct{}
	Immediate bool
}

func PollTicker(interval time.Duration) (<-chan time.Time, func()) {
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
	ticks, stop := p.NewTicker(p.Interval)
	defer stop()
	if p.Immediate {
		poll(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		case <-p.Kick:
		}
		poll(ctx)
	}
}
