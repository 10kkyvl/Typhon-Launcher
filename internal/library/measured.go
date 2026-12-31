package library

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// UpdateMeasuredSize stores a size taken by a later measurement of the game's
// install folder. The size was measured for installDir; when the game has been
// moved since, the number describes a folder it no longer lives in and is
// dropped. It reports whether the record changed.
//
//wails:ignore
func (s *Service) UpdateMeasuredSize(id, installDir string, size int64, unknown bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos := -1
	for i := range s.games {
		if s.games[i].ID == id {
			pos = i
			break
		}
	}
	if pos < 0 {
		return false, errNotFound
	}
	previous := s.games[pos]
	next := previous
	// The folder of an image holds whatever else the user keeps there.
	if previous.InstallDir != installDir || previous.Emulation != nil {
		return false, nil
	}
	if previous.SizeBytes == size && previous.SizeUnknown == unknown {
		return false, nil
	}
	next.SizeBytes = size
	next.SizeUnknown = unknown
	if err := s.replaceGameLocked(&s.games[pos], next); err != nil {
		return false, err
	}
	slog.Info("game size updated", "id", id, "bytes", size, "unknown", unknown)
	s.emitUpdated()
	return true, nil
}

// SizeMeasurement pairs a known folder size with the installation the walk saw.
type SizeMeasurement struct {
	ID, InstallDir  string
	InstalledAt     time.Time
	PreviousBytes   int64
	PreviousUnknown bool
	Bytes           int64
}

// UpdateMeasuredSizes saves the completed walk once. Missing games and failed
// writes remain per-game warnings. Cancellation stops the walk until the
// atomic save starts.
//
//wails:ignore
func (s *Service) UpdateMeasuredSizes(ctx context.Context, sizes []SizeMeasurement) (map[string]error, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	byID := make(map[string]*Game, len(s.games))
	for i := range s.games {
		g := &s.games[i]
		byID[g.ID] = g
	}
	failed := make(map[string]error)
	var changes []int
	for i, m := range sizes {
		g := byID[m.ID]
		if g == nil {
			failed[m.ID] = errNotFound
			continue
		}
		if g.Uninstalled || g.Emulation != nil || g.InstallDir != m.InstallDir || !g.InstalledAt.Equal(m.InstalledAt) {
			continue
		}
		// An update or a newer measurement can win while the walk is running.
		if g.SizeBytes != m.PreviousBytes || g.SizeUnknown != m.PreviousUnknown {
			continue
		}
		if g.SizeUnknown || g.SizeBytes != m.Bytes {
			changes = append(changes, i)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return failed, nil
	}
	for _, i := range changes {
		m := sizes[i]
		g := byID[m.ID]
		g.SizeBytes, g.SizeUnknown = m.Bytes, false
	}
	if err := s.persist(); err != nil {
		saveErr := fmt.Errorf("save library: %w", err)
		for _, i := range changes {
			m := sizes[i]
			g := byID[m.ID]
			g.SizeBytes, g.SizeUnknown = m.PreviousBytes, m.PreviousUnknown
			failed[m.ID] = saveErr
		}
		return failed, nil
	}
	s.emitUpdated()
	return failed, nil
}
