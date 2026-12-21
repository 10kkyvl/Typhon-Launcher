package account

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func rejectRequest(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	writeJSON(t, w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": CodeUnauthenticated}})
}

func TestConcurrentRejectionsClearOneCurrentSession(t *testing.T) {
	const token = "expired-fixture"
	entered := make(chan struct{}, 3)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong request owner")
		}
		entered <- struct{}{}
		<-release
		rejectRequest(t, w)
	}))
	defer srv.Close()
	defer unblock()
	store := &fakeStore{cred: Credential{Token: token}, present: true}
	s := startedService(t, store, srv.URL)
	seedProfile(t, s)
	s.bindSyncIdentity(token, sampleUser().ID)
	var events atomic.Int32
	s.OnSessionRejected(func() {
		events.Add(1)
		if _, _, err := s.sessionSnapshot(); !errors.Is(err, ErrNoCredential) {
			t.Errorf("credential still present at notification: %v", err)
		}
		if s.SyncAccountID(token) != "" || s.currentProfile().User.ID != "" {
			t.Error("stale owner at notification")
		}
	})
	results := make(chan error, 3)
	for _, call := range []func() (CurrentUser, error){s.GetCurrentUser, s.RemoveAvatar, s.GetCurrentUser} {
		go func() { _, err := call(); results <- err }()
	}
	for range 3 {
		select {
		case <-entered:
		case <-time.After(4 * time.Second):
			t.Fatal("requests did not overlap")
		}
	}
	unblock()
	for range 3 {
		select {
		case err := <-results:
			if !errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), token) {
				t.Errorf("rejection not propagated safely: %T", err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("rejection blocked, possibly in the callback")
		}
	}
	if _, present := store.snapshot(); present || store.deletes != 1 || events.Load() != 1 {
		t.Errorf("present=%t deletes=%d events=%d", present, store.deletes, events.Load())
	}
	if _, err := os.Stat(s.profilePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale profile on disk: %v", err)
	}
}

func TestRejectionRequiresTheRespondingSession(t *testing.T) {
	for _, op := range []string{"bootstrap", "invalid password", "no header", "redirect", "proxy", "forbidden", "offline", "override", "late", "vault failure"} {
		t.Run(op, func(t *testing.T) {
			store := &fakeStore{cred: Credential{Token: "first"}, present: true}
			var credentials CredentialStore = store
			if op == "override" {
				t.Setenv("TYPHON_API_TOKEN", "override")
				credentials = envCredentialStore{inner: store}
			}
			if op == "vault failure" {
				store.delErr = errors.New("vault locked")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch op {
				case "invalid password":
					writeJSON(t, w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": CodeInvalidLogin}})
					return
				case "redirect":
					if r.URL.Path != "/other" {
						http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
						return
					}
				case "proxy":
					w.Header().Set("WWW-Authenticate", `Basic realm="proxy"`)
				case "forbidden":
					w.WriteHeader(http.StatusForbidden)
					return
				case "offline":
					w.WriteHeader(http.StatusBadGateway)
					return
				case "late":
					if err := store.Save(Credential{Token: "second"}); err != nil {
						t.Error(err)
					}
				}
				rejectRequest(t, w)
			}))
			defer srv.Close()
			s := startedService(t, credentials, srv.URL)
			seedProfile(t, s)
			var events atomic.Int32
			s.OnSessionRejected(func() { events.Add(1) })
			switch op {
			case "bootstrap", "override":
				state, err := s.Bootstrap()
				if err != nil || state.Status != StatusUnauthenticated {
					t.Fatalf("bootstrap = %q, %v", state.Status, err)
				}
			case "no header":
				if _, err := s.Login(LoginInput{Identifier: "fixture", Password: "invalid"}); err == nil {
					t.Fatal("invalid login succeeded")
				}
			case "invalid password":
				if err := s.DeleteAccount("invalid"); err == nil || errors.Is(err, ErrUnauthorized) {
					t.Fatalf("wrong password mapped to session loss: %v", err)
				}
			default:
				if _, err := s.GetCurrentUser(); err == nil {
					t.Fatal("failed request succeeded")
				}
			}
			cred, present := store.snapshot()
			if op == "bootstrap" {
				if present || events.Load() != 1 {
					t.Errorf("bootstrap present=%t, events=%d", present, events.Load())
				}
				return
			}
			want := "first"
			if op == "late" {
				want = "second"
			}
			if !present || cred.Token != want || events.Load() != 0 || s.currentProfile().User.ID == "" {
				t.Errorf("an unrelated or unconfirmed rejection changed the account, present=%t events=%d", present, events.Load())
			}
		})
	}
}
