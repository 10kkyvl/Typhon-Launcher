package catalog

import (
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"typhon/internal/uierr"
)

var (
	errInvalidRecommendationSort  = uierr.New("catalog.invalid_recommendation_sort", "неизвестная сортировка каталога")
	errEmptyRecommendationID      = uierr.New("catalog.empty_recommendation_id", "не указан идентификатор игры")
	errRecommendationsUnavailable = errors.New("recommendation library unavailable")
)

// RecommendationLibraryItem is the small, stable boundary between catalog
// ranking and the launcher library. The catalog deliberately does not import
// library: main wires this snapshot callback after both services start.
type RecommendationLibraryItem struct {
	Title           string     `json:"title,omitempty"`
	Cover           string     `json:"cover,omitempty"`
	LibraryID       string     `json:"libraryId,omitempty"`
	CanonicalGameID string     `json:"canonicalGameId,omitempty"`
	Favorite        bool       `json:"favorite,omitempty"`
	PlaytimeSeconds int64      `json:"playtimeSeconds,omitempty"`
	Sessions        int        `json:"sessions,omitempty"`
	LastPlayed      *time.Time `json:"lastPlayed,omitempty"`
	Installed       bool       `json:"installed,omitempty"`
	Hidden          bool       `json:"hidden,omitempty"`
	ContinuePlaying bool       `json:"continuePlaying,omitempty"`
}

type RecommendationLibrarySource func() []RecommendationLibraryItem

// RecommendationPreferences are user choices and explicit negative signals.
// They are local durable state; account sync can carry them later without
// making recommendations depend on a network round trip.
type RecommendationPreferences struct {
	DefaultSort       string   `json:"defaultSort,omitempty"`
	Genre             string   `json:"genre,omitempty"`
	Platform          string   `json:"platform,omitempty"`
	Kind              string   `json:"kind,omitempty"`
	Compat            string   `json:"compat,omitempty"`
	CompatOnly        bool     `json:"compatOnly,omitempty"`
	HideLibrary       bool     `json:"hideLibrary,omitempty"`
	HideNotInterested bool     `json:"hideNotInterested"`
	NotInterested     []string `json:"notInterested,omitempty"`
}

type RecommendationProfile struct {
	DefaultSort      string                `json:"defaultSort"`
	Confidence       float64               `json:"confidence"`
	EvidenceGames    int                   `json:"evidenceGames"`
	EvidencePlaytime int64                 `json:"evidencePlaytimeSeconds"`
	Genres           []RecommendationFacet `json:"genres,omitempty"`
	Themes           []RecommendationFacet `json:"themes,omitempty"`
}

type RecommendationFacet struct {
	Value string  `json:"value"`
	Score float64 `json:"score"`
}

type RecommendationItem struct {
	Game        Game   `json:"game"`
	LibraryID   string `json:"libraryId,omitempty"`
	Reason      string `json:"reason"`
	ReasonTitle string `json:"reasonTitle,omitempty"`
	ReasonGenre string `json:"reasonGenre,omitempty"`
}

type DiscoveryQuery struct {
	GameQuery
	RefreshExcludeIDs []string `json:"refreshExcludeIds,omitempty"`
	Limit             int      `json:"limit,omitempty"`
}

type DiscoveryResult struct {
	Items    []RecommendationItem  `json:"items"`
	Fallback bool                  `json:"fallback"`
	Profile  RecommendationProfile `json:"profile"`
}

type LibraryRecommendationQuery struct {
	Limit             int      `json:"limit,omitempty"`
	ExcludeLibraryIDs []string `json:"excludeLibraryIds,omitempty"`
	ExcludeGameIDs    []string `json:"excludeGameIds,omitempty"`
}

type recommendationState struct {
	Preferences RecommendationPreferences `json:"preferences"`
}

type recommendationEvidence struct {
	Genres   map[string]float64
	Themes   map[string]float64
	Games    int
	Playtime int64
}

func (s *Service) enrichRecommendationQuery(q GameQuery) GameQuery {
	_, p, source, items, profile := s.recommendationSnapshotWithProfile()
	return s.enrichRecommendationQueryWithSnapshot(q, p, source, items, profile)
}

