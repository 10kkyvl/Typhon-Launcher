package sources

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefreshRebuildsMissingReleasesAfterRestart(t *testing.T) {
	s, cat, dir := testService(t)
	server := newFeedServer(t, feedBody(t, "Feed", previewEntries(t, "Lantern")...))
	src := addSource(t, s, server.url())
	if err := os.Remove(newStore(dir).releasesPath(src.ID)); err != nil {
		t.Fatal(err)
	}

	s = mustServiceAt(t, dir, cat)
	summary, err := s.RefreshSource(src.ID)
	if err != nil {
		t.Fatal(err)
	}
	rows := releasesOf(t, mustServiceAt(t, dir, cat), src.ID, "all")
	if summary.NotModified || len(rows) != 1 || rows[0].Release.RawTitle != "Lantern" {
		t.Fatalf("refresh left %d releases on disk, not modified = %t", len(rows), summary.NotModified)
	}
}

func TestRefreshDiscardsValidatorsFromReplacedFeed(t *testing.T) {
	s, cat, dir := testService(t)
	original := feedBody(t, "Original", previewEntries(t, "Lantern", "Moon")...)
	replacement := feedBody(t, "Replacement", previewEntries(t, "Lantern")...)
	const modified = "Mon, 01 Jan 2024 00:00:00 GMT"
	var temporary atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := replacement
		if !temporary.Load() {
			body = original
			w.Header().Set("ETag", `"original"`)
			w.Header().Set("Last-Modified", modified)
			if r.Header.Get("If-None-Match") == `"original"` || r.Header.Get("If-Modified-Since") == modified {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	src := addSource(t, s, server.URL)
	temporary.Store(true)
	if summary, err := s.RefreshSource(src.ID); err != nil || summary.Removed != 1 {
		t.Fatalf("replacement: %+v, %v", summary, err)
	}
	temporary.Store(false)
	s = mustServiceAt(t, dir, cat)
	if summary, err := s.RefreshSource(src.ID); err != nil || summary.Restored != 1 {
		t.Fatalf("original feed did not return: %+v, %v", summary, err)
	}
	if summary, err := s.RefreshSource(src.ID); err != nil || !summary.NotModified {
		t.Fatalf("unchanged original: %+v, %v", summary, err)
	}
}

func TestRefreshIgnoresDuplicatePreview(t *testing.T) {
	s, _, _ := testService(t)
	server := newFeedServer(t, feedBody(t, "Original", previewEntries(t, "Lantern")...))
	src := addSource(t, s, server.url())
	if preview, err := s.TestSource(server.url()); err != nil || !preview.Duplicate {
		t.Fatalf("duplicate preview: %+v, %v", preview, err)
	}
	server.set(feedBody(t, "Updated", previewEntries(t, "Lantern", "Moon")...), `"v2"`)
	if summary, err := s.RefreshSource(src.ID); err != nil || summary.Added != 1 {
		t.Fatalf("refresh after duplicate preview: %+v, %v", summary, err)
	}
}

func TestLatePreviewCannotReplaceReaddedFeed(t *testing.T) {
	for _, timing := range []string{"after removal", "before add", "after add"} {
		t.Run(timing, func(t *testing.T) {
			s, cat, dir := testService(t)
			old := feedBody(t, "Old", previewEntries(t, "Lantern")...)
			current := feedBody(t, "Current", previewEntries(t, "Lantern", "Moon")...)
			waiting, resume := make(chan struct{}), make(chan struct{})
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := old
				switch requests.Add(1) {
				case 1:
				case 2:
					close(waiting)
					select {
					case <-resume:
					case <-r.Context().Done():
						return
					}
				default:
					body = current
					w.Header().Set("ETag", `"current"`)
					if r.Header.Get("If-None-Match") == `"current"` {
						w.WriteHeader(http.StatusNotModified)
						return
					}
				}
				if _, err := w.Write([]byte(body)); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			id := addSource(t, s, server.URL).ID
			done := make(chan error, 1)
			go func() {
				_, err := s.TestSource(server.URL)
				done <- err
			}()
			select {
			case <-waiting:
			case <-time.After(5 * time.Second):
				t.Fatal("preview request did not arrive")
			}
			if err := s.RemoveSource(id); err != nil {
				t.Fatal(err)
			}
			if timing != "after removal" {
				preview, err := s.TestSource(server.URL)
				if err != nil || preview.Entries != 2 {
					t.Fatalf("new preview: %+v, %v", preview, err)
				}
			}
			finishOldPreview := func() {
				t.Helper()
				release()
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			if timing != "after add" {
				finishOldPreview()
			}
			src := addSource(t, s, server.URL)
			if src.ID != id || src.Entries != 2 {
				t.Fatalf("re-added source: %+v", src)
			}
			if timing == "after add" {
				finishOldPreview()
			}
			summary, err := s.RefreshSource(id)
			if err != nil {
				t.Fatal(err)
			}
			details, err := mustServiceAt(t, dir, cat).GetSourceDetails(id)
			if err != nil {
				t.Fatal(err)
			}
			if !summary.NotModified || details.Available != 2 || details.Source.Name != "Current" {
				t.Fatalf("after late preview: source %q, available %d, not modified = %t", details.Source.Name, details.Available, summary.NotModified)
			}
		})
	}
}

func TestPreviewAndAddKeepCaseSensitiveURLsSeparate(t *testing.T) {
	for _, pair := range [][2]string{{"/Feed", "/feed"}, {"/feed?list=A", "/feed?list=a"}} {
		t.Run(pair[0], func(t *testing.T) {
			s, cat, dir := testService(t)
			first := feedBody(t, "First", previewEntries(t, "Lantern")...)
			second := feedBody(t, "Second", previewEntries(t, "Moon")...)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := first
				if r.URL.RequestURI() == pair[1] {
					body = second
				}
				if _, err := w.Write([]byte(body)); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			a, b := server.URL+pair[0], server.URL+pair[1]
			if _, err := s.TestSource(a); err != nil {
				t.Fatal(err)
			}
			src := addSource(t, s, b)
			rows := releasesOf(t, mustServiceAt(t, dir, cat), src.ID, "all")
			if len(rows) != 1 || rows[0].Release.RawTitle != "Moon" {
				t.Fatalf("second URL saved the wrong feed: %q", src.Name)
			}
			if preview, err := s.TestSource(a); err != nil || preview.Duplicate {
				t.Fatalf("first URL marked duplicate: %+v, %v", preview, err)
			}
			if other := addSource(t, s, a); other.ID == src.ID || other.Name != "First" {
				t.Fatalf("first URL lost its identity: %+v", other)
			}
		})
	}
}
