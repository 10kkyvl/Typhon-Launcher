package metadata

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/catalog"
)

func TestCancelledArtBatchLeavesCatalogUnchanged(t *testing.T) {
	provider := &batchProvider{fakeProvider: &fakeProvider{}, resolve: map[string]GameMetadata{
		"One": {Title: "One", ProviderID: "10"}, "Two": {Title: "Two", ProviderID: "20"},
	}}
	svc, cat, _ := newTestService(t, provider)
	games := []catalog.Game{addGame(t, cat, catalog.Game{Title: "One"}), addGame(t, cat, catalog.Game{Title: "Two"})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc.resolveArt(ctx, provider, games)
	for _, g := range games {
		got, err := cat.GetGame(g.ID)
		if err != nil || got.MetadataUpdatedAt != nil {
			t.Fatalf("changed cancelled game: %+v, %v", got, err)
		}
	}
}

func TestUnchangedMediaRequiresNoWrite(t *testing.T) {
	dir := t.TempDir()
	store, err := newAssetStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.replace("game", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, assetsFileName)); !os.IsNotExist(err) {
		t.Fatalf("unchanged index should not be written: %v", err)
	}
}

func TestArtBatchRestoresMediaIfCatalogCannotCommit(t *testing.T) {
	svc, cat, dir := newTestService(t, &fakeProvider{})
	games := []catalog.Game{addGame(t, cat, catalog.Game{Title: "One"}), addGame(t, cat, catalog.Game{Title: "Two"})}
	var rows []assetChange
	var patches []catalog.MetadataUpdate
	for i, g := range games {
		id := g.ID
		old := sampleAsset(id, "old"+id, AssetCover)
		if _, err := svc.store.replace(id, []MediaAsset{old}); err != nil {
			t.Fatal(err)
		}
		if _, ok := svc.store.find(old.ID); !ok {
			t.Fatal("missing initial asset")
		}
		next := sampleAsset(id, "new"+id, AssetCover)
		rows = append(rows, assetChange{id, []MediaAsset{next}})
		patches = append(patches, catalog.MetadataUpdate{GameID: id, Patch: catalog.MetadataPatch{IGDBID: []string{"10", "20"}[i], CoverAssetID: next.ID, UpdatedAt: old.CreatedAt}})
	}
	path := filepath.Join(dir, "catalog.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	_, _, discard, err := svc.saveArt(t.Context(), svc.languageEpoch, rows, patches)
	if err == nil || !discard {
		t.Fatalf("expected failed save and clean rollback: %v, %v", err, discard)
	}
	reopened, err := newAssetStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range games {
		got, err := cat.GetGame(g.ID)
		if err != nil || got.MetadataUpdatedAt != nil {
			t.Fatalf("catalog kept changes: %+v %v", got, err)
		}
		for _, store := range []*assetStore{svc.store, reopened} {
			if _, ok := store.find("new" + g.ID); ok {
				t.Fatal("new asset retained after rollback")
			}
			if rows := store.list(g.ID); len(rows) != 1 || rows[0].ID != "old"+g.ID {
				t.Fatalf("lost old asset: %+v", rows)
			}
		}
	}
}

func TestPruneInvalidatesBothAssetLookups(t *testing.T) {
	store, err := newAssetStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := sampleAsset("one", "cover", AssetCover)
	if _, err := store.replace("one", []MediaAsset{a}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.find(a.ID); !ok {
		t.Fatal("not found")
	}
	if _, err := store.prune(map[MediaAsset]bool{a: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.find(a.ID); ok || len(store.list("one")) != 0 {
		t.Fatal("stale media index")
	}
}
