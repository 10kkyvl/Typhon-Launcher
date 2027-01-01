package account

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"typhon/internal/handoffgate"
	"typhon/internal/storage"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func heldAccount(t *testing.T, store CredentialStore, path string) *Service {
	t.Helper()
	handoffgate.Arm()
	t.Cleanup(func() {
		handoffgate.Open()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
		defer cancel()
		if err := handoffgate.Settled(ctx); err != nil {
			t.Error(err)
		}
	})
	s, err := newService(store, "http://127.0.0.1:1", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestSuccessorCannotTouchTheOldSession(t *testing.T) {
	path := statePathFor(t)
	store := &fakeStore{present: true, cred: Credential{Token: "old"}}
	s := heldAccount(t, store, path)
	if !handoffgate.HeldBack("account") {
		t.Error("account started during overlap")
	}
	if _, err := s.Bootstrap(); !errors.Is(err, errNotStarted) {
		t.Errorf("bootstrap: %v", err)
	}
	if _, err := s.SessionToken(); !errors.Is(err, errNotStarted) {
		t.Errorf("shared token: %v", err)
	}
	if _, err := s.ContinueAsGuest(); !errors.Is(err, errNotStarted) {
		t.Errorf("guest: %v", err)
	}
	if err := s.Logout(); !errors.Is(err, errNotStarted) {
		t.Errorf("logout: %v", err)
	}
	if _, ok := store.snapshot(); !ok {
		t.Error("credential removed while the old launcher was alive")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("guest state touched: %v", err)
	}
}

func TestSuccessorLoadsTheLastAccountOfTheOldLauncher(t *testing.T) {
	path := statePathFor(t)
	store := &fakeStore{present: true, cred: Credential{Token: "old"}}
	cache := profilePathFrom(path)
	if err := storage.Save(cache, profileVersion, cachedProfile{User: sampleUser()}); err != nil {
		t.Fatal(err)
	}
	s := heldAccount(t, store, path)
	active, err := s.LocalOwner()
	if err != nil || active != sampleUser().ID {
		t.Fatalf("initial cached owner %q: %v", active, err)
	}
	s.SetLocalProfile(func(id string, commit func() error) error {
		active = id
		return commit()
	})
	// Last operations by the old process: sign out, clear the profile and become a guest.
	if err := store.Delete(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if err := storage.Save(path, stateVersion, state{Guest: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadBeforeGateOpens(t.Context()); err != nil {
		t.Fatal(err)
	}
	handoffgate.Open()
	if err := handoffgate.Settled(t.Context()); err != nil {
		t.Fatal(err)
	}
	login, err := s.Bootstrap()
	if err != nil || login.Status != StatusGuest {
		t.Fatalf("login: %s, %v", login.Status, err)
	}
	if active != "" {
		t.Fatalf("successor left the guest in account %q", active)
	}
	if got := s.currentProfile().User.ID; got != "" {
		t.Errorf("stale user: %s", got)
	}
	if err := s.Logout(); err != nil {
		t.Fatal(err)
	}
	next, err := loadState(path)
	if err != nil || next.Guest {
		t.Errorf("ordinary writes after gate: %+v, %v", next, err)
	}
}

func TestSuccessorRefusesChangesAfterAnUnreadableAccount(t *testing.T) {
	for _, name := range []string{"guest", "profile"} {
		t.Run(name, func(t *testing.T) {
			path := statePathFor(t)
			store := &fakeStore{present: true, cred: Credential{Token: "keep"}}
			s := heldAccount(t, store, path)
			broken := path
			if name == "profile" {
				broken = profilePathFrom(path)
			}
			if err := os.WriteFile(broken, []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := s.ReloadBeforeGateOpens(t.Context()); err == nil {
				t.Fatal("accepted corrupt account")
			}
			handoffgate.Open()
			if err := handoffgate.Settled(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Bootstrap(); err == nil {
				t.Error("bootstrapped unreadable account")
			}
			if _, err := s.ContinueAsGuest(); err == nil {
				t.Error("saved over unreadable account")
			}
			if err := s.Logout(); err == nil {
				t.Error("deleted unreadable account")
			}
			if _, ok := store.snapshot(); !ok {
				t.Fatal("credential deleted")
			}
			if b, err := os.ReadFile(broken); err != nil || string(b) != "{" {
				t.Fatalf("changed damaged state: %q, %v", b, err)
			}
		})
	}
}

func TestSuccessorHonorsGuestFlagBeforeOpeningTheLibrary(t *testing.T) {
	path := statePathFor(t)
	if err := storage.Save(profilePathFrom(path), profileVersion, cachedProfile{User: sampleUser()}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Save(path, stateVersion, state{Guest: true}); err != nil {
		t.Fatal(err)
	}
	s := heldAccount(t, &fakeStore{}, path)
	if id, err := s.LocalOwner(); err != nil || id != "" {
		t.Fatalf("guest preview used cached account %q: %v", id, err)
	}
	refused := errors.New("cannot activate target library")
	s.SetLocalProfile(func(id string, _ func() error) error {
		if id != "" {
			t.Fatalf("guest activation used cached account %q", id)
		}
		return refused
	})
	if err := s.ReloadBeforeGateOpens(t.Context()); !errors.Is(err, refused) {
		t.Fatalf("activation error = %v", err)
	}
	if _, err := s.SessionToken(); !errors.Is(err, refused) {
		t.Fatalf("session exposed after activation failed: %v", err)
	}
}
