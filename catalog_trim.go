package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"typhon/internal/catalog"
	"typhon/internal/handoffgate"
	"typhon/internal/library"
)

var errCatalogTrimSkipped = errors.New("catalog not compacted this start")

// catalogReferences is one service's list of the catalog ids it needs a record
// of. An error means the service has not read its state, so its list is not
// the player's.
type catalogReferences struct {
	owner string
	list  func() ([]string, error)
}

// readList is the list of a service whose state is read in its constructor:
// once it exists, the list is the player's.
func readList(list func() []string) func() ([]string, error) {
	return func() ([]string, error) { return list(), nil }
}

type compactFunc func(context.Context, []string) (catalog.CompactResult, error)

// trimCatalog compacts the catalog against every list or not at all. A record
// trimmed because one list was not read can be gone for good: a provisional
// record is not re-fetched, and a new one gets another id.
func trimCatalog(ctx context.Context, compact compactFunc, lists []catalogReferences) error {
	var refs []string
	var unread []error
	for _, l := range lists {
		ids, err := l.list()
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", l.owner, err))
			continue
		}
		refs = append(refs, ids...)
	}
	if len(unread) > 0 {
		return fmt.Errorf("%w: %w", errCatalogTrimSkipped, errors.Join(unread...))
	}
	_, err := compact(ctx, refs)
	return err
}

// catalogTrim runs trimCatalog once per start, in the background, after every
// service has read its state. Wails starts the services before the window; in
// a seamless update the downloads and installs read their lists only after the
// old launcher is gone, and the trim waits for that as well.
type catalogTrim struct {
	compact     compactFunc
	prune       func(context.Context) error
	endTracking func()
	lists       []catalogReferences
	ctx         context.Context
	cancel      context.CancelFunc
	once        sync.Once
	done        chan struct{}
}

func newCatalogTrim(parent context.Context, service *catalog.Service, lists []catalogReferences) *catalogTrim {
	ctx, cancel := context.WithCancel(parent)
	return &catalogTrim{
		compact: service.Compact, endTracking: service.TrackStartupProvisions(),
		lists: lists, ctx: ctx, cancel: cancel, done: make(chan struct{}),
	}
}

func (t *catalogTrim) Start() {
	t.once.Do(func() {
		go func() {
			defer close(t.done)
			defer t.endTracking()
			if !handoffgate.Wait(t.ctx) {
				return
			}
			if err := handoffgate.Settled(t.ctx); err != nil {
				return
			}
			err := trimCatalog(t.ctx, t.compact, t.lists)
			switch {
			case errors.Is(err, errCatalogTrimSkipped):
				slog.Warn("catalog not compacted: a reference list is not read", "error", err)
			case errors.Is(err, context.Canceled):
				slog.Info("catalog compaction stopped by shutdown")
			case err != nil:
				// Compaction only trims the catalog; on failure the file on disk is untouched and still valid.
				slog.Error("compact catalog", "error", err)
			case t.prune != nil && t.ctx.Err() == nil:
				if err := t.prune(t.ctx); err != nil && !errors.Is(err, context.Canceled) {
					slog.Warn("prune metadata caches", "error", err)
				}
			}
		}()
	})
}

// Stop cancels a trim that has not begun and waits for one that has: a running
// compaction holds the catalog until its file is written.
func (t *catalogTrim) Stop() {
	t.cancel()
	t.once.Do(func() {
		t.endTracking()
		close(t.done)
	})
	<-t.done
}

// The catalog is shared. A signed-out library still needs its original IDs,
// including archived games, emulated games and unclaimed legacy files.
func profileReferences(root string, active *library.Service) func() ([]string, error) {
	return func() ([]string, error) {
		ids := active.ReferencedCatalogIDs()
		profiles := filepath.Join(root, "profiles")
		entries, err := os.ReadDir(profiles)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		dirs := []string{root}
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, filepath.Join(profiles, entry.Name()))
			}
		}
		for _, dir := range dirs {
			lib, err := library.NewServiceAt(filepath.Join(dir, "library.json"))
			if err != nil {
				return nil, err
			}
			ids = append(ids, lib.ReferencedCatalogIDs()...)
		}
		return ids, nil
	}
}
