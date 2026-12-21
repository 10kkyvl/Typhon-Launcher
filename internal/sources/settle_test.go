package sources

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"typhon/internal/catalog"
)

func TestPublishedReleasesStayStableAcrossManualEdits(t *testing.T) {
	s, cat, dir := testService(t)
	game, err := cat.AddGame(catalog.Game{Title: "My Choice"})
	if err != nil {
		t.Fatal(err)
	}
	a := feedEntry{Title: "Old Entry", URIs: []string{magnetOf("a")}}
	b := feedEntry{Title: "Fresh Entry", URIs: []string{magnetOf("b")}}
	server := newFeedServer(t, feedBody(t, "Feed", a))
	src := addSource(t, s, server.url())
	server.set(feedBody(t, "Feed", a, b), "\"v2\"")
	if _, err := s.RefreshSource(src.ID); err != nil {
		t.Fatal(err)
	}
	first := s.releases[src.ID]
	if len(first) != 2 || !first[1].New {
		t.Fatalf("expected an unread second release: %v", first)
	}
	id := first[1].ID
	if err := s.AcknowledgeNew(src.ID); err != nil {
		t.Fatal(err)
	}
	read := s.releases[src.ID]
	if err := s.ConfirmMatch(id, game.ID); err != nil {
		t.Fatal(err)
	}
	matched := s.releases[src.ID]
	if err := s.IgnoreRelease(id, true); err != nil {
		t.Fatal(err)
	}

	if !first[1].New || first[1].Locked || first[1].Ignored {
		t.Error("acknowledgement changed an earlier snapshot")
	}
	if read[1].New || read[1].Locked || read[1].Ignored {
		t.Error("manual match changed an earlier snapshot")
	}
	if !matched[1].Locked || matched[1].Ignored {
		t.Error("ignore changed an earlier snapshot")
	}
	for _, service := range []*Service{s, mustServiceAt(t, dir, cat)} {
		r, ok := service.FindRelease(id)
		if !ok || r.New || !r.Ignored || !r.Locked || r.CanonicalGameID == nil || *r.CanonicalGameID != game.ID {
			t.Fatalf("edits were not saved together: %v", r)
		}
	}
}

func TestRefreshReconcilesEditsMadeFromProgress(t *testing.T) {
	for _, phase := range []string{stageApply, stageSave} {
		t.Run(phase, func(t *testing.T) {
			s, cat, dir := testService(t)
			game, err := cat.AddGame(catalog.Game{Title: "My Choice"})
			if err != nil {
				t.Fatal(err)
			}
			a := feedEntry{Title: "Older", URIs: []string{magnetOf("a")}}
			b := feedEntry{Title: "Second", URIs: []string{magnetOf("b")}}
			c := feedEntry{Title: "Third", URIs: []string{magnetOf("c")}}
			server := newFeedServer(t, feedBody(t, "Feed", a))
			src := addSource(t, s, server.url())
			server.set(feedBody(t, "Feed", a, b, c), "\"v2\"")
			if _, err := s.RefreshSource(src.ID); err != nil {
				t.Fatal(err)
			}
			rows := s.releases[src.ID]
			if len(rows) != 3 || !rows[2].New {
				t.Fatal("missing unread releases")
			}
			attempts := server.count()
			server.set(feedBody(t, "Latest", a, b, c, feedEntry{Title: "Added", URIs: []string{magnetOf("d")}}), "\"v3\"")
			var starts, finishes int
			s.events = func(name string, data any) {
				p, ok := data.(RefreshProgress)
				if !ok || name != EventProgress || p.Stage != phase {
					return
				}
				if !s.mu.TryLock() {
					t.Errorf("%s callback ran under sources lock", phase)
					return
				}
				s.mu.Unlock()
				if p.Done != 0 {
					finishes++
					return
				}
				starts++
				if starts > 1 {
					t.Fatal("refresh repeated user progress")
				}
				if err := s.ConfirmMatch(rows[0].ID, game.ID); err != nil {
					t.Fatal(err)
				}
				if err := s.IgnoreRelease(rows[1].ID, true); err != nil {
					t.Fatal(err)
				}
				if err := s.AcknowledgeNew(src.ID); err != nil {
					t.Fatal(err)
				}
				if err := s.SetSourceEnabled(src.ID, false); err != nil {
					t.Fatal(err)
				}
			}
			summary, err := s.RefreshSource(src.ID)
			if err != nil {
				t.Fatal(err)
			}
			if server.count() != attempts+1 || starts != 1 || finishes != 1 || summary.Added != 1 || summary.Entries != 4 || summary.New != 1 {
				t.Fatalf("requests=%d start=%d finish=%d summary=%+v", server.count()-attempts, starts, finishes, summary)
			}
			for _, service := range []*Service{s, mustServiceAt(t, dir, cat)} {
				list := service.releases[src.ID]
				if len(list) != 4 || !list[0].Locked || list[0].CanonicalGameID == nil || *list[0].CanonicalGameID != game.ID || !list[1].Ignored || list[2].New || !list[3].New {
					t.Fatalf("lost a manual edit or the new release: %v", list)
				}
				source, err := service.GetSource(src.ID)
				if err != nil || source.Name != "Latest" || source.Enabled || source.Status != StatusDisabled || source.Entries != 4 || source.Matched != summary.Matched {
					t.Fatalf("source=%+v, err=%v", source, err)
				}
			}
		})
	}
}

