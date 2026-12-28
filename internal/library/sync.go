package library

import (
	"fmt"
	"time"
)

type SyncGame struct {
	CanonicalGameID string
	PlaytimeSeconds int64
	SnapshotSeconds *int64
	LastPlayed      *time.Time
	Owned           bool
	Favorite        bool
	FavoriteAt      *time.Time
	Status          string
	StatusAt        *time.Time
	CompletedAt     *time.Time
	Hidden          bool
	HiddenAt        *time.Time
}

//wails:ignore
func (s *Service) SyncSnapshot() []SyncGame {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SyncGame, 0, len(s.games))
	for i := range s.games {
		if s.games[i].CanonicalGameID == "" {
			continue
		}
		item := SyncGame{
			CanonicalGameID: s.games[i].CanonicalGameID,
			PlaytimeSeconds: s.games[i].PlaytimeSeconds,
			Owned:           s.games[i].Owned,
			Favorite:        s.games[i].Favorite,
			Status:          s.games[i].Status,
			Hidden:          s.games[i].Hidden,
		}
		if s.games[i].HiddenAt != nil {
			t := *s.games[i].HiddenAt
			item.HiddenAt = &t
		}
		if s.games[i].LastPlayed != nil {
			t := *s.games[i].LastPlayed
			item.LastPlayed = &t
		}
		if s.games[i].StatusAt != nil {
			t := *s.games[i].StatusAt
			item.StatusAt = &t
		}
		if s.games[i].CompletedAt != nil {
			t := *s.games[i].CompletedAt
			item.CompletedAt = &t
		}
		if s.games[i].FavoriteAt != nil {
			t := *s.games[i].FavoriteAt
			item.FavoriteAt = &t
		}
		out = append(out, item)
	}
	return out
}

//wails:ignore
func (s *Service) ApplySync(items []SyncGame) error {
	for _, item := range items {
		if item.CanonicalGameID == "" {
			return errEmptyCanonicalGameID
		}
	}

	s.mu.Lock()
	defer s.unlockAndNotify()

	previous := append([]Game(nil), s.games...)
	changed := false
	// Match the exact card first. A related edition can appear earlier in
	// the library, and a full catalog search for every item is quadratic.
	exact := make(map[string]int, len(s.games))
	for i := range s.games {
		id := s.games[i].CanonicalGameID
		if _, seen := exact[id]; !seen && id != "" {
			exact[id] = i
		}
	}
	for _, item := range items {
		i, ok := exact[item.CanonicalGameID]
		if !ok && s.sameCanonical != nil {
			// Old IDs can still resolve through catalog redirects.
			for j := range s.games {
				if s.sameCanonicalLocked(s.games[j].CanonicalGameID, item.CanonicalGameID) {
					i, ok = j, true
					break
				}
			}
		}
		if !ok {
			continue
		}
		total := item.PlaytimeSeconds
		// A session can finish while the snapshot is on the wire. Its
		// seconds still belong to this device on the next exchange.
		if before := item.SnapshotSeconds; before != nil && s.games[i].PlaytimeSeconds > *before {
			total += s.games[i].PlaytimeSeconds - *before
		}
		if total > s.games[i].PlaytimeSeconds {
			s.games[i].PlaytimeSeconds = total
			changed = true
		}
		merged := laterOf(s.games[i].LastPlayed, item.LastPlayed)
		if !sameTime(s.games[i].LastPlayed, merged) {
			if merged != nil {
				t := *merged
				merged = &t
			}
			s.games[i].LastPlayed = merged
			changed = true
		}
		// Ownership authorizes local file deletion; it never comes from sync.
		if item.StatusAt != nil && ValidStatus(item.Status) && (s.games[i].StatusAt == nil || item.StatusAt.After(*s.games[i].StatusAt)) {
			t := *item.StatusAt
			s.games[i].Status = item.Status
			s.games[i].StatusAt = &t
			s.games[i].CompletedAt = syncedCompletedAt(item.Status, item.CompletedAt, s.now())
			changed = true
		}
		if item.FavoriteAt != nil && (s.games[i].FavoriteAt == nil || item.FavoriteAt.After(*s.games[i].FavoriteAt)) {
			t := *item.FavoriteAt
			s.games[i].Favorite = item.Favorite
			s.games[i].FavoriteAt = &t
			changed = true
		}
		if item.HiddenAt != nil && (s.games[i].HiddenAt == nil || item.HiddenAt.After(*s.games[i].HiddenAt)) {
			t := *item.HiddenAt
			s.games[i].Hidden = item.Hidden
			s.games[i].HiddenAt = &t
			changed = true
		}
	}

	if !changed {
		return nil
	}
	if err := s.persist(); err != nil {
		s.games = previous
		return fmt.Errorf("save library: %w", err)
	}
	s.emitUpdated()
	// Deliver just the committed visibility, even if several aliases
	// in the batch matched the same running game.
	for i := range s.games {
		if previous[i].Hidden != s.games[i].Hidden {
			s.queueVisibilityLocked(s.games[i])
		}
	}
	return nil
}

func laterOf(local, incoming *time.Time) *time.Time {
	switch {
	case local == nil && incoming == nil:
		return nil
	case local == nil:
		return incoming
	case incoming == nil:
		return local
	case incoming.After(*local):
		return incoming
	default:
		return local
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