func (s *Service) enrichRecommendationQueryWithSnapshot(q GameQuery, p RecommendationPreferences, source RecommendationLibrarySource, items []RecommendationLibraryItem, profile RecommendationProfile) GameQuery {
	if q.Sort == "for-you" && strings.TrimSpace(q.Profile) == "" {
		weights := make(map[string]float64, len(profile.Genres))
		maxWeight := 0.0
		for _, facet := range profile.Genres {
			maxWeight = maxFloat(maxWeight, facet.Score)
		}
		themes := make(map[string]float64, len(profile.Themes))
		for _, facet := range profile.Themes {
			maxWeight = maxFloat(maxWeight, facet.Score)
		}
		if maxWeight == 0 {
			maxWeight = 1
		}
		for _, facet := range profile.Genres {
			weights[facet.Value] = facet.Score / maxWeight
		}
		for _, facet := range profile.Themes {
			themes[facet.Value] = facet.Score / maxWeight
		}
		payload, err := json.Marshal(struct {
			Genres   map[string]float64 `json:"genres,omitempty"`
			Themes   map[string]float64 `json:"themes,omitempty"`
			Strength float64            `json:"strength,omitempty"`
		}{Genres: weights, Themes: themes, Strength: profile.Confidence})
		if err != nil {
			slog.Warn("encode recommendation profile", "error", err)
			q.Sort = "popular"
		} else {
			q.Profile = string(payload)
		}
	}
	ids := append([]string(nil), q.ExcludeIDs...)
	if q.HideNotInterested {
		ids = append(ids, p.NotInterested...)
	}
	q.ExcludeNotInterested = strings.Join(s.remoteRecommendationIDs(ids), ",")
	if q.HideLibrary && source != nil {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			if item.CanonicalGameID != "" {
				ids = append(ids, item.CanonicalGameID)
			}
		}
		q.ExcludeLibrary = strings.Join(s.remoteRecommendationIDs(ids), ",")
	}
	return q
}

// SetRecommendationLibrarySource wires a read-only library snapshot. The
// callback is called outside the catalog mutex, so it may safely query the
// library service.
//
//wails:ignore
func (s *Service) SetRecommendationLibrarySource(source RecommendationLibrarySource) {
	s.mu.Lock()
	s.recommendationLibrary = source
	s.mu.Unlock()
}

// recommendationCatalog is the part of a recommendation snapshot that depends
// only on the catalog and the not-interested list. It is read-only once
// published: callers share games and aliases without copying.
type recommendationCatalog struct {
	epoch          uint64
	preferencesGen uint64
	games          []Game
	aliases        map[string]string
	notInterested  []string
}

func (s *Service) recommendationSnapshot() ([]Game, RecommendationPreferences, RecommendationLibrarySource) {
	s.mu.RLock()
	c := s.recommendationCatalog
	if c == nil || c.epoch != s.epoch || c.preferencesGen != s.preferencesGen {
		s.mu.RUnlock()
		s.mu.Lock()
		c = s.refreshRecommendationCatalogLocked()
		p, original := s.preferences, s.recommendationLibrary
		s.mu.Unlock()
		return recommendationSnapshotOf(c, p, original)
	}
	p, original := s.preferences, s.recommendationLibrary
	s.mu.RUnlock()
	return recommendationSnapshotOf(c, p, original)
}

func (s *Service) refreshRecommendationCatalogLocked() *recommendationCatalog {
	if c := s.recommendationCatalog; c != nil && c.epoch == s.epoch && c.preferencesGen == s.preferencesGen {
		return c
	}
	games := make([]Game, 0, len(s.games))
	for _, game := range s.games {
		if s.resolveIDLocked(game.ID) == game.ID {
			games = append(games, game)
		}
	}
	aliases := make(map[string]string, len(s.games)*2)
	for _, g := range s.games {
		aliases[g.ID] = s.resolveIDLocked(g.ID)
		if g.ServerID != "" {
			aliases[g.ServerID] = s.resolveIDLocked(g.ID)
		}
	}
	notInterested := append([]string(nil), s.preferences.NotInterested...)
	for i, id := range notInterested {
		if canonical := aliases[id]; canonical != "" {
			notInterested[i] = canonical
		}
	}
	s.recommendationCatalog = &recommendationCatalog{
		epoch:          s.epoch,
		preferencesGen: s.preferencesGen,
		games:          games,
		aliases:        aliases,
		notInterested:  notInterested,
	}
	return s.recommendationCatalog
}

// The games slice is capped at its length so a caller appending to it copies
// instead of writing into the shared backing array. The library source stays
// live: only the alias map is shared, the library is read at call time.
func recommendationSnapshotOf(c *recommendationCatalog, p RecommendationPreferences, original RecommendationLibrarySource) ([]Game, RecommendationPreferences, RecommendationLibrarySource) {
	p.NotInterested = append([]string(nil), c.notInterested...)
	var source RecommendationLibrarySource
	if original != nil {
		aliases := c.aliases
		source = func() []RecommendationLibraryItem {
			items := append([]RecommendationLibraryItem(nil), original()...)
			for i := range items {
				if id := aliases[items[i].CanonicalGameID]; id != "" {
					items[i].CanonicalGameID = id
				}
			}
			return items
		}
	}
	return c.games[:len(c.games):len(c.games)], p, source
}

