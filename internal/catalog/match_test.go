package catalog

import (
	"math"
	"testing"
)

// Bug: a sequel whose title matches a catalog entry literally (exact_title,
// score 0.98) was sent to review whenever the catalog also held the
// prequel, because the prequel is always a decent fuzzy sibling (score
// capped at 0.95) and 0.98-0.95=0.03 < AmbiguityDelta (0.04). Ambiguity must
// only be judged among candidates that matched the same way; a literal
// title hit does not lose to a same-family fuzzy neighbor.
func TestResolveExactTitleBeatsFuzzySequelSibling(t *testing.T) {
	s := newTestService(t)
	games := seed(t, s,
		Game{Title: "Tormented Souls"},
		Game{Title: "Tormented Souls 2"},
	)

	match := s.Resolve(query("Tormented Souls 2"))
	if match.Status != StatusMatched {
		t.Fatalf("status = %s, want matched (match = %+v)", match.Status, match)
	}
	if match.GameID != games[1].ID {
		t.Fatalf("game = %s, want the sequel %s", match.GameID, games[1].ID)
	}
	if match.Method != MethodExactTitle {
		t.Fatalf("method = %s, want exact_title", match.Method)
	}
}

// Regression: two catalog entries that share the exact same title (the
// launcher's real catalog has this for Celeste, Hades, Hollow Knight) must
// still require manual review — real ambiguity within the same match class
// is not affected by the fix above.
func TestResolveDuplicateExactTitlesStayAmbiguous(t *testing.T) {
	s := newTestService(t)
	seed(t, s,
		Game{Title: "Hollow Knight"},
		Game{Title: "Hollow Knight"},
	)

	match := s.Resolve(query("Hollow Knight"))
	if match.Status != StatusReview {
		t.Fatalf("status = %s, want review (match = %+v)", match.Status, match)
	}
	if match.GameID != "" {
		t.Fatalf("game = %s, want empty for ambiguous match", match.GameID)
	}
}

func TestCatalogMatchProfile(t *testing.T) {
	for _, tc := range []struct {
		year      *int
		developer string
		want      float64
	}{
		{nil, "", 0.86},
		{year(2000), "", 0.89},
		{year(2001), "", 0.78},
		{year(0), "", 0.78},
		{year(1999), "leaf  inc.", 0.80},
		{year(2000), "Leaf Inc.", 0.91},
	} {
		q := Query{Year: 2000, Developer: "Leaf Inc."}
		got := adjust(0.86, q, Game{ReleaseYear: tc.year, Developer: tc.developer})
		if math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("score = %.12f, want %.12f", got, tc.want)
		}
	}
	idx := buildIndex([]Game{{ID: "1", Title: "Red Leaf", Aliases: []string{"Листок"}, ReleaseYear: year(2000)}})
	for _, tc := range []struct {
		title string
		year  int
		want  Status
		score float64
	}{
		{"Red Leaf", 0, StatusMatched, 0.98},
		{"Листок", 0, StatusMatched, 0.97},
		{"Red Leaf", 2000, StatusMatched, 1},
		{"Red Leaf", 2001, StatusReview, 0.90},
		{"Red Leaf Bay", 0, StatusReview, 5.0 / 6.0},
		{"Red Leaf Y", 2000, StatusReview, 0.93},
	} {
		q := query(tc.title)
		q.Year = tc.year
		got := idx.resolve(q, nil)
		if got.Status != tc.want || math.Abs(got.Confidence-tc.score) > 1e-12 {
			t.Errorf("%q (%d): got %+v, want %s %.12f", tc.title, tc.year, got, tc.want, tc.score)
		}
	}
}
