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
	out := make([]RecentUnlock, 0, limit)
	for gameID, rec := range owner.games {
		for key, at := range rec.Unlocked {
			if at.IsZero() {
				continue
			}
			item := RecentUnlock{GameID: gameID, Key: key, UnlockedAt: at}
			if len(out) == limit && !moreRecent(item, out[limit-1]) {
				continue
			}
			i := sort.Search(len(out), func(i int) bool { return moreRecent(item, out[i]) })
			if len(out) < limit {
				out = append(out, RecentUnlock{})
			}
			copy(out[i+1:], out[i:])
			out[i] = item
		}
	}
	for i, u := range out {
		schema := owner.games[u.GameID].Schema
		for j := len(schema) - 1; j >= 0; j-- {
			if schema[j].Key == u.Key {
				out[i].Name, out[i].Icon = schema[j].Name, schema[j].Icon
				break
			}
		}
	}
	s.mu.Unlock()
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

func moreRecent(a, b RecentUnlock) bool {
	if !a.UnlockedAt.Equal(b.UnlockedAt) {
		return a.UnlockedAt.After(b.UnlockedAt)
	}
	if a.GameID != b.GameID {
		return a.GameID < b.GameID
	}
	return a.Key < b.Key
}
