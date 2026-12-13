package download

import (
	"fmt"
	"slices"
)

// ReferencedGameIDs lists the catalog ids the downloads need a record of. It
// fails while the stored list is not read, before the start or after a failed
// one: the list in memory is not the player's then.
//
//wails:ignore
func (m *Manager) ReferencedGameIDs() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return nil, fmt.Errorf("%w: the downloads have not started", errStateUnread)
	}
	if m.loadErr != nil {
		return nil, fmt.Errorf("%w: %w", errStateUnread, m.loadErr)
	}
	seen := map[string]bool{}
	for _, d := range m.items {
		if d.Origin.GameID != "" {
			seen[d.Origin.GameID] = true
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}
