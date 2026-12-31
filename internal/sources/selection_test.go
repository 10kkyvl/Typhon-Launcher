package sources

import (
	"reflect"
	"testing"

	"typhon/internal/catalog"
)

func TestSelectedReleasesMatchSingleLookups(t *testing.T) {
	s, cat, _ := testService(t)
	for _, g := range []catalog.Game{
		{ID: "base", ServerID: "parent", Title: "First", ExternalIDs: catalog.ExternalIDs{IGDB: "1"}},
		{ID: "edition", ParentID: "parent", ServerID: "child", Title: "Second", ExternalIDs: catalog.ExternalIDs{IGDB: "2"}},
	} {
		if _, err := cat.AddGame(g); err != nil {
			t.Fatal(err)
		}
	}
	ignored := canonicalRelease("skip", "same", "edition")
	ignored.Ignored = true
	s.releases["src"] = []*Release{canonicalRelease("lead", "same", "base"), canonicalRelease("dup", "same", "edition"), ignored, canonicalRelease("extra", "other", "missing")}
	ids := []string{"base", "edition", "base", "missing", "nothing"}
	groups := s.ReleaseGroupsFor(t.Context(), ids)
	targets := []ReleaseTarget{{Title: "First"}}
	for _, id := range ids {
		targets = append(targets, ReleaseTarget{ID: id})
		if !reflect.DeepEqual(groups[id], s.GetReleasesForGame(id)) {
			t.Fatalf("different groups for %s", id)
		}
	}
	if len(groups["base"]) != 1 || len(groups["base"][0].Duplicates) != 1 {
		t.Fatalf("edition missing: %v", groups)
	}
	lists := s.ReleasesForGames(t.Context(), targets)
	for i, target := range targets {
		if !reflect.DeepEqual(lists[i], s.ReleasesFor(target.ID, target.Title)) {
			t.Fatalf("different rows for %+v", target)
		}
	}
}
