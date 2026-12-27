package account

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

func TestLateProfileResponseKeepsCurrentSettings(t *testing.T) {
	for _, slow := range []string{"bootstrap", "remove avatar", "avatar download", "login avatar download", "cache write failed"} {
		t.Run(slow, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			updated := sampleUser()
			updated.Profile = DefaultProfileSettings()
			updated.Profile.Visibility = VisibilityPrivate
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPatch:
					writeJSON(t, w, http.StatusOK, updated)
				case r.URL.Path == "/image.png":
					close(started)
					<-release
					if _, err := w.Write([]byte("\x89PNG\r\n\x1a\n")); err != nil {
						t.Error(err)
					}
				case slow == "avatar download" || slow == "login avatar download":
					prior := sampleUser()
					prior.AvatarURL = "http://" + r.Host + "/image.png"
					if slow == "login avatar download" {
						writeJSON(t, w, http.StatusOK, Session{Token: "second", User: prior})
						return
					}
					writeJSON(t, w, http.StatusOK, prior)
				default:
					close(started)
					<-release
					writeJSON(t, w, http.StatusOK, sampleUser())
				}
			}))
			defer srv.Close()
			defer resume()
			store := &fakeStore{cred: Credential{Token: "first"}, present: true}
			path := statePathFor(t)
			s := serviceAt(t, store, srv.URL, path)
			type result struct {
				user CurrentUser
				err  error
			}
			done := make(chan result, 1)
			go func() {
				if slow == "login avatar download" {
					user, err := s.Login(LoginInput{Identifier: updated.Username, Password: "test-password"})
					done <- result{user, err}
					return
				}
				if slow == "remove avatar" {
					user, err := s.RemoveAvatar()
					done <- result{user, err}
					return
				}
				state, err := s.Bootstrap()
				done <- result{state.User, err}
			}()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("the old request never reached the server")
			}
			cache := profilePathFrom(path)
			if slow == "cache write failed" {
				if err := os.Mkdir(cache, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			save := func() {
				t.Helper()
				user, err := s.UpdateProfile(Patch{Profile: &updated.Profile})
				if err != nil || user.Profile.Visibility != VisibilityPrivate {
					t.Fatalf("save returned visibility %q, error %v", user.Profile.Visibility, err)
				}
			}
			save()
			resume()
			late := <-done
			if slow == "cache write failed" {
				if late.err == nil || late.user.ID != "" {
					t.Errorf("late reply supplied an obsolete profile despite loss of the newer cache")
				}
				if _, err := os.Stat(cache); !os.IsNotExist(err) {
					t.Errorf("late request restored an obsolete profile after cache failure: %v", err)
				}
				save()
			} else if late.err != nil {
				t.Fatal(late.err)
			} else if late.user.Profile.Visibility != VisibilityPrivate {
				t.Errorf("late response would restore %q visibility in the UI", late.user.Profile.Visibility)
			}
			restarted := serviceAt(t, store, srv.URL, path)
			for _, current := range []*Service{s, restarted} {
				if got := current.CurrentProfileSettings().Visibility; got != VisibilityPrivate {
					t.Errorf("visibility = %q, want the saved setting in memory and after restart", got)
				}
			}
		})
	}
}

func TestProfileReadWhileSavingCannotUndoTheEdit(t *testing.T) {
	editing, reading, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	updated := sampleUser()
	updated.Profile = DefaultProfileSettings()
	updated.Profile.ShowStats = false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			close(editing)
			select {
			case <-reading:
			case <-release:
			}
			writeJSON(t, w, http.StatusOK, updated)
			return
		}
		close(reading)
		<-release
		writeJSON(t, w, http.StatusOK, sampleUser())
	}))
	defer srv.Close()
	defer resume()
	s := startedService(t, &fakeStore{cred: Credential{Token: "first"}, present: true}, srv.URL)
	saved := make(chan error, 1)
	go func() {
		_, err := s.UpdateProfile(Patch{Profile: &updated.Profile})
		saved <- err
	}()
	select {
	case <-editing:
	case <-time.After(3 * time.Second):
		t.Fatal("save did not start")
	}
	read := make(chan error, 1)
	go func() {
		_, err := s.Bootstrap()
		read <- err
	}()
	select {
	case err := <-saved:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read and save could not overlap")
	}
	resume()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if s.CurrentProfileSettings().ShowStats {
		t.Fatal("a read started during the save reset the saved statistics preference")
	}
}
