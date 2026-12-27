package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"typhon/internal/storage"
	"typhon/internal/uierr"
)

func (s *Service) loadRecommendations() error {
	path := s.recommendationPath
	if path == "" {
		return errors.New("recommendation path unavailable")
	}
	var state recommendationState
	err := storage.Load(path, recommendationVersion, nil, &state)
	if err != nil {
		// A missing preferences file is the expected first-run state.
		if errors.Is(err, fs.ErrNotExist) {
			s.preferences = defaultRecommendationPreferences()
			s.preferencesGen++
			return nil
		}
		return fmt.Errorf("load recommendation preferences: %w", err)
	}
	s.preferences = sanitizeRecommendationPreferences(state.Preferences)
	s.preferencesGen++
	return nil
}

func defaultRecommendationPreferences() RecommendationPreferences {
	return RecommendationPreferences{DefaultSort: "", HideNotInterested: true}
}

func sanitizeRecommendationPreferences(p RecommendationPreferences) RecommendationPreferences {
	if !validRecommendationSort(p.DefaultSort) {
		p.DefaultSort = ""
	}
	p.Genre = strings.TrimSpace(p.Genre)
	p.Platform = strings.TrimSpace(p.Platform)
	p.Kind = strings.TrimSpace(p.Kind)
	p.Compat = strings.TrimSpace(p.Compat)
	seen := map[string]bool{}
	ids := make([]string, 0, len(p.NotInterested))
	for _, id := range p.NotInterested {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	p.NotInterested = ids
	return p
}

func validRecommendationSort(sortName string) bool {
	switch sortName {
	case "", "auto", "for-you", "popular", "rating", "year", "newest", "title", "added":
		return true
	default:
		return false
	}
}

// GetRecommendationPreferences returns a defensive copy.
func (s *Service) GetRecommendationPreferences() RecommendationPreferences {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.preferences
	p.NotInterested = append([]string(nil), p.NotInterested...)
	return p
}

func (s *Service) SaveRecommendationPreferences(p RecommendationPreferences) error {
	if !validRecommendationSort(p.DefaultSort) {
		return errInvalidRecommendationSort
	}
	s.mu.Lock()
	if s.recommendationLoadErr != nil {
		s.mu.Unlock()
		return uierr.Wrap("catalog.recommendation_save_failed", s.recommendationLoadErr)
	}
	previous := s.preferences
	// Dismissals have their own mutation API. Keeping the stored list here
	// prevents a stale preferences response from undoing a newer decision.
	p.NotInterested = append([]string(nil), previous.NotInterested...)
	p = sanitizeRecommendationPreferences(p)
	s.preferences = p
	s.preferencesGen++
	err := storage.Save(s.recommendationPath, recommendationVersion, recommendationState{Preferences: p})
	if err != nil {
		s.preferences = previous
		s.preferencesGen++
	}
	s.mu.Unlock()
	if err != nil {
		return uierr.Wrap("catalog.recommendation_save_failed", err)
	}
	return nil
}

func (s *Service) recommendationCatalogIDLocked(id string) string {
	if id == "" {
		return ""
	}
	canonical := s.resolveIDLocked(id)
	if canonical != "" && canonical != id {
		return canonical
	}
	for _, game := range s.games {
		if game.ID == id || game.ServerID == id {
			return game.ID
		}
	}
	return id
}

// SetNotInterested is idempotent and persists before exposing the change in
// memory. The caller can pass false to undo the decision.
func (s *Service) SetNotInterested(gameID string, on bool) error {
	gameID = strings.TrimSpace(gameID)
	if gameID == "" {
		return errEmptyRecommendationID
	}
	s.mu.Lock()
	if s.recommendationLoadErr != nil {
		err := s.recommendationLoadErr
		s.mu.Unlock()
		return uierr.Wrap("catalog.recommendation_save_failed", err)
	}
	if canonical := s.recommendationCatalogIDLocked(gameID); canonical != "" {
		gameID = canonical
	}
	previous := s.preferences
	next := previous
	next.NotInterested = append([]string(nil), previous.NotInterested...)
	if on {
		found := false
		for _, id := range next.NotInterested {
			if s.recommendationCatalogIDLocked(id) == gameID {
				found = true
				break
			}
		}
		if !found {
			next.NotInterested = append(next.NotInterested, gameID)
		}
	} else {
		kept := next.NotInterested[:0]
		for _, id := range next.NotInterested {
			if s.recommendationCatalogIDLocked(id) != gameID {
				kept = append(kept, id)
			}
		}
		next.NotInterested = kept
	}
	next = sanitizeRecommendationPreferences(next)
	s.preferences = next
	s.preferencesGen++
	err := storage.Save(s.recommendationPath, recommendationVersion, recommendationState{Preferences: next})
	if err != nil {
		s.preferences = previous
		s.preferencesGen++
	}
	s.mu.Unlock()
	if err != nil {
		return uierr.Wrap("catalog.recommendation_save_failed", err)
	}
	return nil
}
