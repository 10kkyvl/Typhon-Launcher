package sources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typhon/internal/storage"
)

func TestSourceIdentitySurvivesRemovalButNotAChangeOfLocation(t *testing.T) {
	s, cat, dir := testService(t)
	server := newFeedServer(t, feedBody(t, "Feed", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}}))
	raw := server.url() + "/Private?token=SensitiveDetail"
	first := addSource(t, s, raw)
	if err := s.RemoveSource(first.ID); err != nil {
		t.Fatal(err)
	}
	s = mustServiceAt(t, dir, cat)
	other := addSource(t, s, strings.ToLower(raw))
	if other.ID == first.ID {
		t.Fatal("a different path or query inherited the old feed's identity")
	}
	if err := s.RemoveSource(other.ID); err != nil {
		t.Fatal(err)
	}

	again := addSource(t, s, "  "+raw+"  ")
	if again.ID != first.ID {
		t.Fatalf("source id changed from %s to %s", first.ID, again.ID)
	}
	if err := s.RemoveSource(again.ID); err != nil {
		t.Fatal(err)
	}
	index := fileBytes(t, filepath.Join(dir, "removed-source-ids.json"))
	if strings.Contains(index, "Private") || strings.Contains(index, "SensitiveDetail") || strings.Contains(index, server.url()) {
		t.Fatal("removed source locations must not be retained in the index")
	}
}

func TestSourceIdentityDoesNotReviveReleasesAfterInterruptedRemoval(t *testing.T) {
	s, cat, dir := testService(t)
	path := feedFile(t, "Local", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}})
	src := addSourceFile(t, s, path)
	leftover := fileBytes(t, s.store.releasesPath(src.ID))
	if err := s.RemoveSource(src.ID); err != nil {
		t.Fatal(err)
	}
	// The source list was committed but the old releases had not yet been unlinked.
	if err := os.WriteFile(s.store.releasesPath(src.ID), []byte(leftover), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again, err := s.AddSourceFile(path)
	if err == nil || again.ID != src.ID {
		t.Fatalf("unavailable re-add: %s, %v", again.ID, err)
	}
	restarted := mustServiceAt(t, dir, cat)
	if got := releasesOf(t, restarted, src.ID, "all"); len(got) != 0 {
		t.Fatal("revived removed releases")
	}
	if _, err := restarted.GetSource(src.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSourceIdentityKeepsUnreadableFilesAndLiveSources(t *testing.T) {
	s, _, src, dir := blockedService(t)
	index := filepath.Join(dir, "removed-source-ids.json")
	for _, invalid := range []string{"{", "null"} {
		if err := os.WriteFile(index, []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveSource(src.ID); err == nil {
			t.Fatal("removed despite an unreadable identity index")
		}
		if _, err := s.GetSource(src.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddSourceFile(filepath.Join(dir, "other")); err == nil {
			t.Fatal("added over a damaged index")
		}
		if got := fileBytes(t, index); got != invalid {
			t.Fatal("overwrote the damaged index")
		}
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveSource(src.ID); err != nil {
		t.Fatal(err)
	}
	p := s.store.releasesPath(src.ID)
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSource(src.URL); err == nil {
		t.Fatal("added over unreadable orphan releases")
	}
	if got := fileBytes(t, p); got != "{" {
		t.Fatal("overwrote unreadable releases")
	}
	if _, err := s.GetSource(src.ID); !errors.Is(err, errSourceNotFound) {
		t.Fatalf("source returned after refusal: %v", err)
	}
}

func TestSourceIdentityRejectsForeignRecordsAndUnsafeIDs(t *testing.T) {
	s, _, src, _ := blockedService(t)
	if err := s.RemoveSource(src.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.store.saveReleases(src.ID, []*Release{{SourceID: "another"}}); err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, s.store.releasesPath(src.ID))
	if _, err := s.AddSource(src.URL); err == nil {
		t.Fatal("unexpected success with foreign releases")
	}
	if got := fileBytes(t, s.store.releasesPath(src.ID)); got != before {
		t.Fatal("deleted another source's records")
	}
	bad := map[string]string{locationKey(TypeURL, src.URL): "../other"}
	if err := storage.Save(s.store.identitiesPath(), identityVersion, bad); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSource(src.URL); err == nil {
		t.Fatal("accepted a non-local ID")
	}
}
