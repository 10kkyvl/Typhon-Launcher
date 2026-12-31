package updates

import (
	"context"
	"errors"
	"testing"

	"typhon/internal/library"
	"typhon/internal/sources"
)

type cancellingReleases struct {
	fakeReleases
	cancel context.CancelFunc
}

func (r *cancellingReleases) ReleasesFor(id, title string) []sources.Release {
	r.cancel()
	return r.fakeReleases.ReleasesFor(id, title)
}

func TestCancelledCheckDoesNotPublishPartialBatch(t *testing.T) {
	s := externalUpdatesService(t)
	s.library = &fakeLibrary{games: []library.Game{{ID: "first", Title: "First"}, {ID: "next", Title: "Next"}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.releases = &cancellingReleases{cancel: cancel}
	s.checkAll(ctx)
	if got := s.GetUpdates(); len(got) != 0 {
		t.Fatalf("partial updates published after cancel: %+v", got)
	}
	saved, err := newStore(s.store.dir).loadUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if got := saved; len(got) != 0 {
		t.Fatalf("partial updates on disk: %+v", got)
	}
}

func TestCheckAllRollsBackWholeBatchOnFailure(t *testing.T) {
	skipOnWindowsPermissions(t)
	s := externalUpdatesService(t)
	s.checkAll(t.Context())
	before := s.GetUpdates()
	if len(before) != 1 {
		t.Fatalf("initial updates = %v", before)
	}
	s.library = &fakeLibrary{games: []library.Game{
		{ID: "plain", Title: "Changed"}, {ID: "next", Title: "Next"},
		{ID: "plain", Title: "Duplicate"},
	}}
	makeDirUnwritable(t, s.store.dir)
	s.checkAll(t.Context())
	if after := s.GetUpdates(); len(after) != 1 || after[0] != before[0] {
		t.Fatalf("partial batch in memory: %+v", after)
	}
	saved, err := newStore(s.store.dir).loadUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if got := saved; len(got) != 1 || got[0].Title != before[0].Title {
		t.Fatalf("partial batch on disk: %+v", got)
	}
}

func TestSingleCheckHonorsServiceCancellation(t *testing.T) {
	s := externalUpdatesService(t)
	ctx, cancel := context.WithCancel(t.Context())
	s.ctx = ctx
	defer cancel()
	s.releases = &cancellingReleases{cancel: cancel}
	if _, err := s.CheckGame("plain"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if len(s.GetUpdates()) != 0 {
		t.Fatal("cancelled check was published")
	}
}
