package account

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// The old reply is already on its way when another login replaces the
// credential. Neither a cleanup nor a profile write belongs to that login.
func TestLateAccountResponseKeepsTheReplacementSession(t *testing.T) {
	for _, op := range []string{"delete", "logout", "expired", "bootstrap", "profile", "same user"} {
		t.Run(op, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			old := sampleUser()
			next := old
			next.DisplayName = "New session"
			if op != "same user" {
				next.ID = "user2"
				next.Username = "second"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == APIPrefix+"/auth/login" {
					writeJSON(t, w, http.StatusOK, Session{Token: "second", User: next})
					return
				}
				if r.Header.Get("Authorization") != "Bearer first" {
					t.Error("request did not belong to the original session")
				}
				close(entered)
				<-release
				switch op {
				case "logout", "delete":
					w.WriteHeader(http.StatusNoContent)
				case "expired":
					writeJSON(t, w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthenticated"}})
				default:
					writeJSON(t, w, http.StatusOK, old)
				}
			}))
			defer srv.Close()
			defer resume()
			store := &fakeStore{cred: Credential{Token: "first", Username: old.Username}, present: true}
			s := startedService(t, store, srv.URL)
			seedProfile(t, s)
			done := make(chan error, 1)
			go func() {
				var err error
				switch op {
				case "delete":
					err = s.DeleteAccount("test-password")
				case "logout":
					err = s.Logout()
				case "expired", "bootstrap":
					_, err = s.Bootstrap()
				default:
					_, err = s.RemoveAvatar()
				}
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("the initial request did not reach the server")
			}
			if _, err := s.Login(LoginInput{Identifier: next.Username, Password: "test-password"}); err != nil {
				t.Fatal(err)
			}
			resume()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if cred, present := store.snapshot(); !present || cred.Token != "second" || s.SyncAccountID("second") != next.ID {
				t.Error("late response discarded the new credential or sync identity")
			}
			saved, err := loadProfile(s.profilePath)
			if err != nil {
				t.Fatal(err)
			}
			for _, profile := range []cachedProfile{saved, s.currentProfile()} {
				if profile.User.ID != next.ID || profile.User.DisplayName != next.DisplayName {
					t.Errorf("late response replaced the new profile: id %q, display name %q", profile.User.ID, profile.User.DisplayName)
				}
			}
		})
	}
}
