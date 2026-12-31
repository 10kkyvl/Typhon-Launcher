package catalog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"

	"typhon/internal/storage"
)

const compactBackupSuffix = ".before-compact"

type CompactResult struct {
	Removed int
	Kept    int
	Backup  string
}

// TrackStartupProvisions keeps matches returned to a scan or sync while
// the startup trim collects references. The library may have reported its
// IDs before it received the match. End tracking even on a skipped trim.
//
//wails:ignore
func (s *Service) TrackStartupProvisions() func() {
	s.mu.Lock()
	s.startupProvisions = make(map[string]bool)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.startupProvisions = nil
		s.mu.Unlock()
	}
}

//wails:ignore
func (s *Service) Compact(ctx context.Context, referenced []string) (CompactResult, error) {
	if err := ctx.Err(); err != nil {
		return CompactResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.recommendationLoadErr != nil {
		return CompactResult{}, fmt.Errorf("recommendation preferences unavailable, not compacting: %w", s.recommendationLoadErr)
	}

	keep := s.keptIDsLocked(referenced)
	retain := func(g *Game) bool {
		return s.startupProvisions[g.ID] || keepGame(g, keep)
	}
	// The common startup pass keeps everything. Count first so it never
	// allocates a second catalog, even for the duration of a no-op trim.
	removed := 0
	for i := range s.games {
		if !retain(&s.games[i]) {
			removed++
		}
	}
	if removed == 0 {
		return CompactResult{Kept: len(s.games)}, nil
	}
	if s.gamesPath == "" {
		return CompactResult{}, errors.New("catalog path unavailable")
	}
	backup, err := s.backupGamesLocked()
	if err != nil {
		return CompactResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return CompactResult{}, err
	}

	previous := s.games
	kept := make([]Game, 0, len(previous)-removed)
	for i := range previous {
		if retain(&previous[i]) {
			kept = append(kept, previous[i])
		}
	}
	s.games = kept
	s.rebuildLocked()
	if err := s.persistGamesLocked(); err != nil {
		s.games = previous
		s.rebuildLocked()
		return CompactResult{}, err
	}
	slog.Info("catalog compacted", "removed", removed, "kept", len(kept), "backup", backup)
	return CompactResult{Removed: removed, Kept: len(kept), Backup: backup}, nil
}

// MetadataOwners lists durable identities, including redirects and server
// keys. Preview-only search results do not own installed media.
//
//wails:ignore
func (s *Service) MetadataOwners() map[string]ExternalIDs {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]ExternalIDs, len(s.idx.byID))
	for _, g := range s.games {
		out[g.ID] = g.ExternalIDs
		if g.ServerID != "" {
			if _, ok := out[g.ServerID]; !ok {
				out[g.ServerID] = g.ExternalIDs
			}
		}
	}
	for id := range s.redirects {
		if _, ok := out[id]; !ok {
			out[id] = ExternalIDs{}
		}
	}
	return out
}

func (s *Service) keptIDsLocked(referenced []string) map[string]bool {
	keep := make(map[string]bool, len(referenced)+2*len(s.redirects)+len(s.overrides)+len(s.preferences.NotInterested))
	for _, id := range referenced {
		keep[id] = true
	}
	for from, to := range s.redirects {
		keep[from] = true
		keep[to] = true
	}
	for _, o := range s.overrides {
		keep[o.GameID] = true
	}
	for _, id := range s.preferences.NotInterested {
		keep[id] = true
	}
	return keep
}

func keepGame(g *Game, keep map[string]bool) bool {
	if g.MetadataUpdatedAt != nil || keep[g.ID] || keep[g.ServerID] {
		return true
	}
	if g.ServerID == "" {
		return !g.Provisional || !g.ExternalIDs.empty()
	}
	return false
}

func (s *Service) backupGamesLocked() (string, error) {
	path := s.gamesPath + compactBackupSuffix
	_, err := os.Stat(path)
	if err == nil {
		return path, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("inspect catalog backup: %w", err)
	}
	if len(s.changes.Rows) > 0 {
		if err := storage.SaveList(path, gamesVersion, s.games); err != nil {
			return "", fmt.Errorf("write catalog backup: %w", err)
		}
		return path, nil
	}
	raw, err := os.ReadFile(s.gamesPath)
	if err != nil {
		return "", fmt.Errorf("read catalog for backup: %w", err)
	}
	if err := storage.WriteAtomicInExistingDir(path, raw); err != nil {
		return "", fmt.Errorf("write catalog backup: %w", err)
	}
	return path, nil
}
