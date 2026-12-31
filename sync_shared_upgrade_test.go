package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/catalog"
	"typhon/internal/library"
	"typhon/internal/playlog"
	"typhon/internal/settings"
	"typhon/internal/storage"
)

// In 2.0.0 both accounts could sync from one local library. The ledger can
// even contain games the server skipped. Only the account's snapshot
// establishes which cards belong in a new, private library.
func TestSharedLibraryUpgradeKeepsGuestAndRestoresOnlyConfirmedGames(t *testing.T) {
	root := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte { t.Helper(); b, err := os.ReadFile(path); check(err); return b }
	cat, err := catalog.NewServiceAt(root)
	check(err)
	shared, err := cat.EnsureByIGDB("90", "Local only")
	check(err)
	legacy, err := library.NewServiceIn(root)
	check(err)
	card, err := legacy.AddCatalogGame(shared.ID, shared.Title, "")
	check(err)
	check(legacy.ApplySync([]library.SyncGame{{CanonicalGameID: shared.ID, PlaytimeSeconds: 700}}))
	_, err = legacy.SetFavorite(card.ID, true)
	check(err)
	saved := map[string][]byte{}
	for _, id := range []string{"A", "B"} {
		path := filepath.Join(root, fmt.Sprintf("sync-%x.json", sha256.Sum256([]byte(id))))
		check(storage.Save(path, 1, map[string]any{"owner": id, "deviceId": "old-" + id, "games": map[string]any{"90": map[string]int{"baseline": 700}}}))
		saved[path] = read(path)
	}
	path := filepath.Join(root, "library.json")
	saved[path] = read(path)
	var offline atomic.Bool
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		id := map[string]int{"Bearer A": 1, "Bearer B": 2}[r.Header.Get("Authorization")]
		if id == 0 {
			t.Error("request from guest or unknown account")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if offline.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		body := "{}"
		if r.Method == http.MethodGet {
			body = fmt.Sprintf(`{"games":[{"igdbId":%d,"playtimeSeconds":42},{"igdbId":80,"removed":true}],"titles":{"%d":"My game","80":"Removed"}}`, id, id)
		} else if r.Method == http.MethodPut {
			var req struct {
				DeviceID string
				Games    []struct {
					IGDBID  int
					Removed bool
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			if req.DeviceID == "old-A" || req.DeviceID == "old-B" {
				t.Error("used shared device counters")
			}
			for _, g := range req.Games {
				if g.IGDBID != id || g.Removed {
					t.Errorf("foreign upload or inferred deletion: %+v", g)
				}
			}
		} else {
			t.Errorf("unexpected request %s", r.Method)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	var owner string
	var lib *library.Service
	var cfg *settings.Service
	var svc *accountsync.Service
	open := func(id string) {
		owner = id
		dir, e := accountsync.ProfileDir(root, id)
		check(e)
		lib, e = library.NewServiceIn(dir)
		check(e)
		cfg, e = settings.NewServiceAt(filepath.Join(dir, "settings.json"))
		check(e)
		log, e := playlog.NewServiceAt(filepath.Join(dir, "playlog.json"))
		check(e)
		svc, e = accountsync.NewService(root, srv.URL, account.SessionAccess{Token: func() (string, error) { return owner, nil }}, syncSettings{cfg}, syncLibrary{svc: lib, log: log, unlocks: testProfileUnlocks(t, dir, &profileUnlocks{})}, syncCatalog{cat}, syncMetadata{})
		check(e)
		svc.SetAccountID(func(token string) string { return token })
	}
	selectUser := func(id string) { check(svc.SelectProfile(id, func() error { owner = id; return nil })) }
	guest := func() {
		t.Helper()
		games := lib.GetGames()
		if len(games) != 1 || games[0].ID != card.ID || games[0].PlaytimeSeconds != 700 || !games[0].Favorite {
			t.Fatalf("guest lost the shared library or its metadata (%d cards)", len(games))
		}
	}
	personal := func(id string) {
		t.Helper()
		games := lib.GetGames()
		want := map[string]string{"A": "1", "B": "2"}[id]
		if len(games) != 1 || cat.IGDBIDOf(games[0].CanonicalGameID) != want || games[0].PlaytimeSeconds != 42 || games[0].Favorite {
			t.Fatalf("%s got the wrong library (%d cards)", id, len(games))
		}
	}
	// The first launch after an upgrade can already be signed in.
	open("B")
	selectUser("")
	guest()
	for _, id := range []string{"A", "B"} {
		selectUser(id)
		before := requests.Load()
		check(svc.Sync(t.Context()))
		if cfg.GetSettings().AccountSync || requests.Load() != before || len(lib.GetGames()) != 0 {
			t.Fatalf("%s inherited data or consent", id)
		}
		_, err := cfg.Update(func(s *settings.Settings) error { s.AccountSync = true; return nil })
		check(err)
		offline.Store(true)
		if err := svc.Sync(t.Context()); err == nil || len(lib.GetGames()) != 0 {
			t.Fatalf("offline result for %s: %v", id, err)
		}
		offline.Store(false)
		check(svc.Sync(t.Context()))
		personal(id)
		selectUser("")
		guest()
	}
	for _, id := range []string{"B", "A"} {
		open(id)
		personal(id)
	}
	selectUser("new")
	if len(lib.GetGames()) != 0 {
		t.Fatal("new account inherited cards")
	}
	open("")
	guest()
	for path, want := range saved {
		if !bytes.Equal(read(path), want) {
			t.Fatalf("modified legacy file %s", path)
		}
	}
}
