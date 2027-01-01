package account

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoginAndGuestRequireLocalProfileBeforePublishingSession(t *testing.T) {
	store := &fakeStore{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	s := startedService(t, store, srv.URL)
	blocked := errors.New("blocked profile")
	var active string
	s.SetLocalProfile(func(owner string, save func() error) error {
		if owner == "blocked" {
			return blocked
		}
		if err := save(); err != nil {
			return err
		}
		active = owner
		return nil
	})
	session := Session{Token: "first", User: sampleUser()}
	if _, err := s.saveSession(session); err != nil {
		t.Fatal(err)
	}
	session.Token = "second"
	session.User.ID = "blocked"
	if _, err := s.saveSession(session); !errors.Is(err, blocked) {
		t.Fatalf("switch: %v", err)
	}
	if tok, err := s.SessionToken(); err != nil || tok != "first" || active != "u1" || s.SyncAccountID(tok) != "u1" {
		t.Fatal("failed switch changed the active account")
	}
	if _, err := s.ContinueAsGuest(); err == nil || active != "u1" {
		t.Fatal("guest view left a live credential active")
	}
	if err := s.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ContinueAsGuest(); err != nil || active != "" {
		t.Fatalf("guest selected %q: %v", active, err)
	}
}

type inspectLoginStore struct {
	*fakeStore
	inspect func()
}

func (s *inspectLoginStore) Save(cred Credential) error {
	if err := s.fakeStore.Save(cred); err != nil {
		return err
	}
	s.inspect()
	return nil
}

func TestLoginCrashNeverPairsFreshCredentialWithPreviousCache(t *testing.T) {
	store := &inspectLoginStore{fakeStore: &fakeStore{present: true, cred: Credential{Token: "first"}}}
	s := startedService(t, store, "http://127.0.0.1")
	if err := s.setProfile(s.profileEpoch, cachedProfile{User: sampleUser()}); err != nil {
		t.Fatal(err)
	}
	store.inspect = func() {
		// Model a process exit just after the OS credential write, before
		// the new offline profile or avatar can have reached disk.
		cached, err := loadProfile(s.profilePath)
		if err != nil || cached.User.ID != "" {
			t.Errorf("credential write retained cached user %q, %v", cached.User.ID, err)
		}
	}
	session := Session{Token: "second", User: CurrentUser{ID: "u2", Username: "another"}}
	store.saveErr = errors.New("cannot persist credential")
	if _, err := s.saveSession(session); !errors.Is(err, store.saveErr) {
		t.Fatalf("save: %v", err)
	}
	if cached, err := loadProfile(s.profilePath); err != nil || cached.User.ID != "u1" {
		t.Fatal("failed sign-in lost the old profile")
	}
	store.saveErr = nil
	if _, err := s.saveSession(session); err != nil {
		t.Fatal(err)
	}
}
