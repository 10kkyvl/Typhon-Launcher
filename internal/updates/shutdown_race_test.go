package updates

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// gate holds the first call through it once armed, until the test lets it go.
type gate struct {
	mu      sync.Mutex
	armed   bool
	entered chan struct{}
	release chan struct{}
}

func newGate() *gate {
	return &gate{entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gate) arm() {
	g.mu.Lock()
	g.armed = true
	g.mu.Unlock()
}

func (g *gate) pass() {
	g.mu.Lock()
	armed := g.armed
	g.armed = false
	g.mu.Unlock()
	if armed {
		close(g.entered)
		<-g.release
	}
}

// gatedLibrary stops a job's start at one of the two library calls around
// the job slot: the "is the game running" check before it, the folder hold
// after it.
type gatedLibrary struct {
	*fakeLibrary
	running *gate
	hold    *gate
}

func (l *gatedLibrary) GetRunningGames() []string {
	l.running.pass()
	return l.fakeLibrary.GetRunningGames()
}

func (l *gatedLibrary) BeginUpdate(id string) (func(), error) {
	l.hold.pass()
	return l.fakeLibrary.BeginUpdate(id)
}

type shutdownResult struct {
	err   error
	busy  bool
	holds int
}

// shutdownAsync runs ServiceShutdown and reads, the moment it returns,
// whether a job of the service is still registered or holds the folder.
func shutdownAsync(h *harness) <-chan shutdownResult {
	done := make(chan shutdownResult, 1)
	go func() {
		err := h.service.ServiceShutdown()
		done <- shutdownResult{err: err, busy: h.service.Busy("local-1"), holds: h.library.holdsLeft()}
	}()
	return done
}

func shutdownReturns(t *testing.T, h *harness) {
	t.Helper()
	select {
	case res := <-shutdownAsync(h):
		if res.err != nil {
			t.Fatalf("ServiceShutdown: %v", res.err)
		}
		if res.busy || res.holds != 0 {
			t.Fatalf("at ServiceShutdown's return: busy %v, %d folder holds", res.busy, res.holds)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ServiceShutdown waits for a job whose start was refused")
	}
}

// A start refused by its plan after it claimed the job slot leaves nothing
// for ServiceShutdown to wait for.
func TestStalePlanRefusalLeavesNothingForShutdown(t *testing.T) {
	for name, start := range map[string]func(*Service) error{
		"update":   func(s *Service) error { return s.StartUpdate("local-1") },
		"prefetch": func(s *Service) error { return s.PrefetchUpdate("local-1") },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.plan(t)
			h.service.mustMutate(t, "local-1", func(u *Update) {
				stale := *u.Plan
				stale.TargetReleaseID = "other-release"
				u.Plan = &stale
			})
			if err := start(h.service); !errors.Is(err, errNoTarget) {
				t.Fatalf("%s on a stale plan = %v, want updates.no_target", name, err)
			}
			shutdownReturns(t, h)
		})
	}
}

// A job start that races ServiceShutdown is either refused or waited for:
// once ServiceShutdown has returned nothing of the service runs. Each outcome
// is forced. "waited for": the start has claimed its job slot and stands at
// the folder hold when the shutdown begins, so the shutdown must not return
// before that job has ended. "refused": the start stands before the slot
// when the shutdown runs to its end, so the slot must refuse it.
func TestJobStartRacingShutdownIsRefusedOrWaitedFor(t *testing.T) {
	starts := []struct {
		name  string
		setup func(t *testing.T, h *harness)
		start func(h *harness) error
	}{
		{"update", func(t *testing.T, h *harness) { h.plan(t) }, func(h *harness) error { return h.service.StartUpdate("local-1") }},
		{"repair", func(t *testing.T, h *harness) {
			h.withTorrent(damagedTorrentReport())
			if err := h.service.VerifyGame("local-1"); err != nil {
				t.Fatal(err)
			}
			h.awaitJob(t, "local-1")
		}, func(h *harness) error { return h.service.RepairGame("local-1") }},
	}
	for _, tc := range starts {
		t.Run(tc.name+"/refused after its slot", func(t *testing.T) {
			h := newHarness(t)
			tc.setup(t, h)
			h.library.moving = map[string]bool{"local-1": true}
			if err := tc.start(h); !errors.Is(err, errBusy) {
				t.Fatalf("%s of a game being moved = %v, want updates.busy", tc.name, err)
			}
			shutdownReturns(t, h)
		})

		t.Run(tc.name+"/waited for", func(t *testing.T) {
			h := newHarness(t)
			lib := &gatedLibrary{fakeLibrary: h.library, running: newGate(), hold: newGate()}
			h.service.library = lib
			tc.setup(t, h)
			lib.hold.arm()

			startDone := make(chan error, 1)
			go func() { startDone <- tc.start(h) }()
			select {
			case <-lib.hold.entered:
			case <-time.After(5 * time.Second):
				t.Fatalf("%s did not reach the folder hold", tc.name)
			}

			shutdown := shutdownAsync(h)
			select {
			case res := <-shutdown:
				close(lib.hold.release)
				<-startDone
				t.Fatalf("ServiceShutdown returned (err %v, busy %v) while the %s it had to wait for was still starting", res.err, res.busy, tc.name)
			case <-time.After(300 * time.Millisecond):
			}
			close(lib.hold.release)

			var res shutdownResult
			select {
			case res = <-shutdown:
			case <-time.After(10 * time.Second):
				t.Fatalf("ServiceShutdown did not return after the %s ended", tc.name)
			}
			if err := <-startDone; err != nil {
				t.Fatalf("%s that claimed its slot before the shutdown = %v, want it accepted and waited for", tc.name, err)
			}
			if res.err != nil {
				t.Fatalf("ServiceShutdown: %v", res.err)
			}
			if res.busy || res.holds != 0 {
				t.Fatalf("at ServiceShutdown's return: busy %v, %d folder holds; want the %s ended", res.busy, res.holds, tc.name)
			}
		})

		t.Run(tc.name+"/refused", func(t *testing.T) {
			h := newHarness(t)
			lib := &gatedLibrary{fakeLibrary: h.library, running: newGate(), hold: newGate()}
			h.service.library = lib
			tc.setup(t, h)
			lib.running.arm()

			startDone := make(chan error, 1)
			go func() { startDone <- tc.start(h) }()
			select {
			case <-lib.running.entered:
			case <-time.After(5 * time.Second):
				t.Fatalf("%s did not reach its running check", tc.name)
			}

			var res shutdownResult
			select {
			case res = <-shutdownAsync(h):
			case <-time.After(10 * time.Second):
				close(lib.running.release)
				t.Fatalf("ServiceShutdown waited for a %s that had not claimed its slot", tc.name)
			}
			close(lib.running.release)
			err := <-startDone

			if res.err != nil {
				t.Fatalf("ServiceShutdown: %v", res.err)
			}
			if !errors.Is(err, errBusy) {
				t.Fatalf("%s after ServiceShutdown = %v, want updates.busy", tc.name, err)
			}
			if h.service.Busy("local-1") || h.library.holdsLeft() != 0 || len(h.downloads.requests) != 0 {
				t.Fatalf("refused %s left: busy %v, %d holds, downloads %+v", tc.name, h.service.Busy("local-1"), h.library.holdsLeft(), h.downloads.requests)
			}
		})
	}
}
