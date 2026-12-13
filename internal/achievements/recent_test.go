package achievements

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

// readOnlyLookup knows titles and nothing else: resolving a game is the first
// step of a scan, so a call to Lookup fails the test.
type readOnlyLookup struct {
	t      *testing.T
	titles map[string]string
}

func (l readOnlyLookup) Lookup(id string) (GameRef, bool, error) {
	l.t.Errorf("Lookup(%q): reading the recent unlocks must not start a scan", id)
	return GameRef{}, false, errors.New("lookup refused")
}

func (l readOnlyLookup) Titles(ids []string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		if title, ok := l.titles[id]; ok {
			out[id] = title
		}
	}
	return out
}

type offlineSchema struct{ t *testing.T }

func (s offlineSchema) Schema(_ context.Context, appID, _ string) ([]SchemaItem, error) {
	s.t.Errorf("Schema(%q): reading the recent unlocks must not call the network", appID)
	return nil, ErrSchemaDown
}

// newReadOnlyService opens a service over a store holding games, with a
// lookup, a schema source and a scanner that each fail the test when used.
func newReadOnlyService(t *testing.T, games map[string]record, titles map[string]string) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	if games != nil {
		if err := storage.Save(filepath.Join(dir, storeFile), storeVersion, state{Games: games}); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := New(Config{
		ConfigDir: dir,
		Games:     readOnlyLookup{t: t, titles: titles},
		Schema:    offlineSchema{t: t},
		Language:  func() string { return "en" },
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.scanner = scanner{getenv: func(string) string { return "" }, ls: func(dir string) ([]fs.DirEntry, error) {
		t.Errorf("ls(%q): reading the recent unlocks must not scan", dir)
		return nil, errors.New("scan refused")
	}}
	svc.emit = func(ev Event) { t.Errorf("emitted %+v", ev) }
	return svc, filepath.Join(dir, storeFile)
}

type unlockRow struct {
	game, title, key, name, icon, at string
}

func stamp(sec int64) string { return at(sec).Format(time.RFC3339) }

func rowsOf(list []RecentUnlock) []unlockRow {
	out := make([]unlockRow, len(list))
	for i, u := range list {
		out[i] = unlockRow{u.GameID, u.Title, u.Key, u.Name, u.Icon, u.UnlockedAt.UTC().Format(time.RFC3339)}
	}
	return out
}

func TestRecentUnlocksAcrossGamesNewestFirst(t *testing.T) {
	games := map[string]record{
		"g1": {AppID: "620", Unlocked: map[string]time.Time{"ACH_A": at(1000), "ACH_B": at(3000), "UNDATED": {}},
			Schema: []SchemaItem{{Key: "ACH_A", Name: "Alpha", Icon: "https://cdn.example/a.jpg"}, {Key: "ACH_B", Name: "Beta", Hidden: true, Icon: "https://cdn.example/b.jpg"}}},
		// Scanned but never shown: its list of names was never fetched.
		"no-schema": {AppID: "70", Unlocked: map[string]time.Time{"WIN": at(2000)}},
		// Removed from the library: the library's archive still knows its title.
		"removed": {AppID: "80", Unlocked: map[string]time.Time{"END": at(4000)}, Schema: []SchemaItem{{Key: "END", Name: "The End"}}},
		// Neither in the library nor in its archive.
		"unknown": {AppID: "90", Unlocked: map[string]time.Time{"X": at(500)}},
		"nothing": {AppID: "100", Unlocked: map[string]time.Time{}},
	}
	titles := map[string]string{"g1": "Portal 2", "no-schema": "Quiet Game", "removed": "Old Game"}
	svc, _ := newReadOnlyService(t, games, titles)

	got, err := svc.RecentUnlocks(8)
	if err != nil {
		t.Fatal(err)
	}
	want := []unlockRow{
		{"removed", "Old Game", "END", "The End", "", stamp(4000)},
		{"g1", "Portal 2", "ACH_B", "Beta", "https://cdn.example/b.jpg", stamp(3000)},
		{"no-schema", "Quiet Game", "WIN", "", "", stamp(2000)},
		{"g1", "Portal 2", "ACH_A", "Alpha", "https://cdn.example/a.jpg", stamp(1000)},
		{"unknown", "", "X", "", "", stamp(500)},
	}
	if fmt.Sprint(rowsOf(got)) != fmt.Sprint(want) {
		t.Fatalf("got\n%v\nwant\n%v", rowsOf(got), want)
	}
}

func TestRecentUnlocksLimitIsBounded(t *testing.T) {
	unlocked := map[string]time.Time{}
	for i := range recentMax + 10 {
		unlocked[fmt.Sprintf("K%03d", i)] = at(int64(1000 + i))
	}
	svc, _ := newReadOnlyService(t, map[string]record{"g1": {AppID: "620", Unlocked: unlocked}}, nil)
	cases := []struct {
		limit, want int
		newest      string
	}{{2, 2, "K059"}, {1, 1, "K059"}, {0, 1, "K059"}, {-3, 1, "K059"}, {recentMax, recentMax, "K059"}, {recentMax + 1, recentMax, "K059"}, {1 << 30, recentMax, "K059"}}
	for _, tc := range cases {
		got, err := svc.RecentUnlocks(tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want || len(got) == 0 || got[0].Key != tc.newest {
			t.Fatalf("limit %d: %d rows %+v; want %d from %s", tc.limit, len(got), got, tc.want, tc.newest)
		}
	}
}

func TestRecentUnlocksEmpty(t *testing.T) {
	svc, path := newReadOnlyService(t, nil, nil)
	got, err := svc.RecentUnlocks(8)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want an empty list", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reading an empty store created the file: %v", err)
	}
}

func TestRecentUnlocksNeverWrite(t *testing.T) {
	svc, path := newReadOnlyService(t, map[string]record{"g1": {AppID: "620", Unlocked: map[string]time.Time{"A": at(1000)}}}, nil)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecentUnlocks(8); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("reading the recent unlocks changed the store")
	}
}

