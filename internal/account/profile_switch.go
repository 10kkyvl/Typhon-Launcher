package account

import (
	"errors"
	"fmt"
)

// SetLocalProfile connects authentication to local storage before startup.
// The commit runs once, only after the target files have been validated.
//
//wails:ignore
func (s *Service) SetLocalProfile(selectProfile func(string, func() error) error) {
	s.useProfile = selectProfile
}

// LocalOwner identifies the files to open before background workers start.
// A handoff reads the cache again when its gate opens.
//
//wails:ignore
func (s *Service) LocalOwner() (string, error) {
	if errors.Is(s.stateError(), errNotStarted) {
		state, err := loadState(s.statePath)
		if err != nil || state.Guest {
			return "", err
		}
		profile, err := loadProfile(s.profilePath)
		return profile.User.ID, err
	}
	if s.isGuest() {
		return "", nil
	}
	return s.currentProfile().User.ID, nil
}

func (s *Service) withLocalProfile(id string, commit func() error) error {
	if s.useProfile == nil {
		return commit()
	}
	if err := s.useProfile(id, commit); err != nil {
		return fmt.Errorf("activate account files: %w", err)
	}
	return nil
}

// A delayed /me reply cannot switch the library after a newer login.
func (s *Service) activateSession(token, id string, epoch profileRevision) error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if s.useProfile != nil && s.SyncAccountID(token) != id {
		if epoch.session != s.profileEpoch.session {
			return ErrUnauthorized
		}
		current, err := s.token()
		if err != nil {
			return fmt.Errorf("check account credential: %w", err)
		}
		if current != token {
			return ErrUnauthorized
		}
		if err := s.withLocalProfile(id, func() error { return nil }); err != nil {
			return err
		}
	}
	s.bindSyncIdentity(token, id)
	return nil
}
