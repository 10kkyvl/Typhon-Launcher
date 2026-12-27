package relocate

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// outcomeRecorder keeps the outcome of every "move recovery finished" line by
// job.
type outcomeRecorder struct {
	mu       sync.Mutex
	outcomes map[string]string
}

func (r *outcomeRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *outcomeRecorder) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r *outcomeRecorder) WithGroup(string) slog.Handler            { return r }
func (r *outcomeRecorder) Handle(_ context.Context, rec slog.Record) error {
	if rec.Message != "move recovery finished" {
		return nil
	}
	var job, outcome string
	rec.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "job":
			job = a.Value.String()
		case "outcome":
			outcome = a.Value.String()
		}
		return true
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outcomes[job] = outcome
	return nil
}

func (r *outcomeRecorder) outcome(job string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.outcomes[job]
}

func recordOutcomes(t *testing.T) *outcomeRecorder {
	t.Helper()
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	rec := &outcomeRecorder{outcomes: map[string]string{}}
	slog.SetDefault(slog.New(rec))
	return rec
}

// The recovery log says what became of each job: a failed move whose retry
// finished it completed; a move that was already over when the launcher quit
// was only surfaced.
func TestRecoveryLogsTheOutcomeOfARetryThatFinished(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	root, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	mustMkdirFile(t, newDownloads, "a.bin", "first")
	if err := os.RemoveAll(cfg.DownloadsPath); err != nil {
		t.Fatal(err)
	}
	journal := []Job{
		failedDownloadsJob("retried", cfg.DownloadsPath, newDownloads),
		{ID: "over", Scope: ScopeGame, Stage: StageCancelled, GameID: "g", Source: filepath.Join(t.TempDir(), "a"), Target: filepath.Join(t.TempDir(), "b")},
	}
	rec := recordOutcomes(t)

	next := nextStart(t, journal, set, nil, nil)

	if got := next.List(); len(got) != 0 {
		t.Fatalf("journal after recovery = %+v, want both entries gone", got)
	}
	if got := rec.outcome("retried"); got != "completed" {
		t.Fatalf("outcome of the retried move = %q, want completed", got)
	}
	if got := rec.outcome("over"); got != "surfaced" {
		t.Fatalf("outcome of the move already over = %q, want surfaced", got)
	}
}
