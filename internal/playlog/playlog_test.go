package playlog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/storage"
)

func TestRecordPersistsAndPrunes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	s, err := NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	// The reload below prunes by the real clock, so the sessions are dated from it:
	// a fixed date stopped being "fresh" ninety days later.
	now := time.Now().UTC()
	s.now = func() time.Time { return now }

	old := now.Add(-Retention - time.Hour)
	s.Record("old", old.Add(-time.Hour), old)
	s.Record("fresh", now.Add(-2*time.Hour), now.Add(-time.Hour))
	s.Record("", now.Add(-time.Hour), now)
	s.Record("backwards", now, now.Add(-time.Minute))
	s.Record("zero", now, now)

	got := s.Since(time.Time{})
	if len(got) != 1 || got[0].GameID != "fresh" {
		t.Fatalf("sessions = %+v, want only fresh", got)
	}

	var onDisk document
	if err := storage.Load(path, playlogVersion, nil, &onDisk); err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Sessions) != 1 || onDisk.Sessions[0].GameID != "fresh" {
		t.Fatalf("on disk = %+v, want only fresh", onDisk)
	}

	reloaded, err := NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Since(time.Time{})) != 1 {
		t.Fatalf("reload lost sessions")
	}
}

func TestRecordRollsBackOnPersistFailure(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := NewServiceAt(filepath.Join(root, "playlog.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	s.Record("first", now.Add(-time.Hour), now)
	before := s.Since(time.Time{})

	s.mu.Lock()
	s.path = filepath.Join(blocker, "playlog.json")
	s.mu.Unlock()

	s.Record("second", now.Add(-2*time.Hour), now.Add(-time.Hour))

	after := s.Since(time.Time{})
	if len(after) != len(before) || after[0].GameID != before[0].GameID {
		t.Fatalf("sessions = %+v, want rollback to %+v", after, before)
	}

	s.mu.Lock()
	status := s.status
	s.mu.Unlock()
	if !status.Degraded || status.Message == "" {
		t.Fatalf("status = %+v, want degraded with a message", status)
	}
	if got := s.Degraded(); got != status {
		t.Fatalf("Degraded() = %+v, want %+v", got, status)
	}

	s.mu.Lock()
	s.path = filepath.Join(root, "playlog.json")
	s.mu.Unlock()
	s.Record("third", now.Add(-3*time.Hour), now.Add(-2*time.Hour))
	s.mu.Lock()
	status = s.status
	s.mu.Unlock()
	if status.Degraded {
		t.Fatalf("status = %+v, want cleared after a successful record", status)
	}
}

func TestSinceFiltersAndSorts(t *testing.T) {
	s, err := NewServiceAt(filepath.Join(t.TempDir(), "playlog.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.Record("b", now.Add(-3*time.Hour), now.Add(-2*time.Hour))
	s.Record("a", now.Add(-6*time.Hour), now.Add(-5*time.Hour))
	s.Record("c", now.Add(-time.Hour), now)

	got := s.Since(now.Add(-4 * time.Hour))
	if len(got) != 2 || got[0].GameID != "b" || got[1].GameID != "c" {
		t.Fatalf("sessions = %+v, want [b c] sorted by start", got)
	}
	got[0].GameID = "mutated"
	if s.Since(time.Time{})[1].GameID == "mutated" {
		t.Fatalf("Since must return a copy")
	}
}

func TestNewServiceAtPrunesStaleSessionsOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	now := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	stale := now.Add(-100 * 24 * time.Hour)
	if err := storage.Save(path, playlogVersion, document{Sessions: []Session{
		{GameID: "old", StartedAt: stale.Add(-time.Hour), EndedAt: stale},
	}}); err != nil {
		t.Fatal(err)
	}

	s, err := newServiceAt(path, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Since(time.Time{}); len(got) != 0 {
		t.Fatalf("sessions = %+v, want the stale session pruned on load", got)
	}
}

func TestMissingFileIsEmpty(t *testing.T) {
	s, err := NewServiceAt(filepath.Join(t.TempDir(), "none", "playlog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Since(time.Time{})) != 0 {
		t.Fatal("expected empty log")
	}
}

func TestCorruptFileFailsConstructor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlog.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewServiceAt(path); err == nil {
		t.Fatal("corrupt log must fail loudly")
	}
}
