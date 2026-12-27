package library

import (
	"log/slog"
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
