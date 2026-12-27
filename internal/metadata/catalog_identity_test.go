package metadata

import (
	"context"
	"errors"
	"testing"

	"typhon/internal/catalog"
)

type identityCatalogRemote struct{ games []catalog.Game }

func (r identityCatalogRemote) Browse(context.Context, catalog.GameQuery) (catalog.GamePage, error) {
	return catalog.GamePage{Items: r.games}, nil
}

func TestUnknownPersonalGameRequiresProviderConfirmation(t *testing.T) {
	cat, err := catalog.NewServiceAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cat.SetRemoteCatalog(identityCatalogRemote{})
	svc := &Service{catalog: cat}
	_, err = svc.lookup(context.Background(), nil, catalog.Game{ID: "private", Title: "Prey"}, "", classUser)
	if !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("unknown personal identity was looked up automatically: %v", err)
	}
}

func TestArtworkReadsAndPrefetchDoNotPromoteAPreview(t *testing.T) {
	s, cat, _ := newTestService(t, nil)
	cat.SetRemoteCatalog(identityCatalogRemote{games: []catalog.Game{{ID: "preview", Title: "Preview"}}})
	page, err := cat.BrowseGames(t.Context(), catalog.GameQuery{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("browse: %v %v", page, err)
	}
	ids := []string{" preview ", "missing", "preview", ""}
	if art, err := s.GetArt(ids); err != nil || len(art) != 0 || cat.HasGame("preview") {
		t.Fatalf("unexpected preview art or promotion: %v %v", art, err)
	}
	accepted, err := s.EnsureArt(ids)
	if err != nil || len(accepted) != 3 || cat.HasGame("preview") {
		t.Fatalf("art request changed catalog membership: %v %v", accepted, err)
	}
	if _, err := cat.Promote("preview"); err != nil || !cat.HasGame("preview") {
		t.Fatalf("explicit opening failed: %v", err)
	}
}
