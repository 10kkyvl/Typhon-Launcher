package relocate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"typhon/internal/download"
	"typhon/internal/settings"
	"typhon/internal/uierr"
)

// A library move whose downloads or settings step fails after every folder
// moved ends failed at its repoint, with the step's code: it does not stay
// listed as a move that runs for the rest of the session, another library
// move can start, and the next start retries the step from the journal the
// failure wrote.
func TestLibraryMoveFailedAtDownloadsOrSettingsEndsFailedAtRepoint(t *testing.T) {
	for _, tc := range []struct {
		name     string
		item     string
		wantCode string
		// fail makes the step fail for the first move; heal lets the retry
		// of the step go through where it can.
		fail func(t *testing.T, set *settings.Service, root string) (dl *download.Manager, heal func())
		// recovered checks what the next start's retry of the step did.
		recovered func(t *testing.T, s *Service, set *settings.Service, root string)
	}{
		{
			name: "downloads", item: itemDownloads, wantCode: "download.unavailable",
			// A manager that has not started refuses Repoint, as it does
			// while it shuts down.
			fail: func(*testing.T, *settings.Service, string) (*download.Manager, func()) {
				return &download.Manager{}, func() {}
			},
			recovered: func(t *testing.T, s *Service, _ *settings.Service, _ string) {
				got := s.soleJob(t)
				// The manager's refusal is not the move's failure: the
				// retry spends no attempt.
				if got.Stage != StageFailed || got.FailedAt != StageRepoint || got.RecoveryAttempts != 0 {
					t.Fatalf("after the retry the job = %s/%q attempts %d, want failed at %s with no attempt spent", got.Stage, got.FailedAt, got.RecoveryAttempts, StageRepoint)
				}
			},
		},
		{
			name: "settings", item: itemSettings, wantCode: "settings.library_not_writable",
			fail: func(t *testing.T, set *settings.Service, root string) (*download.Manager, func()) {
				var refuse atomic.Bool
				refuse.Store(true)
				if err := set.AddApplier(func(_, next settings.Settings) error {
					if refuse.Load() && next.LibraryPath == root {
						return uierr.New("settings.library_not_writable", "refused by the test")
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				return nil, func() { refuse.Store(false) }
			},
			recovered: func(t *testing.T, s *Service, set *settings.Service, root string) {
				if got := set.GetSettings().LibraryPath; !samePathT(got, root) {
					t.Fatalf("libraryPath after the retry = %q, want %q", got, root)
				}
				if got := s.List(); len(got) != 0 {
					t.Fatalf("journal after the retry = %+v, want the move finished", got)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := newTestSettings(t)
			lib := newTestLibrary(t)
			parent := t.TempDir()
			root, err := set.ProposeLibraryPath(parent)
			if err != nil {
				t.Fatal(err)
			}
			dl, heal := tc.fail(t, set, root)
			s := newTestService(t, set, lib, dl, nil, nil)
			waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })

			job, err := s.MoveLibrary(parent)
			if err != nil {
				t.Fatalf("MoveLibrary: %v", err)
			}
			done := s.wait(job.ID)
			if done.Stage != StageFailed || done.FailedAt != StageRepoint || done.GameID != tc.item {
				t.Fatalf("library job = %s/%q at %s, want failed at %s on %s", done.Stage, done.FailedAt, done.GameID, StageRepoint, tc.item)
			}
			if !strings.Contains(done.Error, tc.wantCode) {
				t.Fatalf("library job error = %q, want the step's code %s", done.Error, tc.wantCode)
			}
			if s.WorkRunning() {
				t.Fatal("WorkRunning() = true after the library move failed")
			}
			if err := s.Cancel(job.ID); !errors.Is(err, ErrJobNotFound) {
				t.Fatalf("Cancel of the failed move = %v, want %v", err, ErrJobNotFound)
			}

			// The next start reads the journal this failure wrote.
			nextDir := t.TempDir()
			journal, err := s.st.loadJournal()
			if err != nil {
				t.Fatal(err)
			}
			if err := newStore(nextDir).saveJournal(journal); err != nil {
				t.Fatal(err)
			}
			heal()
			next, err := NewServiceAt(nextDir, set, lib, dl, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			next.recoverAll(t.Context())
			tc.recovered(t, next, set, root)

			again, err := s.MoveLibrary(t.TempDir())
			if err != nil {
				t.Fatalf("a library move after the failed one = %v, want it accepted", err)
			}
			s.wait(again.ID)
		})
	}
}

// A cancel or a shutdown that stops the downloads step is not a cancelled
// move: the games moved before it stay moved, so the job fails at its
// repoint for the next start to finish, as a cancelled one would be dropped.
func TestLibraryMoveStepStoppedByCancelFailsAtRepoint(t *testing.T) {
	job := Job{ID: "lib", Scope: ScopeLibrary, Stage: StageRepoint, GameID: itemDownloads, Source: "old", Target: "new", Queue: []string{itemScreenshots, itemSettings}}
	s := newRecoverTestService(t, job)

	if err := s.failRepoint(job.ID, fmt.Errorf("move downloads: %w", context.Canceled)); !errors.Is(err, context.Canceled) {
		t.Fatalf("failRepoint = %v, want the step's error back", err)
	}
	if got := s.soleJob(t); got.Stage != StageFailed || got.FailedAt != StageRepoint {
		t.Fatalf("job = %s/%q, want failed at %s", got.Stage, got.FailedAt, StageRepoint)
	}
}
