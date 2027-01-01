package relocate

import (
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestStartupNeverSurfacesAFailureFromTheNewSession(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for i := range 10 {
		s, err := NewServiceAt(t.TempDir(), nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
			t.Fatal(err)
		}
		job := Job{ID: "fresh", Scope: ScopeGame, Stage: StageFailed, Error: "rename failed"}
		if err := s.registerJob(job); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "startup recovery", func() bool { return !s.WorkRunning() })
		if err := s.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		if got := journalOf(t, s); len(got) != 1 || got[0].Error != job.Error {
			t.Fatalf("round %d: startup consumed a new failure: %+v", i, got)
		}
	}
}
