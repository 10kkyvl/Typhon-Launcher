package library

import "slices"

// ReferencedCatalogIDs lists the catalog ids the cards need a record of: the
// game of a PC card and the link of a console card.
//
//wails:ignore
func (s *Service) ReferencedCatalogIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, list := range [][]Game{s.games, s.archived} {
		for _, g := range list {
			if g.CanonicalGameID != "" {
				seen[g.CanonicalGameID] = true
			}
			if g.Emulation != nil && g.Emulation.CatalogGameID != "" {
				seen[g.Emulation.CatalogGameID] = true
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
