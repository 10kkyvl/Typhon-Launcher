package settings

import (
	"errors"
	"fmt"

	"typhon/internal/platform"
)

// UseProfile checks the target and applies OS changes before committing
// either service. A pending write must finish on the original path.
//
//wails:ignore
func (s *Service) UseProfile(path string, activate func() error) error {
	if !s.profileGate.TryLock() {
		return errors.New("settings: a save is in progress")
	}
	defer s.profileGate.Unlock()
	if path == s.path {
		return activate()
	}
	fresh, err := NewServiceAt(path)
	if err != nil {
		return err
	}
	s.mu.Lock()
	prev, next := s.current, fresh.current
	appliers := append([]func(Settings, Settings) error(nil), s.appliers...)
	s.mu.Unlock()
	for i, apply := range appliers {
		if err := apply(prev, next); err != nil {
			return undoAppliers(fmt.Errorf("apply profile settings: %w", err), appliers[:i], prev, next)
		}
	}
	if err := activate(); err != nil {
		return undoAppliers(err, appliers, prev, next)
	}
	s.mu.Lock()
	s.path, s.current = path, next
	s.version++
	subs := make([]func(Settings), 0, len(s.subs))
	for _, fn := range s.subs {
		subs = append(subs, fn)
	}
	s.mu.Unlock()
	platform.Emit(EventUpdated, next)
	for _, notify := range subs {
		notify(next)
	}
	return nil
}
