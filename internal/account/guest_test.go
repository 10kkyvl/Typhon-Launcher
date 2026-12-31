package account

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func serviceAt(t *testing.T, store CredentialStore, baseURL, path string) *Service {
	t.Helper()
	s, err := newService(store, baseURL, path)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatalf("service startup: %v", err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("service shutdown: %v", err)
		}
	})
	return s
}

func TestContinueAsGuestSurvivesRestart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("guest mode must not call the backend, got %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "account.json")

	first := serviceAt(t, &fakeStore{}, srv.URL, path)
	state, err := first.ContinueAsGuest()
	if err != nil {
		t.Fatalf("ContinueAsGuest() error = %v", err)
	}
	if state.Status != StatusGuest {
		t.Fatalf("status = %q, want %q", state.Status, StatusGuest)
	}

	restarted := serviceAt(t, &fakeStore{}, srv.URL, path)
	state, err = restarted.Bootstrap()
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if state.Status != StatusGuest {
		t.Fatalf("status after restart = %q, want %q", state.Status, StatusGuest)
	}
	if state.User.ID != "" {
		t.Errorf("guest state carries a user: %+v", state.User)
	}
}

func TestBootstrapWithoutGuestMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	state, err := serviceAt(t, &fakeStore{}, srv.URL, filepath.Join(t.TempDir(), "account.json")).Bootstrap()
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if state.Status != StatusUnauthenticated {
		t.Fatalf("status = %q, want %q", state.Status, StatusUnauthenticated)
	}
}

func TestStoredCredentialWinsOverGuestMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusOK, sampleUser())
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "account.json")
	guest := serviceAt(t, &fakeStore{}, srv.URL, path)
	if _, err := guest.ContinueAsGuest(); err != nil {
		t.Fatalf("ContinueAsGuest() error = %v", err)
	}

	signedIn := serviceAt(t, &fakeStore{cred: Credential{Token: "tok"}, present: true}, srv.URL, path)
	state, err := signedIn.Bootstrap()
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if state.Status != StatusAuthenticated {
		t.Fatalf("status = %q, want %q", state.Status, StatusAuthenticated)
	}
}

func TestLeavingGuestModeClearsTheMarker(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, s *Service) error
	}{
		{
			name: "logout",
			run:  func(_ *testing.T, s *Service) error { return s.Logout() },
		},
		{
			name: "login",
			run: func(_ *testing.T, s *Service) error {
				_, err := s.Login(LoginInput{Identifier: "playerone", Password: "password"})
				return err
			},
		},
		{
			name: "register",
			run: func(_ *testing.T, s *Service) error {
				_, err := s.Register(RegisterInput{
					Email:       "player@example.com",
					Username:    "playerone",
					DisplayName: "Player One",
					Password:    "password",
				})
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case APIPrefix + "/auth/logout":
					w.WriteHeader(http.StatusNoContent)
				case APIPrefix + "/auth/register":
					writeSession(t, w, http.StatusCreated, "fresh-token")
				default:
					writeSession(t, w, http.StatusOK, "fresh-token")
				}
			}))
			defer srv.Close()

			path := filepath.Join(t.TempDir(), "account.json")
			store := &fakeStore{}
			s := serviceAt(t, store, srv.URL, path)
			if _, err := s.ContinueAsGuest(); err != nil {
				t.Fatalf("ContinueAsGuest() error = %v", err)
			}

			if err := tt.run(t, s); err != nil {
				t.Fatalf("%s error = %v", tt.name, err)
			}
			if s.isGuest() {
				t.Error("guest marker survived in memory")
			}

			restarted := serviceAt(t, &fakeStore{}, srv.URL, path)
			if restarted.isGuest() {
				t.Error("guest marker survived on disk")
			}
		})
	}
}

func TestLoginRefusesWhenGuestMarkerCannotBeCleared(t *testing.T) {
	var revoked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == APIPrefix+"/auth/logout" && r.Header.Get("Authorization") == "Bearer fresh-token" {
			revoked.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path != APIPrefix+"/auth/login" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		writeSession(t, w, http.StatusOK, "fresh-token")
	}))
	defer srv.Close()

	store := &fakeStore{}
	path := statePathFor(t)
	s := serviceAt(t, store, srv.URL, path)
	if _, err := s.ContinueAsGuest(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Login(LoginInput{Identifier: "playerone", Password: "password"}); err == nil {
		t.Fatal("Login() error = nil, want the state write failure")
	}
	if !s.isGuest() {
		t.Error("guest marker was cleared in memory despite the failed write")
	}
	if _, present := store.snapshot(); present {
		t.Error("credential was stored despite the guest marker write failure")
	}
	if !revoked.Load() {
		t.Error("issued session was not revoked")
	}
}

