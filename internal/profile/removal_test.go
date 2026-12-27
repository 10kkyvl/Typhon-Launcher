package profile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/library"
	"typhon/internal/playlog"
)

func TestRemovedGameHistorySurvivesReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.json")
	if err := os.WriteFile(path, []byte(`[{"id":"game","title":"Historical game","cover":"cover.jpg","canonicalGameId":"42","playtimeSeconds":7200,"status":"completed"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := library.NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	log, err := playlog.NewServiceAt(filepath.Join(dir, "playlog.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Keep the session within retention and always cross midnight,
	// regardless of when or where this test runs.
	midnight := time.Now().UTC().AddDate(0, 0, -1).Truncate(24 * time.Hour)
	end := midnight.Add(30*time.Minute + 500*time.Millisecond)
	log.Record("game", end.Add(-time.Hour), end)
	service, err := NewService(lib, log, stubCatalog{}, func() []string { return []string{"most_played"} }, noLayout)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return end }
	before, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.RemoveGame("game"); err != nil {
		t.Fatal(err)
	}
	lib, err = library.NewServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	log, err = playlog.NewServiceAt(filepath.Join(dir, "playlog.json"))
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewService(lib, log, stubCatalog{}, func() []string { return []string{"most_played"} }, noLayout)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.now = service.now
	after, err := reloaded.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.GetGames()) != 0 {
		t.Fatal("removed game returned to library")
	}
	if after.Stats.Games != 0 || after.Stats.Hours != before.Stats.Hours || after.Stats.Completed != before.Stats.Completed || after.Stats.MonthSeconds != before.Stats.MonthSeconds {
		t.Fatalf("before=%+v after=%+v", before.Stats, after.Stats)
	}
	if len(after.Activity) != 2 {
		t.Fatalf("activity lost: %+v", after.Activity)
	}
	for i, day := range after.Activity {
		want := midnight.AddDate(0, 0, -i).Format(time.DateOnly)
		if day.Date != want || len(day.Entries) != 1 || day.Entries[0].Seconds != 1800 {
			t.Fatalf("activity = %+v, want 1800 seconds on %s", day, want)
		}
		game := day.Entries[0].Game
		if game.Title != "Historical game" || game.Cover != "cover.jpg" || game.CanonicalGameID != "42" || !game.Archived {
			t.Fatalf("metadata lost: %+v", game)
		}
	}
	if len(after.Showcase[0].Games) != 0 {
		t.Fatal("archived game in showcase")
	}
}