func TestRefreshCancelledBeforeSaveLeavesOldReleases(t *testing.T) {
	s, server, src, _ := blockedService(t)
	before := s.releases[src.ID]
	server.set(feedBody(t, "Latest", feedEntry{Title: "New Name", URIs: []string{magnetOf("d")}}), "\"v2\"")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.events = func(name string, data any) {
		if p, ok := data.(RefreshProgress); ok && name == EventProgress && p.Stage == stageSave && p.Done == 0 {
			cancel()
		}
	}
	if _, err := s.refresh(ctx, src.ID, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel before saving: %v", err)
	}
	disk, err := s.store.loadReleases(src.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]*Release{disk, s.releases[src.ID]} {
		if len(list) != len(before) || !sameRelease(list[0], before[0]) {
			t.Fatalf("cancelled refresh changed releases: %v", list)
		}
	}
}

func TestRefreshWithoutCatalogStoresUnmatchedReleases(t *testing.T) {
	dir := t.TempDir()
	s := mustServiceAt(t, dir, nil)
	server := newFeedServer(t, feedBody(t, "Feed", feedEntry{Title: "Game A", URIs: []string{magnetOf("a")}}))
	src := addSource(t, s, server.url())
	for _, service := range []*Service{s, mustServiceAt(t, dir, nil)} {
		current, err := service.GetSource(src.ID)
		if err != nil || current.Entries != 1 || current.Unmatched != 1 || current.Matched != 0 {
			t.Fatalf("no catalog: %+v, %v", current, err)
		}
	}
}

func TestRefreshCommitLetsReadersThroughBeforeQueuedEdits(t *testing.T) {
	s, _, src, dir := blockedService(t)
	id := s.releases[src.ID][0].ID
	synctest.Test(t, func(t *testing.T) {
		s.mu.Lock()
		s.committing = make(chan struct{})
		s.mu.Unlock()
		done := make(chan error, 2)
		go func() { done <- s.SetSourceEnabled(src.ID, false) }()
		go func() { done <- s.IgnoreRelease(id, true) }()
		synctest.Wait()
		if len(done) > 0 {
			t.Error("an edit bypassed the pending writes")
		}
		r, ok := s.FindRelease(id)
		current, err := s.GetSource(src.ID)
		if err != nil || !ok || r.Ignored || !current.Enabled {
			t.Errorf("unpublished edits in reader: %v %v %v", r, current, err)
		}
		s.mu.Lock()
		close(s.committing)
		s.committing = nil
		s.mu.Unlock()
		for range 2 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	})
	reloaded := mustServiceAt(t, dir, s.catalog)
	r, ok := reloaded.FindRelease(id)
	current, err := reloaded.GetSource(src.ID)
	if err != nil || !ok || !r.Ignored || current.Enabled {
		t.Errorf("lost queued edits: %v %v %v", r, current, err)
	}
}
