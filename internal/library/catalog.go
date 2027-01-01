package library

import (
	"fmt"
	"log/slog"
	"strings"
)

func (s *Service) AddCatalogGame(canonicalGameID, title, cover string) (Game, error) {
	canonicalGameID = strings.TrimSpace(canonicalGameID)
	if canonicalGameID == "" {
		return Game{}, errEmptyCanonicalGameID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Game{}, errEmptyCatalogTitle
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.games {
		if s.sameCanonicalLocked(s.games[i].CanonicalGameID, canonicalGameID) {
			return s.games[i], nil
		}
	}

	game := Game{
		ID:              newID(),
		Title:           title,
		Cover:           cover,
		CanonicalGameID: canonicalGameID,
		Source:          SourceManaged,
		Uninstalled:     true,
	}
	s.games = append(s.games, game)
	if err := s.persist(); err != nil {
		s.games = s.games[:len(s.games)-1]
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	slog.Info("catalog game added", "id", game.ID, "title", game.Title)
	s.emitUpdated()
	return game, nil
}

//wails:ignore
func (s *Service) SetCanonicalIdentity(compare func(string, string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sameCanonical = compare
}
func (s *Service) sameCanonicalLocked(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return s.sameCanonical != nil && s.sameCanonical(a, b)
}

type SyncCard struct {
	CanonicalID string
	Aliases     []string
	Title       string
}

// AddSyncCards creates uninstalled placeholders. Never replace a local
// installation, including an existing card for another edition.
//
//wails:ignore
func (s *Service) AddSyncCards(cards []SyncCard) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := make(map[string]bool, len(s.games)+len(cards))
	for _, g := range s.games {
		known[g.CanonicalGameID] = true
	}
	var extra []Game
	for _, card := range cards {
		if strings.TrimSpace(card.CanonicalID) == "" {
			return errEmptyCanonicalGameID
		}
		if strings.TrimSpace(card.Title) == "" {
			return errEmptyCatalogTitle
		}
		exists := known[card.CanonicalID]
		for _, alias := range card.Aliases {
			exists = exists || known[alias]
		}
		if exists {
			continue
		}
		known[card.CanonicalID] = true
		extra = append(extra, Game{
			ID: newID(), Title: card.Title, CanonicalGameID: card.CanonicalID,
			Source: SourceManaged, Uninstalled: true,
		})
	}
	if len(extra) == 0 {
		return nil
	}
	before := len(s.games)
	s.games = append(s.games, extra...)
	if err := s.persist(); err != nil {
		s.games = s.games[:before]
		return fmt.Errorf("save library: %w", err)
	}
	s.emitUpdated()
	return nil
}
