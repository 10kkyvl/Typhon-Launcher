package catalog

import (
	"reflect"
	"slices"
	"testing"
)

func TestIndexUpdateKeepsSharedPostings(t *testing.T) {
	games := []Game{
		{ID: "a", Title: "Storm One", Aliases: []string{"Saga"}},
		{ID: "b", Title: "Storm Two", Aliases: []string{"Saga", "Saga!"}},
		{ID: "c", Title: "Storm Three", Aliases: []string{"Saga"}},
	}
	idx := buildIndex(games)
	shared := idx.byToken["storm"]
	alias := idx.byAlias["saga"]
	original := games[1]
	update := func(next Game) {
		t.Helper()
		old := games[1]
		games[1] = next
		idx.update(1, old)
		if !reflect.DeepEqual(idx, buildIndex(games)) {
			t.Fatalf("index differs after changing %q to %q", old.Title, next.Title)
		}
	}
	changed := original
	changed.Summary = "updated"
	changed.GameType = "DLC"
	changed.ExternalIDs.IGDB = "22"
	update(changed)
	if &idx.byToken["storm"][0] != &shared[0] || &idx.byAlias["saga"][0] != &alias[0] {
		t.Error("unrelated metadata copied a shared posting")
	}
	changed.Title = "Storm Two Deluxe"
	changed.Aliases = []string{"Legend"}
	update(changed)
	if &idx.byToken["storm"][0] != &shared[0] {
		t.Error("rename copied an unchanged token posting")
	}
	changed.Title = "Deluxe"
	update(changed)
	if !slices.Equal(shared, []int{0, 1, 2}) || !slices.Equal(alias, []int{0, 1, 2}) {
		t.Fatal("removal changed a previous posting")
	}
	without := idx.byToken["storm"]
	update(original)
	if !slices.Equal(without, []int{0, 2}) {
		t.Fatal("restoring a game changed a previous posting")
	}
}
