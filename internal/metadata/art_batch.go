package metadata

import (
	"context"
	"errors"
	"fmt"
	"time"

	"typhon/internal/catalog"
)

type artChange struct {
	game   catalog.Game
	assets assetBatch
	patch  catalog.MetadataPatch
}

func artPatch(ctx context.Context, meta GameMetadata, batch assetBatch) catalog.MetadataPatch {
	igdbID, steamID := matchIDs(meta)
	return catalog.MetadataPatch{
		SteamID:      steamID,
		Language:     Language(ctx),
		IGDBID:       igdbID,
		Title:        meta.Title,
		Summary:      meta.Summary,
		ReleaseDate:  meta.ReleaseDate,
		Developer:    meta.Developer,
		Publisher:    meta.Publisher,
		Genres:       meta.Genres,
		Themes:       meta.Themes,
		Platforms:    meta.Platforms,
		GameType:     meta.GameType,
		ParentID:     meta.ParentID,
		StoreLinks:   meta.StoreLinks,
		CoverAssetID: batch.cover,
		HeroAssetID:  batch.hero,
		UpdatedAt:    time.Now(),
		Partial:      batch.partial || meta.DetailsPending,
	}
}

func (s *Service) artContextError(ctx context.Context, epoch uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.languageEpoch != epoch || (s.language == "ru") != (Language(ctx) == "ru") {
		return context.Canceled
	}
	return nil
}

func (s *Service) commitArt(ctx context.Context, epoch uint64, changes []artChange) {
	if len(changes) == 0 {
		return
	}
	rows := make([]assetChange, len(changes))
	patches := make([]catalog.MetadataUpdate, len(changes))
	for i, c := range changes {
		rows[i] = assetChange{c.game.ID, c.assets.assets}
		patches[i] = catalog.MetadataUpdate{GameID: c.game.ID, Patch: c.patch}
	}
	previous, games, discard, err := s.saveArt(ctx, epoch, rows, patches)
	for i, c := range changes {
		if err != nil {
			if discard {
				s.store.removeFiles(c.assets.created)
			}
			s.report(c.game, View{}, err)
			continue
		}
		s.store.removeFiles(staleAssets(previous[i].assets, c.assets.assets))
		if currentErr := s.artContextError(ctx, epoch); currentErr != nil {
			s.report(c.game, View{}, currentErr)
			continue
		}
		s.report(c.game, s.view(games[i]), nil)
	}
}

// The queue reserves each game until this method returns. Never remove new
// files if the index still references them after a failed rollback.
func (s *Service) saveArt(ctx context.Context, epoch uint64, rows []assetChange, patches []catalog.MetadataUpdate) ([]assetChange, []catalog.Game, bool, error) {
	if err := s.artContextError(ctx, epoch); err != nil {
		return nil, nil, true, err
	}
	previous, err := s.store.replaceMany(rows)
	if err != nil {
		return nil, nil, true, err
	}
	var updated []catalog.Game
	if err = s.artContextError(ctx, epoch); err == nil {
		updated, err = s.catalog.ApplyMetadataBatch(patches)
	}
	if err == nil {
		return previous, updated, false, nil
	}
	if _, restoreErr := s.store.replaceMany(previous); restoreErr != nil {
		return nil, nil, false, errors.Join(err, fmt.Errorf("restore media index: %w", restoreErr))
	}
	return nil, nil, true, err
}
