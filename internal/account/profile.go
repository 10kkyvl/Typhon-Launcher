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

// Reads reflect the last confirmed edit at their start. A read overlapping
// an edit must never outrank it, even if the read left the launcher later.
type profileRevision struct {
	session, edit, request uint64
}

func (r profileRevision) stale(current profileRevision) bool {
	return r.session != current.session || r.edit < current.edit ||
		(r.edit == current.edit && r.request < current.request)
}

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
func (s *Service) setProfile(epoch profileRevision, next cachedProfile) error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()

	s.mu.Lock()
	if epoch.stale(s.profileEpoch) {
		s.mu.Unlock()
		return nil
	}
	s.profileEpoch = epoch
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
func (s *Service) sessionSnapshot() (Credential, profileRevision, error) {
	if err := s.stateError(); err != nil {
		return Credential{}, profileRevision{}, err
	}
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	cred, err := s.store.Load()
	s.nextProfileRequest++
	revision := s.profileEpoch
	revision.request = s.nextProfileRequest
	return cred, revision, err
}

func (s *Service) profileClient() (*Client, profileRevision) {
	cred, epoch, err := s.sessionSnapshot()
	c := *s.client
	c.token = func() (string, error) { return cred.Token, err }
	epoch.edit = epoch.request
	return &c, epoch
}

func (s *Service) saveSession(session Session) (profileRevision, error) {
	if session.User.ID == "" {
		return profileRevision{}, &Error{Code: CodeServer, cause: errors.New("session reply has no user id")}
	}
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	wasGuest := s.isGuest()
	previous := s.currentProfile()
	changed := previous.User.ID != "" && previous.User.ID != session.User.ID
	err := s.withLocalProfile(session.User.ID, func() error {
		if err := s.setGuest(false); err != nil {
			return err
		}
		// A crash between the OS credential write and the avatar download
		// must never leave the new token paired with the old offline user.
		if changed {
			if err := removeProfileFile(s.profilePath); err != nil {
				return fmt.Errorf("invalidate previous offline profile: %w", err)
			}
		}
		err := s.store.Save(Credential{Token: session.Token, Username: session.User.Username})
		if err != nil && changed {
			if restoreErr := storage.Save(s.profilePath, profileVersion, previous); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore previous offline profile: %w", restoreErr))
			}
		}
		return err
	})
	if err != nil {
		if wasGuest {
			err = errors.Join(err, s.setGuest(true))
		}
		return profileRevision{}, err
	}
	s.mu.Lock()
	s.profileEpoch = profileRevision{session: s.profileEpoch.session + 1}
	if changed {
		s.profile = cachedProfile{}
	}
	s.syncToken, s.syncUserID = "", ""
	s.mu.Unlock()
	s.bindSyncIdentity(session.Token, session.User.ID)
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
	s.profileEpoch = profileRevision{session: s.profileEpoch.session + 1}
	s.syncToken, s.syncUserID = "", ""
	path := s.profilePath
	s.mu.Unlock()

	return removeProfileFile(path)
}

// The UI replaces the entire user with each successful response.
func (s *Service) profileResult(ctx context.Context, user CurrentUser, epoch profileRevision) (CurrentUser, error) {
	if err := s.rememberProfile(ctx, user, epoch); err != nil {
		return CurrentUser{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch.session == s.profileEpoch.session && epoch.stale(s.profileEpoch) {
		if s.profile.User.ID == "" {
			return CurrentUser{}, &Error{Code: CodeServer, cause: errors.New("newer profile could not be cached")}
		}
		return s.profile.User, nil
	}
	return user, nil
}

func (s *Service) rememberProfile(ctx context.Context, user CurrentUser, epoch profileRevision) error {
	s.mu.Lock()
	if epoch.stale(s.profileEpoch) {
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
