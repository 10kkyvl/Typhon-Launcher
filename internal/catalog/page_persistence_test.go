package catalog

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/storage"
)

func TestPageChangesSurviveRestartWithoutReplacingCatalog(t *testing.T) {
	s := benchRemoteCatalog(t, 1000)
	dir := filepath.Dir(s.gamesPath)
	if err := storage.SaveList(s.gamesPath, 1, s.games); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	base := read(s.gamesPath)
	reopen := func(summary string) *Service {
		t.Helper()
		reloaded, e := NewServiceAt(dir)
		if e != nil {
			t.Fatal(e)
		}
		if len(reloaded.games) != 1000 {
			t.Fatalf("reloaded %d games", len(reloaded.games))
		}
		if reloaded.games[7].Summary != summary {
			t.Fatalf("reloaded summary = %q, want %q", reloaded.games[7].Summary, summary)
		}
		return reloaded
	}
	s = reopen("")
	save := func(summary string) error {
		t.Helper()
		page := benchRemotePage(1000, 1, 1)
		page.Items[0].Summary = summary
		s.SetRemoteCatalog(&remoteFixture{page: page})
		_, err := s.BrowseGames(t.Context(), GameQuery{Page: 1, PageSize: 1})
		return err
	}
	if err := save("first"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(base, read(s.gamesPath)) {
		t.Fatal("one edit rewrote the entire catalog")
	}
	s = reopen("first")
	if err := save("second"); err != nil {
		t.Fatal(err)
	}
	s = reopen("second")
	backup, err := s.backupGamesLocked()
	if err != nil {
		t.Fatal(err)
	}
	var stored []Game
	if err := storage.Load(backup, 1, nil, &stored); err != nil || len(stored) < 8 || stored[7].Summary != "second" {
		t.Fatalf("backup omitted page changes: %v", err)
	}
	side := filepath.Join(dir, "catalog-changes.json")
	delta := read(side)
	s.games[7].Summary = "full"
	if err := s.persistGamesLocked(); err != nil {
		t.Fatal(err)
	}
	// Simulate a stop between the snapshot rename and obsolete file cleanup.
	if err := storage.WriteAtomic(side, delta); err != nil {
		t.Fatal(err)
	}
	s = reopen("full")
	if err := os.Remove(side); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(side, 0700); err != nil {
		t.Fatal(err)
	}
	before := s.Epoch()
	if err := save("lost"); err == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	if got, err := s.GetGame("g000007"); err != nil || got.Summary != "full" || s.Epoch() != before {
		t.Fatalf("failed edit escaped rollback: %q %v", got.Summary, err)
	}
	if err := os.Remove(side); err != nil {
		t.Fatal(err)
	}
	reopen("full")
}

func TestPageChangesFoldAndConcurrentPages(t *testing.T) {
	s := benchRemoteCatalog(t, 1000)
	dir := filepath.Dir(s.gamesPath)
	if err := s.persistGamesLocked(); err != nil {
		t.Fatal(err)
	}
	merge := func(start, end int) error {
		page := GamePage{Page: 1, PageSize: end - start}
		for i := start; i < end; i++ {
			g := benchRemoteGame(i)
			g.ID, g.ServerID = g.ServerID, ""
			g.Summary = "changed"
			page.Items = append(page.Items, g)
		}
		_, err := s.commitPage(page, filepath.Join(dir, "catalog-pages", page.Items[0].ID+".json"), "", "", &browseTiming{})
		return err
	}
	if err := merge(0, maxPageChanges); err != nil {
		t.Fatal(err)
	}
	if len(s.changes.Rows) != maxPageChanges {
		t.Fatalf("unexpected changes: %d", len(s.changes.Rows))
	}
	if err := merge(maxPageChanges, maxPageChanges+1); err != nil {
		t.Fatal(err)
	}
	if len(s.changes.Rows) != 0 {
		t.Fatal("edits did not fold")
	}
	done := make(chan error, 2)
	for i := maxPageChanges + 1; i < maxPageChanges+3; i++ {
		go func() { done <- merge(i, i+1) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	games, err := ReadStoredGames(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range maxPageChanges + 3 {
		if games[i].Summary != "changed" {
			t.Fatalf("lost change at %d", i)
		}
	}
	// A matching revision with a mismatched identity is corruption.
	s.changes.Rows[maxPageChanges+1] = games[0]
	if err := storage.Save(changesPath(s.gamesPath), 1, s.changes); err != nil {
		t.Fatal(err)
	}
	if _, err := NewServiceAt(dir); err == nil {
		t.Fatal("invalid change accepted")
	}
	if err := os.Remove(s.gamesPath); err != nil {
		t.Fatal(err)
	}
	if _, err := NewServiceAt(dir); err == nil {
		t.Fatal("orphaned changes mistaken for an empty catalog")
	}
}
