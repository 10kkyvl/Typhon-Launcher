package relocate

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A library move that starts while the service shuts down is either refused
// or waited for: once ServiceShutdown has returned no move of it runs, and
// none is left at an active stage in the journal. The start and the shutdown
// race for real, so the test repeats them; run it under -race.
func TestMoveStartRacingShutdownIsRefusedOrWaitedFor(t *testing.T) {
	const rounds = 200
	accepted := 0
	for i := range rounds {
		set := newTestSettings(t)
		lib := newTestLibrary(t)
		s, err := NewServiceAt(t.TempDir(), set, lib, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })
		parent := filepath.Join(t.TempDir(), "next")

		start := make(chan struct{})
		var wg sync.WaitGroup
		var moveErr, shutErr error
		var atReturn []Job
		var runningAtReturn bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, moveErr = s.MoveLibrary(parent)
		}()
		go func() {
			defer wg.Done()
			<-start
			shutErr = s.ServiceShutdown()
			runningAtReturn = s.WorkRunning()
			atReturn = s.List()
		}()
		close(start)
		wg.Wait()

		if moveErr == nil {
			accepted++
		}
		if shutErr != nil {
			t.Fatalf("round %d: ServiceShutdown: %v", i, shutErr)
		}
		if runningAtReturn {
			t.Fatalf("round %d: a move ran after ServiceShutdown returned", i)
		}
		for _, j := range atReturn {
			if !terminal(j.Stage) {
				t.Fatalf("round %d: move %s at %s after ServiceShutdown returned (start err %v)", i, j.ID, j.Stage, moveErr)
			}
		}
	}
	t.Logf("%d of %d starts accepted, the rest refused", accepted, rounds)
}