func TestFailedSessionActivationPreservesGuestMode(t *testing.T) {
	for _, failure := range []string{"missing owner", "blocked profile", "credential write"} {
		t.Run(failure, func(t *testing.T) {
			var revoked atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case APIPrefix + "/auth/register":
					user := sampleUser()
					if failure == "missing owner" {
						user.ID = ""
					}
					writeJSON(t, w, http.StatusCreated, Session{Token: "fresh", User: user})
				case APIPrefix + "/auth/logout":
					revoked.Store(r.Header.Get("Authorization") == "Bearer fresh")
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			store := &fakeStore{}
			if failure == "credential write" {
				store.saveErr = errors.New("credential rejected")
			}
			path := statePathFor(t)
			s := serviceAt(t, store, srv.URL, path)
			if _, err := s.ContinueAsGuest(); err != nil {
				t.Fatal(err)
			}
			s.SetLocalProfile(func(owner string, commit func() error) error {
				if owner == "" {
					t.Error("selected guest files for an authenticated session")
				}
				if failure == "blocked profile" {
					return errors.New("profile unavailable")
				}
				return commit()
			})
			if _, err := s.Register(RegisterInput{Username: "playerone"}); err == nil {
				t.Fatal("incomplete session was accepted")
			}
			if _, present := store.snapshot(); present || !revoked.Load() {
				t.Fatal("failed activation retained a credential or orphaned the new session")
			}
			for _, service := range []*Service{s, serviceAt(t, store, srv.URL, path)} {
				if state, err := service.Bootstrap(); err != nil || state.Status != StatusGuest {
					t.Fatalf("guest mode lost after activation failed: %q, %v", state.Status, err)
				}
			}
		})
	}
}

func TestLoginKeepsGuestMarkerWhenTheServerRejectsIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, http.StatusUnauthorized, map[string]any{
			"error": map[string]string{"code": "invalid_credentials"},
		})
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "account.json")
	s := serviceAt(t, &fakeStore{}, srv.URL, path)
	if _, err := s.ContinueAsGuest(); err != nil {
		t.Fatalf("ContinueAsGuest() error = %v", err)
	}

	if _, err := s.Login(LoginInput{Identifier: "playerone", Password: "wrong"}); err == nil {
		t.Fatal("Login() error = nil, want the server rejection")
	}
	if !s.isGuest() {
		t.Error("guest marker was cleared before the server accepted the login")
	}

	restarted := serviceAt(t, &fakeStore{}, srv.URL, path)
	if !restarted.isGuest() {
		t.Error("guest marker was persisted as cleared before the server accepted the login")
	}
}

func TestLoginKeepsGuestMarkerOnNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	unreachable := srv.URL
	srv.Close()

	path := filepath.Join(t.TempDir(), "account.json")
	s := serviceAt(t, &fakeStore{}, unreachable, path)
	if _, err := s.ContinueAsGuest(); err != nil {
		t.Fatalf("ContinueAsGuest() error = %v", err)
	}

	if _, err := s.Login(LoginInput{Identifier: "playerone", Password: "password"}); err == nil {
		t.Fatal("Login() error = nil, want the network failure")
	}
	if !s.isGuest() {
		t.Error("guest marker was cleared despite the login never reaching the server")
	}

	restarted := serviceAt(t, &fakeStore{}, unreachable, path)
	if !restarted.isGuest() {
		t.Error("guest marker was persisted as cleared despite the network failure")
	}
}

func TestLoadStateRejectsBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "account.json")
	if err := os.WriteFile(path, []byte("{ not json"), 0o600); err != nil {
		t.Fatalf("write broken state: %v", err)
	}

	if _, err := loadState(path); err == nil {
		t.Fatal("loadState() error = nil, want a parse error")
	}

	if _, err := newService(&fakeStore{}, "http://127.0.0.1:1", path); err == nil {
		t.Fatal("newService() error = nil, want it to refuse to start on a broken state file")
	}
}

func TestLoadStateTreatsMissingFileAsEmpty(t *testing.T) {
	loaded, err := loadState(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatalf("loadState() error = %v, want nil", err)
	}
	if loaded.Guest {
		t.Error("missing state file reported guest mode")
	}
}

func TestNewServiceRejectsEmptyStatePath(t *testing.T) {
	if _, err := newService(&fakeStore{}, "http://127.0.0.1:1", ""); err == nil {
		t.Fatal("newService() error = nil, want an error for an empty state path")
	}
}
