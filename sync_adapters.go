package main

import (
	"context"
	"errors"
	"path/filepath"

	"typhon/internal/accountsync"
	"typhon/internal/achievements"
	"typhon/internal/catalog"
	"typhon/internal/library"
	"typhon/internal/metadata"
	"typhon/internal/playlog"
	"typhon/internal/settings"
)

type syncSettings struct{ svc *settings.Service }

func (a syncSettings) Get() settings.Settings { return a.svc.GetSettings() }

func (a syncSettings) Update(mutate func(*settings.Settings) error) (settings.Settings, error) {
	return a.svc.Update(mutate)
}

type socialSettings struct{ svc *settings.Service }

func (a socialSettings) AccountSync() bool { return a.svc.GetSettings().AccountSync }

func (a socialSettings) Subscribe(fn func(accountSync bool)) func() {
	return a.svc.Subscribe(func(next settings.Settings) { fn(next.AccountSync) })
}

type syncLibrary struct {
	svc     *library.Service
	log     *playlog.Service
	unlocks *achievements.Service
}

func (a syncLibrary) Snapshot() ([]accountsync.Game, error) {
	items := a.svc.SyncSnapshot()
	out := make([]accountsync.Game, 0, len(items))
	for _, item := range items {
		out = append(out, accountsync.Game{
			CanonicalGameID: item.CanonicalGameID,
			PlaytimeSeconds: item.PlaytimeSeconds,
			LastPlayed:      item.LastPlayed,
			Owned:           item.Owned,
			Favorite:        item.Favorite,
			FavoriteAt:      item.FavoriteAt,
			Status:          item.Status,
			StatusAt:        item.StatusAt,
			CompletedAt:     item.CompletedAt,
			Hidden:          item.Hidden,
			HiddenAt:        item.HiddenAt,
		})
	}
	return out, nil
}

func (a syncLibrary) Apply(items []accountsync.Game) error {
	merged := make([]library.SyncGame, 0, len(items))
	for _, item := range items {
		merged = append(merged, library.SyncGame{
			CanonicalGameID: item.CanonicalGameID,
			PlaytimeSeconds: item.PlaytimeSeconds,
			SnapshotSeconds: item.SnapshotSeconds,
			LastPlayed:      item.LastPlayed,
			Owned:           item.Owned,
			Favorite:        item.Favorite,
			FavoriteAt:      item.FavoriteAt,
			Status:          item.Status,
			StatusAt:        item.StatusAt,
			CompletedAt:     item.CompletedAt,
			Hidden:          item.Hidden,
			HiddenAt:        item.HiddenAt,
		})
	}
	return a.svc.ApplySync(merged)
}

func (a syncLibrary) Add(canonicalGameID, title string) error {
	_, err := a.svc.AddCatalogGame(canonicalGameID, title, "")
	return err
}

func (a syncLibrary) Remove(canonicalGameID string) error {
	return a.svc.RemoveSyncedGame(canonicalGameID)
}

type syncCatalog struct{ svc *catalog.Service }

func (a syncCatalog) IGDBIDOf(canonicalGameID string) string {
	return a.svc.IGDBIDOf(canonicalGameID)
}

func (a syncCatalog) EnsureByIGDB(igdbID, title string) (string, error) {
	game, err := a.svc.EnsureByIGDB(igdbID, title)
	if err != nil {
		return "", err
	}
	return game.ID, nil
}

var errNoMetadataProvider = errors.New("metadata provider unavailable")

type syncMetadata struct{ provider metadata.Provider }

func (a syncMetadata) Title(ctx context.Context, igdbID string) (string, error) {
	if a.provider == nil {
		return "", errNoMetadataProvider
	}
	meta, err := a.provider.Get(ctx, igdbID)
	if err != nil {
		return "", err
	}
	return meta.Title, nil
}

func (a syncLibrary) AddBatch(cards []library.SyncCard) error {
	return a.svc.AddSyncCards(cards)
}

func (a syncCatalog) EnsureBatch(ids, titles []string) ([]library.SyncCard, error) {
	games, err := a.svc.EnsureSyncGames(ids, titles)
	if err != nil {
		return nil, err
	}
	cards := make([]library.SyncCard, len(games))
	for i, g := range games {
		cards[i] = library.SyncCard{CanonicalID: g.ID, Aliases: g.AliasIDs, Title: titles[i]}
	}
	return cards, nil
}

func (a syncLibrary) HasSnapshot() (bool, error) { return a.svc.HasSnapshot() }

func (a syncLibrary) UseProfile(dir string, commit func() error) error {
	return a.svc.UseProfile(filepath.Join(dir, "library.json"), func() error {
		return a.log.UseProfile(filepath.Join(dir, "playlog.json"), func() error {
			return a.unlocks.UseProfile(dir, commit)
		})
	})
}

func (a syncSettings) UseProfile(dir string, activate func() error) error {
	return a.svc.UseProfile(filepath.Join(dir, "settings.json"), activate)
}
