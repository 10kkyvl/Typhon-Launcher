package catalog

// ReleaseOwners maps stored release IDs back to all requested game identities.
// A redirect can outlive the old catalog row, so AliasIDs alone is insufficient.
//
//wails:ignore
func (s *Service) ReleaseOwners(ids []string) map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	owners := make(map[string][]string, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		canonical := s.resolveIDLocked(id)
		if canonical == "" {
			canonical = id
		}
		owners[canonical] = append(owners[canonical], id)
		game, ok := s.idx.game(canonical)
		if !ok {
			continue
		}
		for _, pos := range s.sameGameCandidatesLocked(game) {
			other := s.games[pos].ID
			if other != canonical && s.redirects[other] == "" && s.sameGameLocked(other, canonical) {
				owners[other] = append(owners[other], id)
			}
		}
	}
	for old := range s.redirects {
		if aliases := owners[s.resolveIDLocked(old)]; len(aliases) > 0 {
			owners[old] = aliases
		}
	}
	return owners
}
