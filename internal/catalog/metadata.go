package catalog

import (
	"fmt"
	"strings"
	"time"

	"typhon/internal/uierr"
)

var (
	ErrNoGame      = errNotFound
	errNoProvider  = uierr.New("catalog.no_provider_id", "не указан идентификатор провайдера")
	errNoTimestamp = uierr.New("catalog.no_timestamp", "не указано время обновления метаданных")
)

type MetadataPatch struct {
	Language     string
	SteamID      string
	IGDBID       string
	Title        string
	Summary      string
	ReleaseDate  *time.Time
	Developer    string
	Publisher    string
	Genres       []string
	Themes       []string
	Platforms    []string
	GameType     string
	ParentID     string
	StoreLinks   map[string]string
	CoverAssetID string
	HeroAssetID  string
	UpdatedAt    time.Time
	Partial      bool
}

//wails:ignore
func (s *Service) ApplyMetadata(gameID string, patch MetadataPatch) (Game, error) {
	games, err := s.ApplyMetadataBatch([]MetadataUpdate{{gameID, patch}})
	if err != nil {
		return Game{}, err
	}
	return games[0], nil
}

type MetadataUpdate struct {
	GameID string
	Patch  MetadataPatch
}

// Validate every position before editing any row. Publish index changes
// only once the entire catalog has been saved successfully.
//
//wails:ignore
func (s *Service) ApplyMetadataBatch(updates []MetadataUpdate) ([]Game, error) {
	if len(updates) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	positions := make([]int, len(updates))
	before := make([]Game, len(updates))
	out := make([]Game, len(updates))
	seen := make(map[int]bool, len(updates))
	for i, u := range updates {
		id := strings.TrimSpace(u.GameID)
		if id == "" {
			return nil, ErrNoGame
		}
		if strings.TrimSpace(u.Patch.IGDBID) == "" && strings.TrimSpace(u.Patch.SteamID) == "" {
			return nil, errNoProvider
		}
		if u.Patch.UpdatedAt.IsZero() {
			return nil, errNoTimestamp
		}
		pos, err := s.positionLocked(id)
		if err != nil {
			return nil, err
		}
		if seen[pos] {
			return nil, fmt.Errorf("duplicate metadata update for %s", id)
		}
		seen[pos] = true
		positions[i] = pos
		before[i] = s.games[pos]
		out[i] = applyPatch(before[i], u.Patch)
	}
	for i, pos := range positions {
		s.games[pos] = out[i]
	}
	if err := s.persistGamesLocked(); err != nil {
		for i, pos := range positions {
			s.games[pos] = before[i]
		}
		return nil, fmt.Errorf("save catalog: %w", err)
	}
	for i, pos := range positions {
		s.updateIndexAtLocked(pos, before[i])
	}
	return out, nil
}

func (s *Service) positionLocked(gameID string) (int, error) {
	gameID = s.resolveIDLocked(gameID)
	pos, ok := s.idx.byID[gameID]
	if !ok || pos >= len(s.games) || s.games[pos].ID != gameID {
		for i := range s.games {
			if s.games[i].ID == gameID {
				return i, nil
			}
		}
		return 0, ErrNoGame
	}
	return pos, nil
}

func applyPatch(game Game, patch MetadataPatch) Game {
	igdbID := strings.TrimSpace(patch.IGDBID)
	steamID := strings.TrimSpace(patch.SteamID)
	// A provider response may contain only a Steam id. An empty IGDB field
	// means "not returned", not "remove the id we already confirmed".
	if igdbID != "" {
		if steamID != "" || game.ExternalIDs.IGDB != igdbID {
			game.ExternalIDs.Steam = steamID
		}
		game.ExternalIDs.IGDB = igdbID
	} else if steamID != "" {
		game.ExternalIDs.Steam = steamID
	}
	game = applyTitle(game, strings.TrimSpace(patch.Title))
	game.Summary = patch.Summary
	game.MetadataLanguage = patch.Language
	game.Developer = patch.Developer
	game.Publisher = patch.Publisher
	game.Genres = canonicalGenres(patch.Genres)
	game.Themes = copyStrings(patch.Themes)
	game.Platforms = copyStrings(patch.Platforms)
	game.GameType = strings.TrimSpace(patch.GameType)
	if parent := strings.TrimSpace(patch.ParentID); parent != "" {
		game.ParentID = parent
	}
	if patch.StoreLinks != nil {
		game.StoreLinks = nilIfEmpty(SanitizeStoreLinks(patch.StoreLinks))
	}
	if patch.ReleaseDate != nil {
		released := *patch.ReleaseDate
		game.ReleaseDate = &released
		year := released.Year()
		game.ReleaseYear = &year
	}
	game.CoverAssetID = patch.CoverAssetID
	game.HeroAssetID = patch.HeroAssetID
	game.MetadataPartial = patch.Partial
	updated := patch.UpdatedAt
	game.MetadataUpdatedAt = &updated
	return game
}

func applyTitle(game Game, title string) Game {
	if title == "" || (!game.Provisional && game.ServerID == "") {
		return game
	}
	game.Title = title
	game.SortTitle = sortTitle(title)
	game.Provisional = false
	return game
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func nilIfEmpty(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	return in
}
