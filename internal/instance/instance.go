package instance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Wails v3 beta.17 owns this protocol and exposes no way to run its single
// instance check before application.New, which is built after every service.
// A second launch would open the state files first, so the hand-off is
// repeated here byte for byte; the names and the id live in one place and
// TestProtocolMatchesWails fails when a Wails update changes them.
const (
	namePrefix   = "wails-app-"
	mutexSuffix  = "-sim"
	classSuffix  = "-sic"
	windowSuffix = "-siw"
	copyDataID   = 1542

	earlyPrefix = "typhon-"
	earlySuffix = "-early"
	// The Wails receiver writes into a one-slot channel that nothing drains until
	// its main loop runs, so a burst of launches deadlocks the first instance's
	// main thread; the first instance listens on a window of its own instead.
	handoffSuffix = "-handoff"

	deadline  = 30 * time.Second
	pollEvery = 50 * time.Millisecond
	sendBlock = 5 * time.Second
)

var (
	ErrAlreadyListening = errors.New("this process already listens for second launches")
	ErrNoID             = errors.New("single instance id is empty")
	ErrNotTaken         = errors.New("the running instance did not take the launch in time")
	ErrSendTimeout      = errors.New("the running instance did not process the message in time")
	// ErrQuitting is the answer of a running instance that has begun quitting:
	// it did not take the launch.
	ErrQuitting = errors.New("the running instance is quitting")
	// ErrQuitTimeout means a running instance answered that it was quitting
	// and had not exited when the wait ran out.
	ErrQuitTimeout = errors.New("the quitting instance did not exit in time")
)

// Handover is how a launch met the single instance.
type Handover struct {
	// Delivered means the running instance took the launch: this process ends.
	Delivered bool
	// Waited is how long the launch waited for an instance that refused it
	// because it was quitting; zero when none did.
	Waited time.Duration
}

type message struct {
	Args       []string `json:"args"`
	WorkingDir string   `json:"workingDir"`
}

type api interface {
	// Claim reports whether this process created the named mutex first and, if so,
	// keeps it until the process exits.
	Claim(name string) (bool, error)
	MutexExists(name string) (bool, error)
	FindWindow(class, title string) (uintptr, error)
	Send(window uintptr, dataID uintptr, payload string) error
}

type Listener interface {
	Close() error
}

type dispatcher struct {
	mu       sync.Mutex
	refusing bool
	queue    [][]string
	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	sink     func(args []string)
}

func newDispatcher(sink func(args []string)) *dispatcher {
	d := &dispatcher{wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), sink: sink}
	go d.run()
	return d
}

func (d *dispatcher) push(args []string) {
	d.mu.Lock()
	d.queue = append(d.queue, args)
	d.mu.Unlock()
	d.signal()
}

func (d *dispatcher) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// offer queues args unless the process has begun quitting. The check and the
// queueing share one hold of mu with refuse, so a launch is either queued
// before the mark or refused after it.
func (d *dispatcher) offer(args []string) bool {
	d.mu.Lock()
	if d.refusing {
		d.mu.Unlock()
		return false
	}
	d.queue = append(d.queue, args)
	d.mu.Unlock()
	d.signal()
	return true
}

func (d *dispatcher) refuse() {
	d.mu.Lock()
	d.refusing = true
	d.mu.Unlock()
}

func (d *dispatcher) run() {
	defer close(d.done)
	for {
		d.drain()
		select {
		case <-d.wake:
		case <-d.stop:
			d.drain()
			return
		}
	}
}

func (d *dispatcher) drain() {
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.mu.Unlock()
			return
		}
		args := d.queue[0]
		d.queue = d.queue[1:]
		d.mu.Unlock()
		d.sink(args)
	}
}

func (d *dispatcher) close() {
	close(d.stop)
	<-d.done
}

type waiter func(ctx context.Context, d time.Duration) error

func Forward(ctx context.Context, id string, args []string, workDir string) (Handover, error) {
	system := systemAPI()
	if system == nil {
		return Handover{}, nil
	}
	return forward(ctx, system, sleep, id, args, workDir)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// The Wails mutex appears only in application.New, after recovery and every
// service, so the first instance claims its own earlier one: whoever creates it
// first is the first instance, everyone else waits for its window.
func forward(ctx context.Context, sys api, wait waiter, id string, args []string, workDir string) (Handover, error) {
	if id == "" {
		return Handover{}, ErrNoID
	}
	prefix := namePrefix + id
	class, title := earlyPrefix+id+handoffSuffix, earlyPrefix+id+handoffSuffix
	first, err := sys.Claim(earlyPrefix + id + earlySuffix)
	if err != nil {
		return Handover{}, fmt.Errorf("claim the first instance: %w", err)
	}
	if first {
		// A launcher from before this hand-off existed holds only the Wails mutex.
		running, err := sys.MutexExists(prefix + mutexSuffix)
		if err != nil {
			return Handover{}, fmt.Errorf("check for a running instance: %w", err)
		}
		if !running {
			return Handover{}, nil
		}
		class, title = prefix+classSuffix, prefix+windowSuffix
	}
	payload, err := json.Marshal(message{Args: args, WorkingDir: workDir})
	if err != nil {
		return Handover{}, fmt.Errorf("encode launch data: %w", err)
	}
	// refused is the window of a launcher that answered it was quitting. From
	// then on the launch waits for that process to end and is never sent to it
	// again: whoever claims the early mutex after it is the next first instance,
	// this launch or another one waiting beside it.
	var refused uintptr
	var waited time.Duration
	result := func(delivered bool) Handover {
		if refused == 0 {
			return Handover{Delivered: delivered}
		}
		return Handover{Delivered: delivered, Waited: waited}
	}
	for waited < deadline {
		if refused != 0 {
			// The system releases the mutex when the process holding it ends,
			// however it ends, so a successful claim means that process is gone.
			gone, err := sys.Claim(earlyPrefix + id + earlySuffix)
			if err != nil {
				return result(false), fmt.Errorf("claim the first instance after it quit: %w", err)
			}
			if gone {
				return result(false), nil
			}
		}
		window, err := sys.FindWindow(class, title)
		if err != nil {
			return result(false), fmt.Errorf("find the running instance window: %w", err)
		}
		if window != 0 && window != refused {
			err := sys.Send(window, copyDataID, string(payload))
			switch {
			case err == nil:
				return result(true), nil
			case errors.Is(err, ErrQuitting):
				refused = window
			case errors.Is(err, ErrSendTimeout):
				// Windows drops a message the target has not picked up, and the main
				// thread of the first instance pumps nothing until its services have
				// started, so a timeout means "not delivered" and is safe to repeat.
				waited += sendBlock
				continue
			default:
				return result(false), fmt.Errorf("send launch data to the running instance: %w", err)
			}
		}
		if err := wait(ctx, pollEvery); err != nil {
			return result(false), fmt.Errorf("wait for the running instance window: %w", err)
		}
		waited += pollEvery
	}
	if refused != 0 {
		return result(false), fmt.Errorf("%w: waited %s", ErrQuitTimeout, waited)
	}
	return Handover{}, ErrNotTaken
}
