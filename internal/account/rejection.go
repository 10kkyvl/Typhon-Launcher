package account

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
)

const EventSessionRejected = "account:sessionRejected"

// SessionRejected tells each window to recheck its own account state.
// The notification never contains a token or user details.
type SessionRejected struct{}

// SessionRejector only receives the credential actually sent on the
// rejected request. The current session may have changed in flight.
type SessionRejector func(string)

func rejectedToken(resp *http.Response) string {
	if resp.StatusCode != http.StatusUnauthorized || resp.Request == nil || resp.Request.Response != nil {
		return ""
	}
	// A proxy challenge is not an answer from our bearer API.
	challenge := strings.Fields(resp.Header.Get("WWW-Authenticate"))
	if len(challenge) > 0 && !strings.EqualFold(challenge[0], "Bearer") {
		return ""
	}
	token, ok := strings.CutPrefix(resp.Request.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return token
}

func (reject SessionRejector) Observe(resp *http.Response) {
	if reject != nil {
		if token := rejectedToken(resp); token != "" {
			reject(token)
		}
	}
}

// OnSessionRejected is called after the rejected credential and the
// cached identity have been cleared. The callback can read session state.
//
//wails:ignore
func (s *Service) OnSessionRejected(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSessionRejected = fn
}

func (s *Service) rejectSession(token string) {
	if err := s.discardRejected(token, nil); err != nil {
		slog.Warn("discard rejected session", "error", err)
	}
}

func (s *Service) discardRejected(token string, epoch *uint64) error {
	s.profileMu.Lock()
	notify, err := s.discardRejectedLocked(token, epoch)
	s.profileMu.Unlock()
	if notify != nil {
		notify()
	}
	return err
}

func (s *Service) discardRejectedLocked(token string, epoch *uint64) (func(), error) {
	if token == "" || epoch != nil && s.profileEpoch.session != *epoch {
		return nil, nil
	}
	current, err := s.store.Load()
	if errors.Is(err, ErrNoCredential) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("check rejected credential: %w", err)
	}
	// An environment override masks an unrelated, still-valid vault entry.
	if current.Token != token || current.fromEnvironment {
		return nil, nil
	}
	if err := s.store.Delete(); err != nil {
		return nil, fmt.Errorf("discard rejected credential: %w", err)
	}

	// Even a failed cache unlink cannot restore a deleted credential.
	err = s.forgetProfileLocked()
	s.mu.Lock()
	if run := s.termsRun; run != nil && run.token == token {
		run.cancel()
	}
	notify := s.onSessionRejected
	s.mu.Unlock()
	if err != nil {
		return notify, fmt.Errorf("discard cached profile: %w", err)
	}
	return notify, nil
}
