package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/catalog"
	"typhon/internal/library"
	"typhon/internal/settings"
)

func TestSyncLibraryRemoveDeletesRecord(t *testing.T) {
	s, err := library.NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.AddCatalogGame("catalog-c1", "Game", "")
	if err != nil {
		t.Fatal(err)
	}
	err = (syncLibrary{svc: s}).Remove("catalog-c1")
	_, findErr := s.Find(g.ID)
	if err != nil || findErr == nil {
		t.Fatalf("Remove: err = %v, record still present = %v", err, findErr == nil)
	}
}

func TestSyncLibraryCarriesTheCompletionDateBothWays(t *testing.T) {
	s, err := library.NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.AddCatalogGame("catalog-c1", "Game", "")
	if err != nil {
		t.Fatal(err)
	}
	adapter := syncLibrary{svc: s}
	status := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	done := status.Add(-24 * time.Hour)
	err = adapter.Apply([]accountsync.Game{{CanonicalGameID: "catalog-c1", Status: library.StatusMastered, StatusAt: &status, CompletedAt: &done}})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	stored, err := s.Find(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != library.StatusMastered || stored.CompletedAt == nil || !stored.CompletedAt.Equal(done) {
		t.Fatalf("stored game = %+v, want mastered with the synced date", stored)
	}
	snapshot, err := adapter.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot) != 1 || snapshot[0].CompletedAt == nil || !snapshot[0].CompletedAt.Equal(done) {
		t.Fatalf("snapshot = %+v, want the date to come back", snapshot)
	}
}

func TestSyncLibraryKeepsTimeRecordedDuringFetch(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.NewServiceAt(dir)
	must(err)
	card, err := cat.EnsureByIGDB("42", "Some Game")
	must(err)
	cfg, err := settings.NewServiceAt(filepath.Join(dir, "settings.json"))
	must(err)
	_, err = cfg.Update(func(s *settings.Settings) error { s.AccountSync = true; return nil })
	must(err)
	path := filepath.Join(dir, "library.json")
	lib, err := library.NewServiceAt(path)
	must(err)
	_, err = lib.AddCatalogGame(card.ID, card.Title, "")
	must(err)
	setTime := func(n int64) error {
		return lib.ApplySync([]library.SyncGame{{CanonicalGameID: card.ID, PlaytimeSeconds: n}})
	}
	must(setTime(100))

	var fetches, uploaded atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total := int64(0)
		if r.Method == http.MethodGet {
			switch fetches.Add(1) {
			case 2:
				// A session finishes after Snapshot and before the remote
				// total from the second computer reaches this installation.
				if err := setTime(115); err != nil {
					t.Error(err)
				}
				total = 180
			case 3:
				total = 180
			case 4:
				total = 195
			}
		} else {
			var body struct {
				Games []struct{ PlaytimeSeconds int64 }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Games) != 1 {
				t.Errorf("upload: games=%d, err=%v", len(body.Games), err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			uploaded.Store(body.Games[0].PlaytimeSeconds)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"settings": settings.PortableOf(cfg.GetSettings()), "settingsRevision": 1,
			"games": []map[string]any{{"igdbId": 42, "playtimeSeconds": total}},
		}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	open := func(lib *library.Service) *accountsync.Service {
		svc, err := accountsync.NewService(dir, server.URL, account.SessionAccess{Token: func() (string, error) { return "test", nil }}, syncSettings{cfg}, syncLibrary{svc: lib}, syncCatalog{cat}, syncMetadata{})
		must(err)
		return svc
	}
	svc := open(lib)
	must(svc.Sync(t.Context()))
	must(svc.Sync(t.Context()))
	reopened, err := library.NewServiceAt(path)
	must(err)
	if got := reopened.SyncSnapshot()[0].PlaytimeSeconds; got != 195 {
		t.Fatalf("stored %d seconds after merge, want 180 + 15", got)
	}
	svc = open(reopened)
	must(svc.Sync(t.Context()))
	must(svc.Sync(t.Context()))
	if uploaded.Load() != 115 || reopened.SyncSnapshot()[0].PlaytimeSeconds != 195 {
		t.Fatalf("device uploaded %d, library has %d, want device 115, total 195", uploaded.Load(), reopened.SyncSnapshot()[0].PlaytimeSeconds)
	}
}
