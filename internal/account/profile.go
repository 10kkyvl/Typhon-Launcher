package account

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"typhon/internal/storage"
)

const profileVersion = 1

type cachedProfile struct {
	User      CurrentUser `json:"user"`
	Avatar    AvatarImage `json:"avatar"`
	AvatarURL string      `json:"avatarUrl"`
}

func profilePathFrom(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "profile.json")
}

func loadProfile(path string) (cachedProfile, error) {
	var loaded cachedProfile
	err := storage.Load(path, profileVersion, nil, &loaded)
	if errors.Is(err, fs.ErrNotExist) {
		return cachedProfile{}, nil
	}
	if err != nil {
		return cachedProfile{}, err
	}
	loaded.User = withProfileDefaults(loaded.User)
	loaded.User.Frames = sanitizeFrames(loaded.User.Frames)
	return loaded, nil
}

func removeProfileFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", filepath.Base(path), err)
	}
	return nil
}

func (s *Service) currentProfile() cachedProfile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profile
}

// setProfile and forgetProfile both take profileMu before touching profile.json, so an
// epoch captured before a slow rememberProfile network call can never win a race against
// a forgetProfile that ran while that call was in flight (invariant IV.17).
func (s *Service) setProfile(epoch uint64, next cachedProfile) error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()

	s.mu.Lock()
	if epoch != s.profileEpoch {
		s.mu.Unlock()
		return nil
	}
	s.profile = next
	path := s.profilePath
	s.mu.Unlock()

	if err := storage.Save(path, profileVersion, next); err != nil {
		slog.Error("save cached profile", "error", err)
		s.mu.Lock()
		if epoch == s.profileEpoch {
			s.profile = cachedProfile{}
		}
		s.mu.Unlock()
		// Cache is derived state, not the source of truth (credential store), so a failed write degrades instead of failing the caller.
		if err := removeProfileFile(path); err != nil {
			return fmt.Errorf("discard stale profile cache: %w", err)
		}
		return nil
	}
	return nil
}

// Capture the generation with the credential before a request leaves.
// Only local credential changes and cache writes share profileMu. A slow
// logout, deletion or avatar request must never hold up another sign-in.
func (s *Service) sessionSnapshot() (Credential, uint64, error) {
	if err := s.stateError(); err != nil {
		return Credential{}, 0, err
	}
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	cred, err := s.store.Load()
	return cred, s.profileEpoch, err
}

func (s *Service) profileClient() (*Client, uint64) {
	cred, epoch, err := s.sessionSnapshot()
	c := *s.client
	c.token = func() (string, error) { return cred.Token, err }
	return &c, epoch
}

func (s *Service) saveSession(session Session) (uint64, error) {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if err := s.store.Save(Credential{Token: session.Token, Username: session.User.Username}); err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.profileEpoch++
	changed := s.profile.User.ID != "" && s.profile.User.ID != session.User.ID
	if changed {
		s.profile = cachedProfile{}
	}
	s.syncToken, s.syncUserID = "", ""
	s.mu.Unlock()
	s.bindSyncIdentity(session.Token, session.User.ID)
	if changed {
		if err := removeProfileFile(s.profilePath); err != nil {
			slog.Warn("discard the previous profile on account change", "error", err)
		}
	}
	return s.profileEpoch, nil
}

func (s *Service) forgetProfile() error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	return s.forgetProfileLocked()
}

func (s *Service) forgetProfileLocked() error {
	s.mu.Lock()
	s.profile = cachedProfile{}
	s.profileEpoch++
	s.syncToken, s.syncUserID = "", ""
	path := s.profilePath
	s.mu.Unlock()

	return removeProfileFile(path)
}

func (s *Service) rememberProfile(ctx context.Context, user CurrentUser, epoch uint64) error {
	s.mu.Lock()
	if s.profileEpoch != epoch {
		s.mu.Unlock()
		return nil
	}
	previous := s.profile
	s.mu.Unlock()

	next := cachedProfile{User: user}
	switch {
	case user.AvatarURL == "":
	case user.AvatarURL == previous.AvatarURL && previous.Avatar.Data != "":
		next.Avatar = previous.Avatar
		next.AvatarURL = previous.AvatarURL
	default:
		avatar, err := s.client.FetchAvatar(ctx, user.AvatarURL)
		// User is the primary record; a failed download must not keep showing a stale avatar under a new URL.
		if err != nil {
			slog.Warn("fetch avatar for offline cache", "error", err)
		} else {
			next.Avatar = avatar
			next.AvatarURL = user.AvatarURL
		}
	}

	return s.setProfile(epoch, next)
}

//wails:ignore
func (s *Service) SyncAccountID(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || token != s.syncToken {
		return ""
	}
	return s.syncUserID
}

// DurableAccountID is SyncAccountID that also answers while the backend is
// unreachable: for the stored credential it falls back to the user of the
// cached profile, which is dropped on sign-out and when the token is rejected.
//
//wails:ignore
func (s *Service) DurableAccountID(token string) string {
	// A sign-in replaces the credential before publishing its profile.
	// Never pair the new token with the previous account's offline cache.
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	if id := s.SyncAccountID(token); id != "" {
		return id
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.token()
	if err != nil || token == "" || current != token {
		return ""
	}
	return s.profile.User.ID
}

func (s *Service) bindSyncIdentity(token, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.token()
	if err != nil || current != token {
		return
	}
	s.syncToken, s.syncUserID = token, id
}
