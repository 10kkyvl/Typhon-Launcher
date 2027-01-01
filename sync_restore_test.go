package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/catalog"
	"typhon/internal/library"
	"typhon/internal/settings"
)

type unavailableSyncTitles struct{ calls atomic.Int32 }

func (m *unavailableSyncTitles) Title(context.Context, string) (string, error) {
	m.calls.Add(1)
	return "", errors.New("offline metadata")
}

func TestSyncRestoresCatalogBatchOnEmptyDevice(t *testing.T) {
	const count = 1201
	titles := map[int]string{}
	games := make([]map[string]any, 0, count+1)
	for i := 1; i <= count; i++ {
		titles[i] = fmt.Sprintf("Game %d", i)
		games = append(games, map[string]any{"igdbId": i, "owned": true, "playtimeSeconds": i})
	}
	games = append(games, map[string]any{"igdbId": count + 1, "removed": true, "removedAt": time.Now().UTC()})
	titles[count+1] = "Deleted"
	var puts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = map[string]any{}
		if r.Method == http.MethodGet {
			response := map[string]any{"games": games}
			if r.URL.Query().Get("titles") == "1" {
				response["titles"] = titles
			}
			out = response
		} else {
			puts.Add(1)
			var body struct{ Games []json.RawMessage }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if len(body.Games) != 0 {
				t.Errorf("echoed %d downloaded games", len(body.Games))
			}
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	for _, blocked := range []string{"", "catalog.json", "library.json"} {
		t.Run("blocked-"+blocked, func(t *testing.T) {
			dir := t.TempDir()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := settings.NewServiceAt(filepath.Join(dir, "settings.json"))
			check(err)
			_, err = cfg.Update(func(s *settings.Settings) error { s.AccountSync = true; return nil })
			check(err)
			cat, err := catalog.NewServiceAt(dir)
			check(err)
			path := filepath.Join(dir, "library.json")
			lib, err := library.NewServiceAt(path)
			check(err)
			lib.SetCanonicalIdentity(cat.SameGame)
			meta := &unavailableSyncTitles{}
			svc, err := accountsync.NewService(dir, srv.URL, account.SessionAccess{Token: func() (string, error) { return "local", nil }}, syncSettings{cfg}, syncLibrary{svc: lib}, syncCatalog{cat}, meta)
			check(err)
			if blocked != "" {
				p := filepath.Join(dir, blocked)
				check(os.Mkdir(p, 0700))
				before := puts.Load()
				if err := svc.Sync(t.Context()); err == nil || len(lib.SyncSnapshot()) != 0 || before != puts.Load() {
					t.Fatalf("failed save leaked a card or sent PUT: %v", err)
				}
				if _, ok := cat.GameByIGDB("1"); blocked == "catalog.json" && ok {
					t.Fatal("failed catalog write leaked a game")
				}
				check(os.Remove(p))
			}
			check(svc.Sync(t.Context()))
			reopened, err := library.NewServiceAt(path)
			check(err)
			reloaded, err := catalog.NewServiceAt(dir)
			check(err)
			all := reopened.GetGames()
			if len(all) != count || meta.calls.Load() != 0 {
				t.Fatalf("restored %d/%d, individual metadata requests %d", len(all), count, meta.calls.Load())
			}
			seen := map[string]bool{}
			for _, g := range all {
				id := reloaded.IGDBIDOf(g.CanonicalGameID)
				if seen[id] || id != strconv.FormatInt(g.PlaytimeSeconds, 10) || g.Title != "Game "+id || g.Owned || !g.Uninstalled {
					t.Fatalf("wrong restored card %q (%s)", g.Title, id)
				}
				seen[id] = true
			}
		})
	}
}
