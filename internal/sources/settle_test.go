package sources

import (
	"testing"

	"typhon/internal/catalog"
)

func TestPublishedReleasesStayStableAcrossManualEdits(t *testing.T) {
	s, cat, dir := testService(t)
	game, err := cat.AddGame(catalog.Game{Title: "My Choice"})
	if err != nil {
		t.Fatal(err)
	}
	a := feedEntry{Title: "Old Entry", URIs: []string{magnetOf("a")}}
	b := feedEntry{Title: "Fresh Entry", URIs: []string{magnetOf("b")}}
	server := newFeedServer(t, feedBody(t, "Feed", a))
	src := addSource(t, s, server.url())
	server.set(feedBody(t, "Feed", a, b), "\"v2\"")
	if _, err := s.RefreshSource(src.ID); err != nil {
		t.Fatal(err)
	}
	first := s.releases[src.ID]
	if len(first) != 2 || !first[1].New {
		t.Fatalf("expected an unread second release: %v", first)
	}
	id := first[1].ID
	if err := s.AcknowledgeNew(src.ID); err != nil {
		t.Fatal(err)
	}
	read := s.releases[src.ID]
	if err := s.ConfirmMatch(id, game.ID); err != nil {
		t.Fatal(err)
	}
	matched := s.releases[src.ID]
	if err := s.IgnoreRelease(id, true); err != nil {
		t.Fatal(err)
	}

	if !first[1].New || first[1].Locked || first[1].Ignored {
		t.Error("acknowledgement changed an earlier snapshot")
	}
	if read[1].New || read[1].Locked || read[1].Ignored {
		t.Error("manual match changed an earlier snapshot")
	}
	if !matched[1].Locked || matched[1].Ignored {
		t.Error("ignore changed an earlier snapshot")
	}
	for _, service := range []*Service{s, mustServiceAt(t, dir, cat)} {
		r, ok := service.FindRelease(id)
		if !ok || r.New || !r.Ignored || !r.Locked || r.CanonicalGameID == nil || *r.CanonicalGameID != game.ID {
			t.Fatalf("edits were not saved together: %v", r)
		}
	}
}
