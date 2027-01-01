package metadata

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"typhon/internal/catalog"
	"typhon/internal/storage"
)

// PruneCaches runs once after every owner has supplied its reference list
// and the catalog has committed the trim. Only derived caches are eligible.
//
//wails:ignore
func (s *Service) PruneCaches(ctx context.Context) error {
	s.mu.Lock()
	if s.closing || s.ctx == nil {
		s.mu.Unlock()
		return errNotStarted
	}
	lifetime := s.ctx
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	return s.pruneDuringStartup(ctx, lifetime)
}

func (s *Service) pruneDuringStartup(trim, lifetime context.Context) error {
	if err := lifetime.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(trim)
	defer cancel()
	defer context.AfterFunc(lifetime, cancel)()
	if err := s.variants.waitSweep(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.applyPrune(ctx, s.planPrune())
}

type cachePrune struct {
	assets map[MediaAsset]bool
	steam  map[string]steamEntry
	saves  map[string]savesEntry
}

// Take candidates before reading the catalog. Each store compares the
// original entries again on commit so a concurrent refresh wins.
func (s *Service) planPrune() cachePrune {
	s.store.mu.Lock()
	assets := s.store.assets // replace publishes a new slice
	s.store.mu.Unlock()
	s.steam.mu.Lock()
	steam := maps.Clone(s.steam.entries)
	s.steam.mu.Unlock()
	s.saves.mu.Lock()
	saves := maps.Clone(s.saves.entries)
	s.saves.mu.Unlock()

	plan := cachePrune{steam: steam, saves: saves}
	if len(assets)+len(steam)+len(saves) == 0 {
		return plan
	}
	owners := s.catalog.MetadataOwners()
	s.mu.Lock()
	for id := range s.refreshing {
		if _, ok := owners[id]; !ok {
			owners[id] = catalog.ExternalIDs{}
		}
	}
	s.mu.Unlock()
	for id, ids := range owners {
		delete(steam, id)
		if ids.IGDB != "" {
			delete(saves, ids.IGDB)
		}
		if ids.Steam != "" {
			delete(saves, "steam:"+ids.Steam)
		}
	}
	plan.assets = make(map[MediaAsset]bool)
	for _, a := range assets {
		if _, live := owners[a.GameID]; !live {
			plan.assets[a] = true
		}
	}
	return plan
}

func (s *Service) applyPrune(ctx context.Context, plan cachePrune) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	removed, err := s.store.prune(plan.assets)
	if err != nil {
		return fmt.Errorf("prune media index: %w", err)
	}
	for batch := range slices.Chunk(removed, 32) {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.store.removeFiles(batch)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.steam.mu.Lock()
	err = pruneEntries(s.steam.entries, plan.steam, s.steam.saveLocked)
	s.steam.mu.Unlock()
	if err != nil {
		return fmt.Errorf("prune Steam cache: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.saves.mu.Lock()
	defer s.saves.mu.Unlock()
	for key := range s.saves.flights {
		delete(plan.saves, key)
	}
	if err := pruneEntries(s.saves.entries, plan.saves, s.saves.saveLocked); err != nil {
		return fmt.Errorf("prune save path cache: %w", err)
	}
	return nil
}

// The caller holds the store mutex. Only write a changed index, once.
func pruneEntries[T comparable](current, candidates map[string]T, save func() error) error {
	for key, old := range candidates {
		if entry, ok := current[key]; !ok || entry != old {
			delete(candidates, key)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	for key := range candidates {
		delete(current, key)
	}
	if err := save(); err != nil {
		maps.Copy(current, candidates)
		return err
	}
	return nil
}

func (s *assetStore) prune(candidates map[MediaAsset]bool) ([]MediaAsset, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]MediaAsset, 0, len(s.assets))
	var removed []MediaAsset
	for _, a := range s.assets {
		if candidates[a] {
			removed = append(removed, a)
		} else {
			kept = append(kept, a)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	if err := storage.Save(s.path, assetsVersion, kept); err != nil {
		return nil, err
	}
	s.publishLocked(kept)
	// Never unlink a picture still referenced by another card, including
	// spellings that share a file on a case-insensitive volume.
	names := make(map[string]bool, len(kept))
	for _, a := range kept {
		names[strings.ToLower(path.Clean(a.Path))] = true
	}
	return slices.DeleteFunc(removed, func(a MediaAsset) bool {
		return names[strings.ToLower(path.Clean(a.Path))]
	}), nil
}
