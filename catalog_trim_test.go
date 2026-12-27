package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"typhon/internal/catalog"
	"typhon/internal/handoffgate"
)

// trimRig is a catalog of records saved from server pages and never given
// metadata: what Compact drops unless a list names it.
func trimRig(t *testing.T, ids ...string) (*catalog.Service, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := catalog.NewServiceAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := s.AddGame(catalog.Game{ID: id, ServerID: id, Title: "Game " + id}); err != nil {
			t.Fatal(err)
		}
	}
	return s, filepath.Join(dir, "catalog.json")
}

func listOf(ids ...string) func() ([]string, error) {
	return func() ([]string, error) { return ids, nil }
}

func wantRecords(t *testing.T, s *catalog.Service, kept []string, dropped []string) {
	t.Helper()
	for _, id := range kept {
		if _, ok := s.LocalIDByServerID(id); !ok {
			t.Errorf("record %s was trimmed", id)
		}
	}
	for _, id := range dropped {
		if _, ok := s.LocalIDByServerID(id); ok {
			t.Errorf("record %s was kept", id)
		}
	}
}

func everyList(downloads func() ([]string, error)) []catalogReferences {
	return []catalogReferences{
		{owner: "sources", list: listOf("released")},
		{owner: "library", list: listOf("console-link")},
		{owner: "watch list", list: listOf("watched")},
		{owner: "downloads", list: downloads},
		{owner: "installs", list: listOf("installing")},
	}
}

func TestTrimKeepsTheRecordOfEveryList(t *testing.T) {
	s, _ := trimRig(t, "released", "console-link", "watched", "downloading", "installing", "orphan")

	if err := trimCatalog(t.Context(), s.Compact, everyList(listOf("downloading"))); err != nil {
		t.Fatal(err)
	}

	wantRecords(t, s, []string{"released", "console-link", "watched", "downloading", "installing"}, []string{"orphan"})
}

func TestUnreadListLeavesTheCatalogAlone(t *testing.T) {
	s, path := trimRig(t, "released", "downloading", "orphan")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	errUnread := errors.New("downloads list not read")
	called := false
	compact := func(ctx context.Context, refs []string) (catalog.CompactResult, error) {
		called = true
		return s.Compact(ctx, refs)
	}

	err = trimCatalog(t.Context(), compact, everyList(func() ([]string, error) { return nil, errUnread }))

	if !errors.Is(err, errCatalogTrimSkipped) || !errors.Is(err, errUnread) {
		t.Fatalf("trimCatalog = %v, want a skip that names the unread list", err)
	}
	if called {
		t.Fatal("the catalog was compacted against an incomplete list")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the catalog file changed")
	}
	if _, err := os.Stat(path + ".before-compact"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a backup was written: %v", err)
	}
	wantRecords(t, s, []string{"released", "downloading", "orphan"}, nil)
}

// In a seamless update the downloads read their list only after the old
// launcher is gone, while the window is already up.
func TestTrimWaitsForTheHeldBackStartups(t *testing.T) {
	handoffgate.Arm()
	t.Cleanup(handoffgate.Open)
	s, _ := trimRig(t, "downloading", "orphan")
	var loaded, readEarly atomic.Bool
	if err := handoffgate.Startup(t.Context(), "catalog-trim-test-downloads", func() error {
		loaded.Store(true)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	downloads := func() ([]string, error) {
		if !loaded.Load() {
			readEarly.Store(true)
			return nil, errors.New("downloads list not read")
		}
		return []string{"downloading"}, nil
	}
	compacted := make(chan struct{})
	compact := func(ctx context.Context, refs []string) (catalog.CompactResult, error) {
		defer close(compacted)
		return s.Compact(ctx, refs)
	}
	trim := newCatalogTrim(t.Context(), s, []catalogReferences{{owner: "downloads", list: downloads}})
	trim.compact = compact

	trim.Start()
	handoffgate.Open()
	select {
	case <-compacted:
	case <-time.After(10 * time.Second):
		t.Fatal("the trim did not run once the startups settled")
	}
	trim.Stop()

	if readEarly.Load() {
		t.Fatal("the trim read the downloads before their startup ran")
	}
	wantRecords(t, s, []string{"downloading"}, []string{"orphan"})
}

func TestStoppedTrimDoesNotRun(t *testing.T) {
	handoffgate.Arm()
	t.Cleanup(handoffgate.Open)
	s, path := trimRig(t, "orphan")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	trim := newCatalogTrim(t.Context(), s, []catalogReferences{{owner: "sources", list: listOf()}})

	trim.Start()
	trim.Stop()
	trim.Start()

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a trim stopped by shutdown changed the catalog")
	}
}

func TestStopWithoutStartReturns(t *testing.T) {
	s, _ := trimRig(t)
	trim := newCatalogTrim(t.Context(), s, nil)
	trim.Stop()
	trim.Stop()
}

func TestTrimProtectsProvisionsUntilReferencesAreCollected(t *testing.T) {
	s, path := trimRig(t, "unused", "claimed")
	// A library scan can claim an existing match as well as create a
	// provisional game, after the library has already reported its IDs.
	requests := []catalog.Query{{Title: "Game claimed"}, {Title: "New placeholder"}}
	var pending []string
	trim := newCatalogTrim(t.Context(), s, everyList(func() ([]string, error) {
		games, err := s.Provision(requests)
		if err != nil {
			return nil, err
		}
		for _, game := range games {
			pending = append(pending, game.ID)
		}
		return nil, nil
	}))
	trim.Start()
	select {
	case <-trim.done:
	case <-time.After(10 * time.Second):
		trim.Stop()
		t.Fatal("trim blocked while the scan provisioned a game")
	}
	trim.Stop()
	if len(pending) != 2 {
		t.Fatalf("provisioned %v", pending)
	}
	reloaded, err := catalog.NewServiceAt(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, cat := range []*catalog.Service{s, reloaded} {
		for _, id := range pending {
			if _, err := cat.GetGame(id); err != nil {
				t.Errorf("trim deleted a pending match %q: %v", id, err)
			}
		}
		wantRecords(t, cat, nil, []string{"unused"})
	}
	if result, err := s.Compact(t.Context(), nil); err != nil || result.Removed != 2 {
		t.Fatalf("trim retained its holds after finishing: %+v %v", result, err)
	}
}

func TestTrimOnlyPrunesAfterSuccessfulCompaction(t *testing.T) {
	for _, mode := range []string{"ok", "unread", "failure", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			cat, _ := trimRig(t, "obsolete")
			lists := []catalogReferences{{owner: "test", list: func() ([]string, error) {
				if mode == "unread" {
					return nil, errors.New("fixture read failure")
				}
				return nil, nil
			}}}
			trim := newCatalogTrim(t.Context(), cat, lists)
			defer trim.Stop()
			switch mode {
			case "failure":
				trim.compact = func(context.Context, []string) (catalog.CompactResult, error) {
					return catalog.CompactResult{}, errors.New("fixture compaction failure")
				}
			case "cancel":
				trim.cancel()
			}
			runs := 0
			trim.prune = func(ctx context.Context) error {
				runs++
				if len(cat.ListGames()) != 0 {
					t.Error("prune preceded compaction")
				}
				return ctx.Err()
			}
			trim.Start()
			select {
			case <-trim.done:
			case <-time.After(10 * time.Second):
				t.Fatal("trim did not return")
			}
			if (mode == "ok" && runs != 1) || (mode != "ok" && runs != 0) {
				t.Errorf("pruned %d times in %s", runs, mode)
			}
		})
	}
}
