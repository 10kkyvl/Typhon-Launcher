package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *Service) GetDiscovery(ctx context.Context, q DiscoveryQuery) DiscoveryResult {
	games, p, source, items, profile := s.recommendationSnapshotWithProfile()
	limit := q.Limit
	if limit <= 0 || limit > maxDiscoveryItems {
		limit = maxDiscoveryItems
	}
	libraryIDs := libraryGameIDs(items)
	baseSeen := map[string]bool{}
	for _, id := range p.NotInterested {
		baseSeen[id] = true
	}
	for _, id := range q.ExcludeIDs {
		baseSeen[id] = true
	}
	for id := range libraryIDs {
		baseSeen[id] = true
	}
	seen := cloneBoolMap(baseSeen)
	for _, id := range q.RefreshExcludeIDs {
		seen[id] = true
	}
	// Discovery is always outside the library. The explicit query flag is
	// accepted for API symmetry, but cannot make the discovery block leak owned
	// games into its own results.
	remoteQuery := q.GameQuery
	// Fetch one remote candidate stream. Refresh exclusions are applied while
	// ranking so the same stream can provide both fresh picks and the existing
	// picks needed to fill a short shelf.
	remoteQuery.HideLibrary, remoteQuery.HideNotInterested = true, true
	remoteQuery.Sort = "popular"
	if profile.Confidence > 0 {
		remoteQuery.Sort = "for-you"
	}
	remoteQuery = s.enrichRecommendationQueryWithSnapshot(remoteQuery, p, source, items, profile)
	remoteStart := time.Now()
	candidateGames, remoteOK := s.remoteDiscoveryGames(ctx, remoteQuery, func(candidateGames []Game) bool {
		candidates := rankGames(candidateGames, profile, items, p, false, seen, q.GameQuery, games)
		return len(diverseRecommendations(candidates, limit)) >= limit
	})
	slog.Debug("catalog discovery", "remote_ms", durationMS(time.Since(remoteStart)), "candidates", len(candidateGames), "ok", remoteOK)
	if !remoteOK {
		candidateGames = games
		if q.Compat == CompatOnlyWorking {
			candidateGames = make([]Game, 0, len(games))
			s.mu.RLock()
			for _, game := range games {
				if s.compatWorksLocked(game.ID) {
					candidateGames = append(candidateGames, game)
				}
			}
			s.mu.RUnlock()
		}
	}
	candidates := rankGames(candidateGames, profile, items, p, false, seen, q.GameQuery, games)
	selected := diverseRecommendations(candidates, limit)
	// Prefer fresh picks, but retain enough existing eligible picks when there
	// are fewer alternatives than shelf slots. Reuse the same remote candidate
	// stream instead of issuing a second discovery request for the backfill.
	if len(selected) < limit && len(q.RefreshExcludeIDs) > 0 {
		oldCandidates := rankGames(candidateGames, profile, items, p, false, baseSeen, q.GameQuery, games)
		old := diverseRecommendations(oldCandidates, limit)
		used := map[string]bool{}
		for _, item := range selected {
			used[item.Game.ID] = true
		}
		for _, item := range old {
			if !used[item.Game.ID] {
				selected = append(selected, item)
				used[item.Game.ID] = true
			}
			if len(selected) == limit {
				break
			}
		}
	}
	s.rememberDiscoveryGames(selected)
	return DiscoveryResult{Items: selected, Fallback: !remoteOK || s.recommendationLoadErr != nil, Profile: profile}
}

