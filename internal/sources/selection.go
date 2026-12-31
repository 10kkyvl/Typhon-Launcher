package sources

import (
	"context"
	"sort"
)

// Copy just the requested rows under the lock. A concurrent refresh can
// replace fields while a caller is sorting or grouping its snapshot.
type releaseSelection struct {
	rows  map[string][]*Release
	names map[string]string
}

func (s *Service) selectReleases(ctx context.Context, ids []string) releaseSelection {
	found := releaseSelection{rows: make(map[string][]*Release), names: make(map[string]string)}
	if len(ids) == 0 || ctx.Err() != nil {
		return found
	}
	var owners map[string][]string
	if s.catalog != nil {
		owners = s.catalog.ReleaseOwners(ids)
	} else {
		owners = make(map[string][]string, len(ids))
		for _, id := range ids {
			if id != "" {
				owners[id] = []string{id}
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.releases {
		for i, r := range list {
			if i%512 == 0 && ctx.Err() != nil {
				return found
			}
			if r.Ignored || r.CanonicalGameID == nil {
				continue
			}
			targets := owners[*r.CanonicalGameID]
			if len(targets) == 0 {
				continue
			}
			snapshot := *r
			if _, ok := found.names[r.SourceID]; !ok {
				found.names[r.SourceID] = s.sourceNameLocked(r.SourceID)
			}
			for _, id := range targets {
				found.rows[id] = append(found.rows[id], &snapshot)
			}
		}
	}
	return found
}

//wails:ignore
func (s *Service) ReleaseGroupsFor(ctx context.Context, ids []string) map[string][]ReleaseGroup {
	selected := s.selectReleases(ctx, ids)
	groups := make(map[string][]ReleaseGroup, len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			return nil
		}
		rows := selected.rows[id]
		sortReleases(rows, "")
		groups[id] = groupReleases(rows, func(source string) string { return selected.names[source] })
	}
	return groups
}

type ReleaseTarget struct{ ID, Title string }

// ReleasesForGames preserves the order of targets and the identity supplied
// by the caller, including the title fallback for legacy installations.
//
//wails:ignore
func (s *Service) ReleasesForGames(ctx context.Context, targets []ReleaseTarget) [][]Release {
	ids := make([]string, len(targets))
	for i, game := range targets {
		if ctx.Err() != nil {
			return nil
		}
		ids[i] = game.ID
		if game.ID == "" && game.Title != "" && s.catalog != nil {
			if match, ok := s.catalog.LookupByTitle(game.Title); ok {
				ids[i] = match.ID
			}
		}
	}
	selected := s.selectReleases(ctx, ids)
	lists := make([][]Release, len(ids))
	for i, id := range ids {
		if ctx.Err() != nil {
			return nil
		}
		rows := selected.rows[id]
		if len(rows) == 0 {
			continue
		}
		list := make([]Release, len(rows))
		for j, r := range rows {
			key := id
			list[j] = *r
			list[j].CanonicalGameID = &key
		}
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		lists[i] = list
	}
	return lists
}
