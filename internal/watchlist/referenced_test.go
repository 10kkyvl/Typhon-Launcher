package watchlist

import (
	"path/filepath"
	"slices"
	"testing"

	"typhon/internal/storage"
)

func TestReferencedGameIDsHoldWatchedGamesAndAlerts(t *testing.T) {
	s, rels, _ := newTestService(t)
	rels.set("g1", rel("r1", "1.0", false))
	if _, err := s.Watch("g2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Watch("g1"); err != nil {
		t.Fatal(err)
	}

	if got, want := s.ReferencedGameIDs(), []string{"g1", "g2"}; !slices.Equal(got, want) {
		t.Fatalf("ReferencedGameIDs() = %#v, want %#v", got, want)
	}
}

func TestReferencedGameIDsHoldAnAlertWithoutItsEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watchlist.json")
	saved := state{
		Entries: []Entry{{GameID: "g1"}, {GameID: "g1"}},
		Alerts:  []Alert{{ID: "a1", GameID: "g3"}, {ID: "a2", GameID: ""}},
	}
	if err := storage.Save(path, watchlistVersion, saved); err != nil {
		t.Fatal(err)
	}
	s, err := NewServiceAt(path, &fakeReleases{}, fakeTitles{})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := s.ReferencedGameIDs(), []string{"g1", "g3"}; !slices.Equal(got, want) {
		t.Fatalf("ReferencedGameIDs() = %#v, want %#v", got, want)
	}
}

func TestReferencedGameIDsOfAnEmptyList(t *testing.T) {
	s, _, _ := newTestService(t)
	if got := s.ReferencedGameIDs(); got == nil || len(got) != 0 {
		t.Fatalf("ReferencedGameIDs() = %#v, want an empty list", got)
	}
}
