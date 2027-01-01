package accountsync

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"typhon/internal/library"
)

// A server without titles and adapters without batch support still use the
// bounded metadata path. Never restore a tombstone or an unconfirmed removal.
func (s *Service) restoreBatch(snap snapshotBody, local map[string]Game, removed map[string]time.Time, check func() error) (map[string]struct{}, error) {
	catalog, catalogOK := s.catalog.(interface {
		EnsureBatch([]string, []string) ([]library.SyncCard, error)
	})
	lib, libraryOK := s.library.(interface {
		AddBatch([]library.SyncCard) error
	})
	if len(snap.Titles) == 0 || !catalogOK || !libraryOK {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var ids, titles []string
	for _, g := range snap.Games {
		if g.Removed || g.IGDBID <= 0 {
			continue
		}
		id := strconv.FormatInt(g.IGDBID, 10)
		_, exists := local[id]
		_, pending := removed[id]
		_, duplicate := seen[id]
		title := strings.TrimSpace(snap.Titles[g.IGDBID])
		if exists || pending || duplicate || title == "" {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		titles = append(titles, title)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	ready := func() error {
		if !s.settings.Get().AccountSync {
			return context.Canceled
		}
		return check()
	}
	if err := ready(); err != nil {
		return nil, err
	}
	cards, err := catalog.EnsureBatch(ids, titles)
	if err != nil {
		return nil, fmt.Errorf("prepare catalog: %w", err)
	}
	if err := ready(); err != nil {
		return nil, err
	}
	if err := lib.AddBatch(cards); err != nil {
		return nil, fmt.Errorf("add library cards: %w", err)
	}
	return seen, ready()
}
