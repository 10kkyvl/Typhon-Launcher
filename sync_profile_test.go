package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/catalog"
	"typhon/internal/library"
	"typhon/internal/playlog"
	"typhon/internal/settings"
)

func TestSyncProfilesStaySeparateAcrossLoginAndRestart(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner := "A"
	var removals atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var req struct {
				Games []struct {
					IGDBID  int64
					Removed bool
				}
				Settings *settings.Portable
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			b := r.Header.Get("Authorization") == "Bearer B"
			for _, g := range req.Games {
				if g.Removed {
					removals.Add(1)
				}
				if (g.IGDBID == 1) == b {
					t.Errorf("foreign upload %d, removed=%v, B=%v", g.IGDBID, g.Removed, b)
				}
			}
			if b && req.Settings != nil && req.Settings.Theme != nil && *req.Settings.Theme == "light" {
				t.Error("A settings uploaded to B")
			}
		}
		data := "{}"
		if r.Method == http.MethodGet && r.Header.Get("Authorization") == "Bearer A" {
			data = `{"games":[{"igdbId":1,"playtimeSeconds":73}],"titles":{"1":"Only A"}}`
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	cat, err := catalog.NewServiceAt(dir)
	must(err)
	first, err := cat.EnsureByIGDB("1", "Only A")
	must(err)
	second, err := cat.EnsureByIGDB("2", "Only B")
	must(err)
	var lib *library.Service
	var cfg *settings.Service
	var svc *accountsync.Service
	open := func() {
		lib, err = library.NewServiceAt(filepath.Join(dir, "library.json"))
		must(err)
		cfg, err = settings.NewServiceAt(filepath.Join(dir, "settings.json"))
		must(err)
		log, err := playlog.NewServiceAt(filepath.Join(dir, "playlog.json"))
		must(err)
		svc, err = accountsync.NewService(dir, srv.URL, account.SessionAccess{Token: func() (string, error) { return owner, nil }}, syncSettings{cfg}, syncLibrary{svc: lib, log: log, unlocks: testProfileUnlocks(t, dir, &profileUnlocks{})}, syncCatalog{cat}, syncMetadata{})
		must(err)
		svc.SetAccountID(func(token string) string { return token })
	}
	open()
	_, err = lib.AddCatalogGame(first.ID, first.Title, "")
	must(err)
	must(lib.ApplySync([]library.SyncGame{{CanonicalGameID: first.ID, PlaytimeSeconds: 73, Favorite: true}}))
	_, err = cfg.Update(func(s *settings.Settings) error {
		s.AccountSync = true
		s.Theme = "light"
		s.UIScale = 1.15
		return nil
	})
	must(err)
	must(svc.Sync(t.Context()))
	before, err := os.ReadFile(filepath.Join(dir, "library.json"))
	must(err)
	// No credential may be committed when B's files cannot be decoded.
	other, err := accountsync.ProfileDir(dir, "B")
	must(err)
	must(os.MkdirAll(other, 0700))
	for _, name := range []string{"settings.json", "library.json"} {
		path := filepath.Join(other, name)
		must(os.WriteFile(path, []byte("{"), 0600))
		committed := false
		err = svc.SelectProfile("B", func() error { committed = true; return nil })
		if err == nil || committed || len(lib.GetGames()) != 1 || cfg.GetSettings().Theme != "light" {
			t.Fatalf("switch with corrupt %s: %v", name, err)
		}
		must(os.Remove(path))
	}
	refused := errors.New("credential write refused")
	if err := svc.SelectProfile("B", func() error { return refused }); !errors.Is(err, refused) || len(lib.GetGames()) != 1 || cfg.GetSettings().Theme != "light" {
		t.Fatalf("credential rollback: %v", err)
	}
	owner = "B"
	must(svc.Sync(t.Context()))
	if len(lib.GetGames()) != 0 || cfg.GetSettings().AccountSync || cfg.GetSettings().UIScale == 1.15 {
		t.Fatalf("B inherited A on login: %d cards, sync=%v, scale=%v", len(lib.GetGames()), cfg.GetSettings().AccountSync, cfg.GetSettings().UIScale)
	}
	_, err = lib.AddCatalogGame(second.ID, second.Title, "")
	must(err)
	_, err = cfg.Update(func(s *settings.Settings) error { s.AccountSync = true; s.UIScale = 0.9; return nil })
	must(err)
	must(svc.Sync(t.Context()))
	after, err := os.ReadFile(filepath.Join(dir, "library.json"))
	must(err)
	if string(before) != string(after) {
		t.Fatal("A's file changed while B was signed in")
	}
	for _, id := range []string{"A", "B", "A"} {
		owner = id
		open()
		must(svc.Sync(t.Context()))
		games := lib.GetGames()
		if len(games) != 1 || !cfg.GetSettings().AccountSync {
			t.Fatalf("%s lost data on restart", id)
		}
		if id == "A" && (games[0].ID == "" || games[0].CanonicalGameID != first.ID || games[0].PlaytimeSeconds != 73 || cfg.GetSettings().UIScale != 1.15) {
			t.Fatal("lost original A")
		}
		if id == "B" && (games[0].CanonicalGameID != second.ID || cfg.GetSettings().UIScale != 0.9) {
			t.Fatal("lost B")
		}
	}
	// A missing file is not an explicit deletion. Keep the old ledger
	// and restore A from the server without uploading a tombstone.
	must(os.Rename(filepath.Join(dir, "library.json"), filepath.Join(dir, "moved-library.json")))
	open()
	must(svc.Sync(t.Context()))
	if games := lib.GetGames(); len(games) != 1 || games[0].PlaytimeSeconds != 73 {
		t.Fatal("missing local file erased A")
	}
	if removals.Load() != 0 {
		t.Fatal("uploaded implicit deletions")
	}
	must(lib.RemoveSyncedGame(first.ID))
	must(svc.Sync(t.Context()))
	if removals.Load() != 1 || len(lib.GetGames()) != 0 {
		t.Fatal("explicit removal of last game lost")
	}
}

func TestSyncKeepOtherProfileDuringStartupTrim(t *testing.T) {
	cat, path := trimRig(t, "old", "guest", "unused")
	root := filepath.Dir(path)
	for dir, id := range map[string]string{root: "old", filepath.Join(root, "profiles", "guest"): "guest"} {
		lib, err := library.NewServiceAt(filepath.Join(dir, "library.json"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = lib.AddCatalogGame(id, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	active, err := library.NewServiceAt(filepath.Join(root, "profiles", "guest", "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	lists := []catalogReferences{{owner: "library", list: profileReferences(root, active)}}
	if err := trimCatalog(t.Context(), cat.Compact, lists); err != nil {
		t.Fatal(err)
	}
	wantRecords(t, cat, []string{"old", "guest"}, []string{"unused"})
}

func TestProfileSwitchKeepsPlayHistoryWithItsLibrary(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := func(owner string) string {
		path, err := accountsync.ProfileDir(root, owner)
		must(err)
		return path
	}
	first, second, guest := dir("A"), dir("B"), dir("")
	open := func(path string) syncLibrary {
		lib, err := library.NewServiceAt(filepath.Join(path, "library.json"))
		must(err)
		log, err := playlog.NewServiceAt(filepath.Join(path, "playlog.json"))
		must(err)
		return syncLibrary{svc: lib, log: log, unlocks: testProfileUnlocks(t, path, &profileUnlocks{})}
	}
	adapter := open(first)
	check := func(want int64) {
		t.Helper()
		stats, err := adapter.log.Stats("week")
		must(err)
		sessions, err := adapter.log.Sessions("week")
		must(err)
		count := 1
		if want == 0 {
			count = 0
		}
		if stats.TotalSeconds != want || stats.Sessions != count || sessions.Count != count || len(sessions.Sessions) != count || len(adapter.log.Since(time.Time{})) != count {
			t.Fatalf("want %d seconds and %d sessions, got %+v, %+v", want, count, stats, sessions)
		}
	}
	game, err := adapter.svc.AddCatalogGame("card", "Original", "")
	must(err)
	now := time.Now()
	adapter.log.Record(game.ID, now.Add(-time.Minute), now)
	must(adapter.svc.RemoveGame(game.ID))
	check(60)
	original, err := os.ReadFile(filepath.Join(first, "playlog.json"))
	must(err)

	accept := func() error { return nil }
	must(adapter.UseProfile(second, accept))
	check(0)
	adapter.log.Record(game.ID, now.Add(-2*time.Minute), now)
	check(120)
	refused := errors.New("credential refused")
	if err := adapter.UseProfile(first, func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("switch failure: %v", err)
	}
	check(120)
	must(adapter.UseProfile(guest, accept))
	check(0)
	adapter.log.Record("deleted", now.Add(-3*time.Minute), now)
	must(adapter.UseProfile(first, accept))
	check(60)
	if history := adapter.svc.GetHistoryGames(); len(history) != 1 || !history[0].Archived {
		t.Fatal("lost archived game")
	}
	after, err := os.ReadFile(filepath.Join(first, "playlog.json"))
	must(err)
	if string(after) != string(original) {
		t.Fatal("profile switch changed the original journal")
	}
	adapter = open(second)
	check(120)
	must(adapter.UseProfile(guest, accept))
	check(180)
	broken := dir("broken")
	must(os.MkdirAll(broken, 0700))
	path := filepath.Join(broken, "playlog.json")
	must(os.WriteFile(path, []byte("{"), 0600))
	committed := false
	if err := adapter.UseProfile(broken, func() error { committed = true; return nil }); err == nil || committed {
		t.Fatal("accepted profile with unreadable history")
	}
	check(180)
	data, err := os.ReadFile(path)
	must(err)
	if string(data) != "{" {
		t.Fatal("corrupt history was overwritten")
	}
}
