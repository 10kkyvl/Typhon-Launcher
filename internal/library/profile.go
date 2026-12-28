package library

import (
	"errors"
	"os"

	"typhon/internal/platform"
)

// HasSnapshot distinguishes a lost file from an intentionally empty library.
//
//wails:ignore
func (s *Service) HasSnapshot() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// UseProfile keeps the service and its subscribers alive, while switching
// every file and the rollback buffers together. A running game must finish
// in the library that started it.
//
//wails:ignore
func (s *Service) UseProfile(path string, commit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == path {
		if s.loadErr != nil {
			return s.loadErr
		}
		return commit()
	}
	if s.notices.draining || len(s.running)+len(s.starting)+len(s.relocating)+len(s.removing)+len(s.updating)+len(s.wrapping)+len(s.holds) != 0 {
		return errors.New("library: finish current work before switching profiles")
	}
	fresh, err := NewServiceAt(path)
	if err != nil {
		return err
	}
	if err := commit(); err != nil {
		return err
	}
	s.path, s.emulatedPath = fresh.path, fresh.emulatedPath
	s.excludedPath, s.collectionsPath = fresh.excludedPath, fresh.collectionsPath
	s.games, s.archived = fresh.games, fresh.archived
	s.excluded, s.collections = fresh.excluded, fresh.collections
	s.savedNative, s.savedEmulated = fresh.savedNative, fresh.savedEmulated
	s.confirming, s.loadErr = nil, nil
	s.emitUpdated()
	platform.Emit(EventCollections, s.collectionsCopyLocked())
	return nil
}
