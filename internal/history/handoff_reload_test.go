package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

func mustHistoryAt(t *testing.T, path string) *Service {
	t.Helper()
	s, err := NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func recordsOnDisk(t *testing.T, path string) []Record {
	t.Helper()
	var records []Record
	if err := storage.Load(path, historyVersion, nil, &records); err != nil {
		t.Fatal(err)
	}
	return records
}

// A successor of a seamless update reads the history while the old launcher
// still runs, and the old one records the job that ended in its last moments.
// The re-read before the gate opens makes the successor's next save keep it.
func TestTheReReadBeforeTheGateKeepsTheOldLaunchersRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	old := mustHistoryAt(t, path)
	succ := mustHistoryAt(t, path)

	if err := old.Record(Record{Kind: KindInstalled, Title: "Old"}); err != nil {
		t.Fatal(err)
	}
	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v", err)
	}
	if err := succ.Record(Record{Kind: KindInstalled, Title: "New"}); err != nil {
		t.Fatal(err)
	}

	got := recordsOnDisk(t, path)
	if len(got) != 2 || got[0].Title != "Old" || got[1].Title != "New" {
		t.Fatalf("history.json = %+v, want the old launcher's record and the successor's", got)
	}
	if list := succ.List(Filter{}); len(list) != 2 {
		t.Fatalf("the successor holds %d records, want 2", len(list))
	}
}

// The re-read trims the records the way the constructor does.
func TestTheReReadBeforeTheGateTrimsLikeTheConstructor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	succ := mustHistoryAt(t, path)
	now := time.Now()
	if err := storage.Save(path, historyVersion, []Record{
		{ID: "stale", Kind: KindInstalled, Title: "Stale", At: now.Add(-maxAge - time.Hour)},
		{ID: "fresh", Kind: KindInstalled, Title: "Fresh", At: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v", err)
	}
	if got := succ.List(Filter{}); len(got) != 1 || got[0].ID != "fresh" {
		t.Fatalf("records = %+v, want only the fresh one", got)
	}
}

// A file gone at the re-read is an empty history, as at construction.
func TestTheReReadBeforeTheGateTakesAMissingHistoryAsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	seed := mustHistoryAt(t, path)
	if err := seed.Record(Record{Kind: KindInstalled, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	succ := mustHistoryAt(t, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatalf("ReloadBeforeGateOpens() = %v for a missing file", err)
	}
	if got := succ.List(Filter{}); len(got) != 0 {
		t.Fatalf("records = %+v, want none", got)
	}
}

// A file the re-read cannot parse is the only copy of the player's history:
// the successor keeps what it read at construction, says it is degraded, and
// refuses to save its stale copy over the file, by Record and by Clear.
func TestAFailedReReadBeforeTheGateNeverSavesOverTheHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	seed := mustHistoryAt(t, path)
	if err := seed.Record(Record{Kind: KindInstalled, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	succ := mustHistoryAt(t, path)
	broken := []byte(`{"version":1,"data":[{"id":"a",`)
	if err := storage.WriteAtomic(path, broken); err != nil {
		t.Fatal(err)
	}

	if err := succ.ReloadBeforeGateOpens(t.Context()); err == nil {
		t.Fatal("ReloadBeforeGateOpens() = nil for a file that cannot be parsed")
	}
	if got := succ.List(Filter{}); len(got) != 1 || got[0].Title != "A" {
		t.Fatalf("records = %+v, want the one read at construction", got)
	}
	if status := succ.StatusOf(); !status.Degraded || status.Message == "" {
		t.Fatalf("StatusOf() = %+v, want degraded with a message", status)
	}

	if err := succ.Record(Record{Kind: KindInstalled, Title: "B"}); err == nil {
		t.Fatal("Record() saved over a history file that could not be read")
	}
	err := succ.Clear()
	if code := uierr.Code(err); code != "history.clear_failed" {
		t.Fatalf("Clear() = %v (code %q), want history.clear_failed", err, code)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(broken) {
		t.Fatalf("history.json = %s, want it untouched", raw)
	}
	if got := succ.List(Filter{}); len(got) != 1 || got[0].Title != "A" {
		t.Fatalf("records = %+v, want the refused changes rolled back", got)
	}
	if status := succ.StatusOf(); !status.Degraded {
		t.Fatalf("StatusOf() = %+v after refused saves, want it to stay degraded", status)
	}
}
