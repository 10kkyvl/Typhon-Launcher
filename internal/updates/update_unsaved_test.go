package updates

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestUnwritableUpdateStateRefusesJobBeforeSideEffects(t *testing.T) {
	for name, start := range map[string]func(*Service, string) error{
		"plan":     (*Service).PreparePlan,
		"prefetch": (*Service).PrefetchUpdate,
		"update":   (*Service).StartUpdate,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.plan(t)
			f := &persistFixture{svc: h.service}
			f.refuseWrites(t, "updates.json")
			rec := &usageRecorder{}
			h.service.SetUsageRecorder(rec.record)
			err := start(h.service, "local-1")
			h.service.wg.Wait()
			if err == nil || firstCode(err.Error()) != "updates.state_unsaved" {
				t.Errorf("start error = %v, want a state save failure", err)
			}
			if h.service.Busy("local-1") || len(h.downloads.requests) != 0 || len(h.service.GetHistory("")) != 0 || len(rec.snapshot()) != 0 {
				t.Error("a refused job left work, history or usage behind")
			}
			f.allowWrites(t, "updates.json")
			if err := start(h.service, "local-1"); err != nil {
				t.Fatalf("retry after restoring writes: %v", err)
			}
			h.awaitJob(t, "local-1")
		})
	}
}

func TestUnsavedUpdateEndDoesNotPublishStaleProgress(t *testing.T) {
	for _, outcome := range []string{"applied", "cancelled", "failed"} {
		t.Run(outcome, func(t *testing.T) {
			h := newHarness(t)
			plan := h.plan(t)
			s := h.service
			f := &persistFixture{svc: s}
			s.mu.Lock()
			u := s.updates[plan.GameID]
			u.State, u.Step, u.Progress = StateUpdating, StepDownload, 0.4
			s.mu.Unlock()
			f.refuseWrites(t, "updates.json")
			a := updateAttempt{entry: UpdateHistory{ID: "attempt", GameID: plan.GameID, StartedAt: time.Now(), ToVersion: plan.TargetVersion}}
			previous := emit
			defer func() { emit = previous }()
			var shown Update
			emit = func(name string, data any) {
				switch name {
				case EventUpdated:
					var ok bool
					if shown, ok = data.(Update); !ok {
						t.Errorf("update payload has type %T", data)
					}
				case EventCompleted:
					t.Error("sent a success with an unsaved status")
				}
			}
			switch outcome {
			case "applied":
				s.finishUpdateOK(a)
			case "cancelled":
				s.finishUpdateCancelled(a, false, context.Canceled, context.Canceled)
			case "failed":
				s.finishUpdateFailed(a, false, errUpdateFailed)
			}
			s.wg.Wait()
			got, err := s.GetUpdate(plan.GameID)
			if err != nil || got.State == StateUpdating || got.Step != "" || got.Progress != 0 || got.Planning {
				t.Fatalf("job still looks active: %+v, %v", got, err)
			}
			if !strings.Contains(got.Error, "typhon:updates.state_unsaved:") || !f.degraded() || shown != got {
				t.Errorf("missing failure or stale event: %+v versus %+v", shown, got)
			}
			if outcome == "applied" && got.Plan != nil {
				t.Fatal("offered an already applied plan")
			}
			if outcome == "failed" && firstCode(got.Error) != "updates.update_failed" {
				t.Errorf("lost the update failure: %q", got.Error)
			}
		})
	}
}

func TestWriteFailureAfterJobStartReleasesPlanOrPrefetch(t *testing.T) {
	for name, start := range map[string]func(*Service, string) error{
		"plan":     (*Service).PreparePlan,
		"prefetch": (*Service).PrefetchUpdate,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			s := h.service
			plan := h.plan(t)
			if name == "plan" {
				s.mustMutate(t, plan.GameID, func(u *Update) { u.Plan = nil })
			}
			f := &persistFixture{svc: s}
			previous := emit
			defer func() { s.wg.Wait(); emit = previous }()
			// The start event is synchronous, before the job goroutine.
			armed := true
			emit = func(event string, data any) {
				if event == EventUpdated && armed {
					armed = false
					f.refuseWrites(t, "updates.json")
				}
			}
			if err := start(s, plan.GameID); err != nil {
				t.Fatal(err)
			}
			s.wg.Wait()
			got, err := s.GetUpdate(plan.GameID)
			if err != nil || got.Step != "" || got.Planning || got.State != StateAvailable || got.Progress != 0 || s.Busy(plan.GameID) {
				t.Fatalf("stuck after failure: %+v, %v", got, err)
			}
			if !f.degraded() || firstCode(got.Error) != "updates.state_unsaved" || (got.Plan == nil) != (name == "plan") {
				t.Fatalf("lost failure or published an unsaved plan: %+v", got)
			}
			f.allowWrites(t, "updates.json")
			if err := start(s, plan.GameID); err != nil {
				t.Fatal(err)
			}
			s.wg.Wait()
			got, err = s.GetUpdate(plan.GameID)
			if err != nil || got.Error != "" || got.Plan == nil || f.degraded() || (name == "prefetch" && got.State != StateReady) {
				t.Fatalf("retry: %+v, %v", got, err)
			}
		})
	}
}

func TestRolledBackGameDoesNotOfferSecondRollbackWhenStateSaveFails(t *testing.T) {
	h := newHarness(t)
	s := h.service
	plan := h.plan(t)
	if err := s.StartUpdate(plan.GameID); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	f := &persistFixture{svc: s}
	f.refuseWrites(t, "updates.json")
	err := s.Rollback(t.Context(), plan.GameID)
	if err == nil || firstCode(err.Error()) != "updates.state_unsaved" {
		t.Errorf("rollback result: %v", err)
	}
	s.wg.Wait()
	got, err := s.GetUpdate(plan.GameID)
	if err != nil || got.Plan != nil || got.State != StateIdle || got.CanRollback || got.Availability.InstalledVersion != "1.0" || got.Availability.InstalledReleaseID != "r1" || firstCode(got.Error) != "updates.state_unsaved" {
		t.Errorf("rollback reported stale state: %+v, %v", got, err)
	}
	if last := h.library.applied[len(h.library.applied)-1]; last.Version != "1.0" {
		t.Errorf("restored version = %q", last.Version)
	}
}