// q already carries the profile and exclusions used by the local ranker.
// Freeze that same evidence without rescanning the library for the first page.
func (s *Service) remoteDiscoveryGames(ctx context.Context, q GameQuery, enough func([]Game) bool) ([]Game, bool) {
	q.Page = 1
	q.PageSize = discoveryPageSize
	q.Revision = 0
	q = s.freezeBrowseQuery(q)
	defer func() {
		s.mu.Lock()
		delete(s.browseSnapshots, q.Snapshot)
		s.mu.Unlock()
	}()
	page, err := s.browsePreparedGames(ctx, q, false)
	if err != nil || page.Offline {
		return nil, false
	}
	items := append([]Game(nil), page.Items...)
	for pageNumber := 2; pageNumber <= discoveryMaxPages && !enough(items) && len(page.Items) >= q.PageSize; pageNumber++ {
		continuation := q
		continuation.Page = pageNumber
		continuation.Snapshot = page.Snapshot
		continuation.Revision = page.Revision
		continuation.PageSize = q.PageSize
		next, nextErr := s.browseGames(ctx, continuation, false)
		if nextErr != nil || next.Offline {
			// The first page is still a valid, frozen result. Do not replace it
			// with a different revision or turn a continuation failure into a
			// general-catalog fallback.
			break
		}
		items = append(items, next.Items...)
		page = next
	}
	return items, true
}

func (s *Service) GetLibraryRecommendations(q LibraryRecommendationQuery) ([]RecommendationItem, error) {
	if s.recommendationLoadErr != nil {
		return nil, fmt.Errorf("recommendation preferences unavailable: %w", s.recommendationLoadErr)
	}
	games, p, source := s.recommendationSnapshot()
	if source == nil {
		return nil, errRecommendationsUnavailable
	}
	items := source()
	known := map[string]bool{}
	for _, g := range games {
		known[g.ID] = true
	}
	for _, item := range items {
		id := item.CanonicalGameID
		if id == "" {
			id = item.LibraryID
		}
		if id != "" && !known[id] && item.Title != "" {
			games = append(games, Game{ID: id, Title: item.Title, SortTitle: strings.ToLower(item.Title), CoverURL: item.Cover})
			known[id] = true
		}
	}
	profile := profileFromEvidence(buildEvidence(games, filterEvidenceItems(items, p)), p)
	excludeLibrary := make(map[string]bool, len(q.ExcludeLibraryIDs))
	for _, id := range q.ExcludeLibraryIDs {
		excludeLibrary[id] = true
	}
	excludeGames := make(map[string]bool, len(q.ExcludeGameIDs))
	for _, id := range q.ExcludeGameIDs {
		excludeGames[id] = true
	}
	blocked := map[string]bool{}
	for _, id := range p.NotInterested {
		blocked[id] = true
	}
	limit := q.Limit
	if limit <= 0 || limit > maxDiscoveryItems {
		limit = maxDiscoveryItems
	}
	result := make([]RecommendationItem, 0, limit)
	for _, game := range rankGames(games, profile, items, p, true, blocked, GameQuery{}) {
		if game.LibraryID == "" || excludeLibrary[game.LibraryID] || excludeGames[game.Game.ID] {
			continue
		}
		if game.Game.GameType != "" && isAddonType(game.Game.GameType) {
			continue
		}
		if len(excludeLibrary) == 0 && game.Reason == "continue" {
			// The continue-playing hero already owns this slot in the library UI.
			continue
		}
		result = append(result, game.RecommendationItem)
		if len(result) == limit {
			break
		}
	}
	return result, nil
}

// Exclusions use canonical remote identities or explicit provider evidence.
// A local file-only game without either cannot be present in the public catalog.
func (s *Service) remoteRecommendationIDs(ids []string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		resolved := s.resolveIDLocked(id)
		g, ok := s.idx.game(resolved)
		if ok {
			if server, err := uuid.Parse(g.ServerID); err == nil {
				out = append(out, server.String())
				continue
			}
			if value, err := strconv.ParseInt(g.ExternalIDs.IGDB, 10, 64); err == nil && value > 0 {
				out = append(out, "igdb:"+strconv.FormatInt(value, 10))
				continue
			}
			if value, err := strconv.ParseInt(g.ExternalIDs.Steam, 10, 64); err == nil && value > 0 {
				out = append(out, "steam:"+strconv.FormatInt(value, 10))
				continue
			}
		}
		if parsed, err := uuid.Parse(resolved); err == nil {
			out = append(out, parsed.String())
		}
	}
	return mergeIDs(out)
}
