package catalog

import (
	"testing"
	"time"
)

func TestReadingAPreviewDoesNotPersistIt(t *testing.T) {
	s := newTestService(t)
	s.rememberDiscoveryGames([]RecommendationItem{{Game: Game{ID: "pick", Title: "Preview"}}})
	// The list and art readers must also work on a read-only disk.
	s.gamesPath = t.TempDir()
	game, err := s.GetGame("pick")
	if err != nil || game.Title != "Preview" {
		t.Fatalf("read preview: %q, %v", game.Title, err)
	}
	if len(s.ListGames()) != 0 {
		t.Fatal("read promoted the preview")
	}
}

func TestCatalogQueriesCanShareAReadLock(t *testing.T) {
	s := newTestService(t)
	seed(t, s, Game{ID: "g", Title: "Game", ExternalIDs: ExternalIDs{IGDB: "5"}})
	s.mu.RLock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ListOverrides()
		if names := s.TitlesOf([]string{"g", "missing", "g", ""}, []string{"a", "b", "c", "d"}); len(names) != 4 || names[0] != "Game" || names[1] != "" || names[2] != "Game" || names[3] != "" {
			t.Errorf("batch titles: %+v", names)
		}
		if games := s.GamesForArt([]string{" g ", "missing", "g", ""}); len(games) != 1 || games["g"].Title != "Game" {
			t.Errorf("art games: %+v", games)
		}
		s.GenreFacets()
		if len(s.GetGames([]string{"g"})) != 1 || s.QueryGames(GameQuery{}).Total != 1 {
			t.Error("missing game in list")
		}
		if s.TitleOf("g") != "Game" || s.IGDBIDOf("g") != "5" {
			t.Error("title or IGDB id missing")
		}
		if _, ok := s.GameByIGDB("5"); !ok {
			t.Error("missing IGDB record")
		}
		if _, ok := s.LookupByTitle("Game"); !ok {
			t.Error("missing title")
		}
		if _, err := s.GetGame("g"); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-done:
		s.mu.RUnlock()
	case <-time.After(2 * time.Second):
		s.mu.RUnlock()
		<-done
		t.Fatal("a read-only query acquired an exclusive lock")
	}
}

func TestConcurrentOpenAndPreviewPersistOneCard(t *testing.T) {
	dir := t.TempDir()
	s, err := NewServiceAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.rememberDiscoveryGames([]RecommendationItem{{Game: Game{ID: "pick", Title: "Preview"}}})
	const count = 32
	start := make(chan struct{})
	done := make(chan struct{}, count)
	for i := range count {
		go func() {
			defer func() { done <- struct{}{} }()
			<-start
			read := s.GetGame
			if i%2 == 0 {
				read = s.Promote
			}
			game, err := read("pick")
			if err != nil || game.ID != "pick" {
				t.Errorf("open: %v, %v", game, err)
			}
		}()
	}
	close(start)
	for range count {
		<-done
	}
	reopened, err := NewServiceAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.ListGames()) != 1 || len(reopened.ListGames()) != 1 || !reopened.HasGame("pick") {
		t.Fatal("expected one durable game in memory and on disk")
	}
}

func TestBatchReadersPreserveRedirectedKeys(t *testing.T) {
	s := newTestService(t)
	seed(t, s, Game{ID: "stored", Title: "Stored"}, Game{ID: "old", Title: "Retired title"})
	s.mu.Lock()
	s.redirects = map[string]string{"old": "stored"}
	s.rebuildLocked()
	s.mu.Unlock()
	ids := []string{"old", "stored", "old", "lost"}
	names, games := s.TitlesOf(ids, nil), s.GamesForArt(ids)
	if len(names) != len(ids) || names[3] != "" || len(games) != 2 {
		t.Fatalf("names=%v games=%v", names, games)
	}
	for i, id := range ids[:3] {
		if names[i] != s.TitleOf(id) || games[id].ID != "stored" || games[id].Title != names[i] {
			t.Fatalf("redirected result lost its key: %q, %v, %v", id, names, games[id])
		}
	}
}
