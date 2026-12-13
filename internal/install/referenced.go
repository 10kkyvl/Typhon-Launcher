package install

import (
	"fmt"
	"slices"
)

// ReferencedGameIDs lists the catalog ids the installs need a record of. It
// fails while the stored list is not read, before the start or after a failed
// one: the list in memory is not the player's then.
//
//wails:ignore
func (s *Service) ReferencedGameIDs() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil {
		return nil, fmt.Errorf("%w: %w", errStoreNotLoaded, errNotStarted)
	}
	if s.loadErr != nil {
		return nil, fmt.Errorf("%w: %w", errStoreNotLoaded, s.loadErr)
	}
	seen := map[string]bool{}
	for _, item := range s.items {
		if item.Origin.GameID != "" {
			seen[item.Origin.GameID] = true
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}