// recommendationSnapshotWithProfile takes one coherent snapshot of catalog
// and library evidence. A Browse request may need the profile and the same
// library IDs for exclusions; calling the source separately can rescan the
// whole library twice and observe two different states.
func (s *Service) recommendationSnapshotWithProfile() ([]Game, RecommendationPreferences, RecommendationLibrarySource, []RecommendationLibraryItem, RecommendationProfile) {
	games, p, source := s.recommendationSnapshot()
	items := []RecommendationLibraryItem(nil)
	if source != nil {
		items = source()
	}
	profile := profileFromEvidence(buildEvidence(games, filterEvidenceItems(items, p)), p)
	if s.recommendationLoadErr != nil {
		profile = profileFromEvidence(recommendationEvidence{}, p)
	}
	return games, p, source, items, profile
}

func (s *Service) GetRecommendationProfile() RecommendationProfile {
	if s.recommendationLoadErr != nil {
		return profileFromEvidence(recommendationEvidence{}, RecommendationPreferences{})
	}
	_, _, _, _, profile := s.recommendationSnapshotWithProfile()
	return profile
}

func profileFromEvidence(e recommendationEvidence, p RecommendationPreferences) RecommendationProfile {
	confidence := minFloat(1, float64(e.Games)/float64(recommendationConfig.PersonalizationMinGames))
	if e.Playtime > 0 {
		confidence = maxFloat(confidence, minFloat(1, float64(e.Playtime)/float64(recommendationConfig.PersonalizationMinPlaytimeSecs)))
	}
	defaultSort := "popular"
	if confidence >= 1 {
		defaultSort = "for-you"
	}
	return RecommendationProfile{DefaultSort: defaultSort, Confidence: confidence, EvidenceGames: e.Games, EvidencePlaytime: e.Playtime,
		Genres: topFacets(e.Genres), Themes: topFacets(e.Themes)}
}

func buildEvidence(games []Game, items []RecommendationLibraryItem) recommendationEvidence {
	byID := make(map[string]Game, len(games))
	for _, game := range games {
		byID[game.ID] = game
	}
	e := recommendationEvidence{Genres: map[string]float64{}, Themes: map[string]float64{}}
	// Several releases or synced copies of one game are one preference signal.
	// Maxima avoid multiplying counters copied between library entries.
	unique := make(map[string]RecommendationLibraryItem, len(items))
	for _, item := range items {
		if item.Hidden {
			continue
		}
		id := item.CanonicalGameID
		if _, ok := byID[id]; !ok {
			id = item.LibraryID
		}
		previous := unique[id]
		item.CanonicalGameID = id
		item.Favorite = item.Favorite || previous.Favorite
		item.Sessions = max(item.Sessions, previous.Sessions)
		item.PlaytimeSeconds = max(item.PlaytimeSeconds, previous.PlaytimeSeconds)
		unique[id] = item
	}
	ids := make([]string, 0, len(unique))
	for id := range unique {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		item := unique[id]
		if item.Hidden {
			continue
		}
		id := item.CanonicalGameID
		game, ok := byID[id]
		if !ok {
			game, ok = byID[item.LibraryID]
		}
		if !ok {
			continue
		}
		meaningful := item.Favorite || (item.Sessions >= recommendationConfig.MeaningfulSessions && item.PlaytimeSeconds >= recommendationConfig.MinMeaningfulSeconds)
		if !meaningful {
			continue
		}
		e.Games++
		e.Playtime += item.PlaytimeSeconds
		weight := 1.0 + minFloat(3, float64(item.PlaytimeSeconds)/float64(2*60*60))
		if item.Favorite {
			weight += 2
		}
		for _, genre := range canonicalGenres(game.Genres) {
			e.Genres[genre] += weight
		}
		for _, theme := range game.Themes {
			e.Themes[theme] += weight
		}
	}
	return e
}

func filterEvidenceItems(items []RecommendationLibraryItem, p RecommendationPreferences) []RecommendationLibraryItem {
	blocked := make(map[string]bool, len(p.NotInterested))
	for _, id := range p.NotInterested {
		blocked[id] = true
	}
	result := make([]RecommendationLibraryItem, 0, len(items))
	for _, item := range items {
		if blocked[item.CanonicalGameID] || blocked[item.LibraryID] {
			continue
		}
		result = append(result, item)
	}
	return result
}

func topFacets(values map[string]float64) []RecommendationFacet {
	result := make([]RecommendationFacet, 0, len(values))
	for value, score := range values {
		result = append(result, RecommendationFacet{Value: value, Score: score})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Score != result[j].Score {
			return result[i].Score > result[j].Score
		}
		return result[i].Value < result[j].Value
	})
	if len(result) > 8 {
		result = result[:8]
	}
	return result
}
