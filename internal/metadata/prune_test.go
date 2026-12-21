package metadata

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/catalog"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func cacheForPruning(t *testing.T, s *Service, id, key string, at time.Time) MediaAsset {
	t.Helper()
	a := sampleAsset(id, "art-"+id, AssetCover)
	a.CreatedAt = at
	writeAssetFile(t, s.store.root, a.Path)
	if _, err := s.store.replace(id, []MediaAsset{a}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.steam.put(id, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := s.saves.put(savesEntry{ProviderID: key, FetchedAt: at, Missing: true}); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPruneCachesFollowsTheCompactedCatalogAndProviderKeys(t *testing.T) {
	s, cat, dir := newTestService(t, nil)
	if err := s.variants.waitSweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	keep := addGame(t, cat, catalog.Game{ID: "kept", Title: "Kept", ServerID: "shared", ExternalIDs: catalog.ExternalIDs{IGDB: "111"}})
	addGame(t, cat, catalog.Game{ID: "unused", Title: "Old", ServerID: "old", ExternalIDs: catalog.ExternalIDs{IGDB: "111"}})
	addGame(t, cat, catalog.Game{ID: "second", Title: "Other", ExternalIDs: catalog.ExternalIDs{Steam: "222"}})
	kept := cacheForPruning(t, s, keep.ID, "111", at)
	gone := cacheForPruning(t, s, "unused", "111", at)
	stale := cacheForPruning(t, s, "oldOrphan", "333", at)
	extra := cacheForPruning(t, s, "second", "steam:222", at)
	variant := writeAssetFile(t, s.store.root, variantBase(gone.Path, "stamp", 256)+".jpg")
	note := writeAssetFile(t, s.store.root, "games/unused/save.dat")
	if _, err := cat.Compact(t.Context(), []string{keep.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneCaches(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneCaches(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewServiceAt(dir, cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, svc := range []*Service{s, reopened} {
		for _, a := range []MediaAsset{kept, extra, gone, stale} {
			want := a.ID == kept.ID || a.ID == extra.ID
			_, assetOK := svc.store.find(a.ID)
			_, steamOK := svc.steam.get(a.GameID)
			if assetOK != want || steamOK != want {
				t.Errorf("%s: art=%v steam=%v, want %v", a.ID, assetOK, steamOK, want)
			}
		}
		for key, want := range map[string]bool{"111": true, "steam:222": true, "333": false} {
			if _, ok := svc.saves.peek(key); ok != want {
				t.Errorf("provider %s cached=%v", key, ok)
			}
		}
	}
	for _, p := range []string{kept.Path, extra.Path, "games/unused/save.dat"} {
		if _, err := os.Stat(filepath.Join(s.store.root, filepath.FromSlash(p))); err != nil {
			t.Error(err)
		}
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "payload" {
		t.Errorf("unrelated data changed: %q %v", data, err)
	}
	for _, p := range []string{variant, filepath.Join(s.store.root, stale.Path), filepath.Join(s.store.root, gone.Path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("cache file %s survived: %v", p, err)
		}
	}
}

func TestPruneCachesPreservesIndexAndFilesWhenTheWriteFails(t *testing.T) {
	s, cat, dir := newTestService(t, nil)
	a := cacheForPruning(t, s, "gone", "old", time.Now())
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.PruneCaches(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	bad := filepath.Join(dir, "blocked")
	if err := os.WriteFile(bad, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	s.store.path, s.steam.path, s.saves.path = filepath.Join(bad, "media"), filepath.Join(bad, "steam"), filepath.Join(bad, "saves")
	if err := s.PruneCaches(t.Context()); err == nil {
		t.Fatal("ignored failure to save")
	}
	reopened, err := NewServiceAt(dir, cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, svc := range []*Service{s, reopened} {
		_, steam := svc.steam.get(a.GameID)
		_, saves := svc.saves.peek("old")
		if len(svc.store.list(a.GameID)) != 1 || !steam || !saves {
			t.Errorf("failed prune lost entries, steam=%v saves=%v", steam, saves)
		}
	}
	if _, err := os.Stat(filepath.Join(s.store.root, a.Path)); err != nil {
		t.Error(err)
	}
}

func TestPruneCachesSkipsRefreshedEntries(t *testing.T) {
	s, _, _ := newTestService(t, nil)
	now := time.Now()
	cacheForPruning(t, s, "game", "primary", now)
	cacheForPruning(t, s, "missing", "gone", now)
	plan := s.planPrune()
	current := cacheForPruning(t, s, "game", "primary", now.Add(time.Hour))
	if err := s.applyPrune(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.store.find(current.ID); !ok {
		t.Error("lost replacement image")
	}
	if _, ok := s.steam.get(current.GameID); !ok {
		t.Error("lost new steam entry")
	}
	if _, ok := s.saves.peek("primary"); !ok {
		t.Error("lost new save paths")
	}
	if _, err := os.Stat(filepath.Join(s.store.root, current.Path)); err != nil {
		t.Error(err)
	}
	if len(s.store.list("missing")) != 0 {
		t.Error("unrelated refresh blocked pruning")
	}
}

func TestPruneCachesRestoresTheFailedStore(t *testing.T) {
	for _, failed := range []string{"steam", "saves"} {
		t.Run(failed, func(t *testing.T) {
			s, cat, dir := newTestService(t, nil)
			now := time.Now()
			if _, err := s.steam.put("orphan", nil, now); err != nil {
				t.Fatal(err)
			}
			if err := s.saves.put(savesEntry{ProviderID: "key", FetchedAt: now, Missing: true}); err != nil {
				t.Fatal(err)
			}
			bad := filepath.Join(dir, "blocked")
			if err := os.WriteFile(bad, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			if failed == "steam" {
				s.steam.path = filepath.Join(bad, "steam")
			} else {
				s.saves.path = filepath.Join(bad, "saves")
			}
			if err := s.PruneCaches(t.Context()); err == nil {
				t.Fatal("dropped a persist failure")
			}
			again, err := NewServiceAt(dir, cat, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, svc := range []*Service{s, again} {
				_, steam := svc.steam.get("orphan")
				_, saves := svc.saves.peek("key")
				if steam != (failed == "steam") || !saves {
					t.Errorf("memory or disk mismatch after %s failed: steam %v, saves %v", failed, steam, saves)
				}
			}
			if err := again.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := again.ServiceShutdown(); err != nil {
					t.Error(err)
				}
			}()
			if err := again.PruneCaches(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, ok := again.saves.peek("key"); ok {
				t.Error("next startup failed to retry")
			}
			if _, ok := again.steam.get("orphan"); ok {
				t.Error("next startup failed to retry Steam cleanup")
			}
		})
	}
}

func TestPruneCachesKeepsMediaSharedWithAnotherCard(t *testing.T) {
	s, cat, _ := newTestService(t, nil)
	keep := addGame(t, cat, catalog.Game{Title: "Kept", ID: "live"})
	asset := cacheForPruning(t, s, "obsolete", "spare", time.Now())
	shared := asset
	shared.GameID = keep.ID
	if _, err := s.store.replace(keep.ID, []MediaAsset{shared}); err != nil {
		t.Fatal(err)
	}
	flight, _ := s.saves.join("spare")
	defer s.saves.finish("spare", flight, SavePaths{}, nil)
	if err := s.PruneCaches(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(s.store.list(keep.ID)) != 1 || len(s.store.list("obsolete")) != 0 {
		t.Fatal("wrong card retained")
	}
	if _, err := os.Stat(filepath.Join(s.store.root, asset.Path)); err != nil {
		t.Error(err)
	}
	if _, ok := s.saves.peek("spare"); !ok {
		t.Fatal("pruned an in-flight provider")
	}
}

func TestPruneCachesStopsWithMetadataDuringVariantSweep(t *testing.T) {
	s, _, _ := newTestService(t, nil)
	if err := s.variants.waitSweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := cacheForPruning(t, s, "obsolete", "unreferenced", time.Now())
	wait := make(chan struct{})
	defer close(wait)
	s.variants.mu.Lock()
	s.variants.swept = wait
	s.variants.mu.Unlock()
	lifetime, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.pruneDuringStartup(t.Context(), lifetime) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup blocked on the variant sweep")
	}
	if _, ok := s.store.find(a.ID); !ok {
		t.Fatal("cleanup ran after cancellation")
	}
}