func TestRecentUnlocksOfAnUnreadableStoreIsAnError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, storeFile)
	garbage := []byte("{not json")
	if err := os.WriteFile(path, garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	svc, err := New(Config{ConfigDir: dir, Games: readOnlyLookup{t: t}, Schema: offlineSchema{t: t}, Language: func() string { return "en" }})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.RecentUnlocks(8)
	if uierr.Code(err) != codeStoreBroken {
		t.Fatalf("got %v, err %v; want %s", got, err, codeStoreBroken)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, garbage) {
		t.Fatal("the unreadable store was rewritten")
	}
}

// Titles come from the library, which takes its own lock: they are asked
// after the store's lock is released, so a title source that reads the store
// does not hang.
func TestRecentUnlocksAskTitlesOutsideTheLock(t *testing.T) {
	dir := t.TempDir()
	if err := storage.Save(filepath.Join(dir, storeFile), storeVersion, state{Games: map[string]record{"g1": {AppID: "620", Unlocked: map[string]time.Time{"A": at(1000)}}}}); err != nil {
		t.Fatal(err)
	}
	lookup := &reentrantLookup{}
	svc, err := New(Config{ConfigDir: dir, Games: lookup, Schema: offlineSchema{t: t}, Language: func() string { return "en" }})
	if err != nil {
		t.Fatal(err)
	}
	lookup.svc = svc
	done := make(chan []RecentUnlock, 1)
	go func() {
		got, err := svc.RecentUnlocks(8)
		if err != nil {
			t.Error(err)
		}
		done <- got
	}()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Title != "Portal 2" {
			t.Fatalf("got %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RecentUnlocks held the store's lock while asking for titles")
	}
}

type reentrantLookup struct{ svc *Service }

func (l *reentrantLookup) Lookup(string) (GameRef, bool, error) { return GameRef{}, false, nil }

func (l *reentrantLookup) Titles(ids []string) map[string]string {
	if err := l.svc.readOnly(); err != nil {
		return nil
	}
	return map[string]string{"g1": "Portal 2"}
}

func TestRecentUnlocksWhileAScanRuns(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.writeProgress(t, `{"ACH_A":{"earned":true,"earned_time":1700000000}}`)
	if _, err := h.svc.Scan(ctx, "g1"); err != nil {
		t.Fatal(err)
	}
	h.writeProgress(t, `{"ACH_A":{"earned":true,"earned_time":1700000000},"ACH_B":{"earned":true,"earned_time":1700000100}}`)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 20 {
			if _, err := h.svc.Rescan(ctx, "g1"); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			if _, err := h.svc.RecentUnlocks(8); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
	got, err := h.svc.RecentUnlocks(8)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Key != "ACH_B" || got[0].Name != "Beta" || got[1].Key != "ACH_A" {
		t.Fatalf("got %+v", got)
	}
}
