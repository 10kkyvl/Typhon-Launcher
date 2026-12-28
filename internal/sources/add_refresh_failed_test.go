package sources

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"typhon/internal/sources/feed"
	"typhon/internal/uierr"
)

type sentEvents struct {
	mu     sync.Mutex
	errors []SourceError
}

func recordSourceErrors(t *testing.T) *sentEvents {
	t.Helper()
	sent := &sentEvents{}
	original := emit
	emit = func(name string, data any) {
		if name != EventError {
			return
		}
		payload, ok := data.(SourceError)
		if !ok {
			t.Errorf("source:error payload = %T", data)
			return
		}
		sent.mu.Lock()
		defer sent.mu.Unlock()
		sent.errors = append(sent.errors, payload)
	}
	t.Cleanup(func() { emit = original })
	return sent
}

func (e *sentEvents) list() []SourceError {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.errors)
}

func TestAddSourceSaysByCodeThatItSavedASourceWhoseFirstRefreshFailed(t *testing.T) {
	sent := recordSourceErrors(t)
	s, cat, dir := testService(t)
	server := newFeedServer(t, feedBody(t, "Feed", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}}))
	server.fail(http.StatusInternalServerError)

	got, err := s.AddSource(server.url())
	if err == nil {
		t.Fatal("an add whose first refresh failed answered no error")
	}
	if code := uierr.Code(err); code != "sources.added_refresh_failed" {
		t.Fatalf("code = %q (%v), want sources.added_refresh_failed", code, err)
	}
	if codes := uierr.Codes(err); !slices.Contains(codes, "sources.feed_bad_status") {
		t.Fatalf("codes = %v, the refresh's own code is lost", codes)
	}
	var status *feed.StatusError
	if !errors.As(err, &status) || status.StatusCode != http.StatusInternalServerError {
		t.Fatalf("the refresh's cause is not reachable: %v", err)
	}

	reopened := mustServiceAt(t, dir, cat).ListSources()
	if len(reopened) != 1 || reopened[0].ID != got.ID || reopened[0].URL != server.url() || reopened[0].Health != HealthError {
		t.Fatalf("saved sources = %+v, want the added one (%s) with its failure", reopened, got.ID)
	}

	events := sent.list()
	if len(events) != 1 {
		t.Fatalf("source:error sent %d times, want once: %+v", len(events), events)
	}
	if !strings.HasPrefix(err.Error(), "typhon:sources.added_refresh_failed: [source:"+got.ID+"] ") {
		t.Fatalf("missing saved source identity in %v", err)
	}
	cause := errors.Unwrap(errors.Unwrap(err))
	if events[0].SourceID != got.ID || events[0].Scheduled || cause == nil || events[0].Message != cause.Error() {
		t.Fatalf("event = %+v, want the refresh's own failure for %s (%v)", events[0], got.ID, cause)
	}
}

func TestAddSourceRefusalsBeforeSavingKeepTheirCodes(t *testing.T) {
	sent := recordSourceErrors(t)
	s, _, _ := testService(t)
	server := newFeedServer(t, feedBody(t, "Feed", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}}))
	addSource(t, s, server.url())

	_, err := s.AddSource(server.url())
	if codes := uierr.Codes(err); !slices.Equal(codes, []string{"sources.source_exists"}) {
		t.Fatalf("duplicate: codes = %v (%v), want sources.source_exists alone", codes, err)
	}
	_, err = s.AddSource("ftp://example.com/feed.json")
	if codes := uierr.Codes(err); !slices.Equal(codes, []string{"sources.feed_bad_scheme"}) {
		t.Fatalf("bad scheme: codes = %v (%v), want sources.feed_bad_scheme alone", codes, err)
	}
	if got := len(s.ListSources()); got != 1 {
		t.Fatalf("sources = %d, want the first one only", got)
	}
	if events := sent.list(); len(events) != 0 {
		t.Fatalf("a refused add sent source:error: %+v", events)
	}
}

func TestAddSourceThatCannotBeSavedSaysNoRefreshFailed(t *testing.T) {
	dir := t.TempDir()
	s := mustServiceAt(t, dir, mustCatalog(t, t.TempDir()))
	server := newFeedServer(t, feedBody(t, "Feed", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}}))
	occupyDir(t, dir)

	_, err := s.AddSource(server.url())
	if err == nil {
		t.Fatal("expected the save failure")
	}
	if codes := uierr.Codes(err); slices.Contains(codes, "sources.added_refresh_failed") {
		t.Fatalf("an add that saved nothing says it saved the source: %v", err)
	}
}

func TestAddSourceRejectsUnsolicitedNotModified(t *testing.T) {
	s, cat, dir := testService(t)
	server := newFeedServer(t, feedBody(t, "Feed", previewEntries(t, "Lantern")...))
	server.fail(http.StatusNotModified)
	if _, err := s.TestSource(server.url()); uierr.Code(err) != "sources.feed_bad_status" {
		t.Errorf("preview without a body: %v", err)
	}
	src, err := s.AddSource(server.url())
	if uierr.Code(err) != codeAddedRefreshFailed || src.Health != HealthError || src.LastUpdatedAt != nil {
		t.Fatalf("first refresh without a body: %+v, %v", src, err)
	}
	server.fail(0)
	s = mustServiceAt(t, dir, cat)
	if summary, err := s.RefreshSource(src.ID); err != nil || summary.Entries != 1 {
		t.Fatalf("retry: %+v, %v", summary, err)
	}
}
