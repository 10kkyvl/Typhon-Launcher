package sources

import (
	"strings"
	"testing"

	"typhon/internal/catalog"
	"typhon/internal/titles"
)

func TestRefreshReusesOnlyUnchangedTitlesAcrossRestarts(t *testing.T) {
	s, cat, dir := testService(t)
	cat.SetRemoteCatalog(&cachingTestRemote{})
	body := manyEntries(t, 80, true)
	server := newFeedServer(t, body)
	src := addSource(t, s, server.url())

	// A restarted service still has to probe the server's matching rules.
	s = mustServiceAt(t, dir, cat)
	calls := &titleCalls{}
	s.newMemo = calls.memo
	server.set(body, `"new-etag"`)
	first, err := s.RefreshSource(src.ID)
	if err != nil || first.NotModified || first.Entries != 80 {
		t.Fatalf("resend: %+v, %v", first, err)
	}
	if p, n := calls.take(); p > 2 || n > 2 {
		t.Errorf("resend after restart parsed %d titles and built %d spellings, want at most one probe", p, n)
	}

	changed := strings.ReplaceAll(body, "Game Number 12", "New Name Twelve")
	server.set(changed, `"new-name"`)
	next, err := s.RefreshSource(src.ID)
	if err != nil || next.Updated != 1 {
		t.Fatalf("rename: %+v, %v", next, err)
	}
	if p, n := calls.take(); p == 0 || n == 0 || p > 2 || n > 2 {
		t.Errorf("one changed title and hint: parsed %d, spellings %d", p, n)
	}
	if got := s.releases[src.ID][12]; got.Title != "New Name Twelve" || got.RemoteMatch == nil || !strings.Contains(got.RemoteMatch.Key, "New Name Twelve") {
		t.Fatalf("wrong row after rename: %+v", got)
	}
	if last, err := s.RefreshSource(src.ID); err != nil || !last.NotModified {
		t.Fatalf("304: %+v, %v", last, err)
	}
	if p, n := calls.take(); p != 0 || n != 0 {
		t.Errorf("304 parsed %d titles and built %d spellings, want neither", p, n)
	}
	requireMemoryMatchesDisk(t, s, src.ID)
}

func TestRefreshRechecksDictionaryAndSavedMatchKey(t *testing.T) {
	s, cat, dir := testService(t)
	cat.SetRemoteCatalog(&cachingTestRemote{games: map[string]catalog.Game{}})
	server := newFeedServer(t, feedBody(t, "Titles", feedEntry{Title: "Alpha Zorb", URIs: []string{magnetOf("aa")}}))
	src := addSource(t, s, server.url())
	before := titles.Active()
	t.Cleanup(func() { titles.SetActive(before) })
	dict, err := titles.NewDict(titles.Spec{Version: titles.DictVersion, EditionPhrases: []string{"Zorb"}})
	if err != nil {
		t.Fatal(err)
	}
	titles.SetActive(dict)
	s = mustServiceAt(t, dir, cat)
	if _, err := s.RefreshSource(src.ID); err != nil {
		t.Fatal(err)
	}
	row := s.releases[src.ID][0]
	if row.Title != "Alpha" || row.Edition != "Zorb" {
		t.Fatalf("dictionary ignored: %+v", row)
	}
	key := row.RemoteMatch.Key
	disk, err := s.store.loadReleases(src.ID)
	if err != nil {
		t.Fatal(err)
	}
	disk[0].RemoteMatch.Key = "Unrelated|0"
	if err := s.store.saveReleases(src.ID, disk); err != nil {
		t.Fatal(err)
	}
	s = mustServiceAt(t, dir, cat)
	if _, err := s.RefreshSource(src.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.releases[src.ID][0].RemoteMatch.Key; got != key {
		t.Fatalf("used stale query key %q, want %q", got, key)
	}
}

func TestOneStaleKeyDoesNotDisableReuseForTheWholeFeed(t *testing.T) {
	for _, ignore := range []bool{true, false} {
		s, cat, _ := testService(t)
		cat.SetRemoteCatalog(&cachingTestRemote{})
		body := manyEntries(t, 600, false)
		server := newFeedServer(t, body)
		src := addSource(t, s, server.url())
		id := s.releases[src.ID][0].ID
		if ignore {
			if err := s.IgnoreRelease(id, true); err != nil {
				t.Fatal(err)
			}
		}
		// Sharing another row's cached answer does not renew the old key.
		body = strings.Replace(body, "Game Number 0 v1.0", "Game Number 1 v1.0", 1)
		server.set(body, `"renamed"`)
		if _, err := s.RefreshSource(src.ID); err != nil {
			t.Fatal(err)
		}
		calls := &titleCalls{}
		s.newMemo = calls.memo
		server.set(body, `"resent"`)
		if _, err := s.RefreshSource(src.ID); err != nil {
			t.Fatal(err)
		}
		if p, n := calls.take(); p > 256 || n > 256 || ignore && (p > 1 || n > 1) {
			t.Errorf("ignored=%t, one stale key forced %d parses and %d spellings", ignore, p, n)
		}
		if got, ok := s.FindRelease(id); !ok || got.Ignored != ignore || got.RawTitle != "Game Number 1 v1.0" {
			t.Fatalf("wrong renamed row: %+v", got)
		}
	}
}
