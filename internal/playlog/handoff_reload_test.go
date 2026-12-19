package playlog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/storage"
)

func handoffClock() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }

func mustPlaylogAt(t *testing.T, path string) *Service {
	t.Helper()
	s, err := newServiceAt(path, handoffClock)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sessionsOnDisk(t *testing.T, path string) document {
	t.Helper()
	var doc document
	if err := storage.Load(path, playlogVersion, nil, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// A successor of a seamless update reads the play log while the old launcher
// still runs, and the old one records the session that ended in its last
// moments. The re-read before the gate opens makes the successor's next save
// keep that session.
func TestTheReReadBeforeTheGateKeepsTheOldLaunchersSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	now := handoffClock()
	old := mustPlaylogAt(t, path)
	succ := mustPlaylogAt(t, path)

	old.Record("old-game", now.Add(-3*time.Hour), now.Add(-2*time.Hour))
	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v", err)
	}
	succ.Record("new-game", now.Add(-time.Hour), now)

	doc := sessionsOnDisk(t, path)
	if len(doc.Sessions) != 2 {
		t.Fatalf("playlog.json holds %d sessions (%+v), want the old launcher's and the successor's", len(doc.Sessions), doc.Sessions)
	}
	days := map[string]bool{}
	for _, day := range doc.Days {
		days[day.GameID] = true
	}
	if !days["old-game"] || !days["new-game"] {
		t.Fatalf("playlog.json days = %+v, want both games counted", doc.Days)
	}
	if got := succ.Since(time.Time{}); len(got) != 2 {
		t.Fatalf("the successor holds %d sessions, want 2", len(got))
	}
}

// The re-read reads the file the way the constructor does: a v1 file is
// migrated and sessions past the retention are pruned.
func TestTheReReadBeforeTheGateMigratesAndPrunesLikeTheConstructor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	now := handoffClock()
	succ := mustPlaylogAt(t, path)
	stale := now.Add(-Retention - time.Hour)
	if err := storage.Save(path, 1, []Session{
		{GameID: "stale", StartedAt: stale.Add(-time.Hour), EndedAt: stale},
		{GameID: "fresh", StartedAt: now.Add(-2 * time.Hour), EndedAt: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v", err)
	}

	got := succ.Since(time.Time{})
	if len(got) != 1 || got[0].GameID != "fresh" {
		t.Fatalf("sessions = %+v, want only the fresh one", got)
	}
	stats, err := succ.Stats("week")
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalSeconds != int64(time.Hour/time.Second) {
		t.Fatalf("stats total = %d s, want the migrated days of the fresh session", stats.TotalSeconds)
	}
}

// A file gone at the re-read is an empty log, as at construction.
func TestTheReReadBeforeTheGateTakesAMissingFileAsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	now := handoffClock()
	seed := mustPlaylogAt(t, path)
	seed.Record("a", now.Add(-time.Hour), now)
	succ := mustPlaylogAt(t, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v for a missing file", err)
	}
	if got := succ.Since(time.Time{}); len(got) != 0 {
		t.Fatalf("sessions = %+v, want none", got)
	}
	succ.Record("b", now.Add(-time.Hour), now)
	if got := sessionsOnDisk(t, path).Sessions; len(got) != 1 || got[0].GameID != "b" {
		t.Fatalf("playlog.json sessions = %+v, want only b", got)
	}
}

// A file the re-read cannot parse is the only copy of the player's play
// time: the successor keeps what it read at construction, says it is
// degraded, and never saves its stale copy over the file.
func TestAFailedReReadBeforeTheGateNeverSavesOverTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	now := handoffClock()
	seed := mustPlaylogAt(t, path)
	seed.Record("a", now.Add(-3*time.Hour), now.Add(-2*time.Hour))
	succ := mustPlaylogAt(t, path)
	broken := []byte(`{"version":2,"data":{"sessions":[`)
	if err := storage.WriteAtomic(path, broken); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err == nil {
		t.Fatal("ReloadBeforeGateOpens() = nil for a file that cannot be parsed")
	}
	if got := succ.Since(time.Time{}); len(got) != 1 || got[0].GameID != "a" {
		t.Fatalf("sessions = %+v, want the one read at construction", got)
	}
	if status := succ.Degraded(); !status.Degraded || status.Message == "" {
		t.Fatalf("Degraded() = %+v, want degraded with a message", status)
	}

	succ.Record("b", now.Add(-time.Hour), now)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(broken) {
		t.Fatalf("playlog.json = %s, want it untouched", raw)
	}
	if got := succ.Since(time.Time{}); len(got) != 1 {
		t.Fatalf("sessions = %+v, want the refused session rolled back", got)
	}
	if status := succ.Degraded(); !status.Degraded {
		t.Fatalf("Degraded() = %+v after a refused record, want it to stay degraded", status)
	}
}
