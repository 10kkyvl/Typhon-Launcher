package achievements

import (
	"context"
	"sort"
	"time"
)

const recentMax = 50

// RecentUnlock is an unlocked achievement of any game. Name and Icon are empty
// while the game's achievement list has never been fetched; Title is empty for
// a game the library has no trace of.
type RecentUnlock struct {
	GameID     string    `json:"gameId"`
	Title      string    `json:"title"`
	Key        string    `json:"key"`
	Name       string    `json:"name"`
	Icon       string    `json:"icon"`
	UnlockedAt time.Time `json:"unlockedAt"`
}

// RecentUnlocks returns the latest unlocks across games, newest first, from
// what the store already holds: it starts no scan, fetches no list and writes
// nothing. The limit is held between 1 and 50. An unlock the game recorded
// without a time cannot be placed in the order and is left out.
func (s *Service) RecentUnlocks(limit int) ([]RecentUnlock, error) {
	limit = min(max(limit, 1), recentMax)

	s.mu.Lock()
	owner := s.store
	if err := s.store.broken; err != nil {
		s.mu.Unlock()
		return nil, err
	}
	out := []RecentUnlock{}
	for gameID, rec := range s.store.games {
		if len(rec.Unlocked) == 0 {
			continue
		}
		known := make(map[string]SchemaItem, len(rec.Schema))
		for _, item := range rec.Schema {
			known[item.Key] = item
		}
		for key, at := range rec.Unlocked {
			if at.IsZero() {
				continue
			}
			item := known[key]
			out = append(out, RecentUnlock{GameID: gameID, Key: key, Name: item.Name, Icon: item.Icon, UnlockedAt: at})
		}
	}
	s.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.UnlockedAt.Equal(b.UnlockedAt) {
			return a.UnlockedAt.After(b.UnlockedAt)
		}
		if a.GameID != b.GameID {
			return a.GameID < b.GameID
		}
		return a.Key < b.Key
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(out))
	seen := make(map[string]bool, len(out))
	for _, u := range out {
		if !seen[u.GameID] {
			seen[u.GameID] = true
			ids = append(ids, u.GameID)
		}
	}
	titles := s.games.Titles(ids)
	if owner != s.currentStore() {
		return nil, context.Canceled
	}
	for i := range out {
		out[i].Title = titles[out[i].GameID]
	}
	return out, nil
}
