package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"typhon/internal/account"
	"typhon/internal/download"
	"typhon/internal/messaging"
	"typhon/internal/settings"
)

func TestRemoteControlSwitchesProfilesWithoutEditingThePreviousAccount(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer second" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	t.Setenv("TYPHON_API_URL", srv.URL)
	first := filepath.Join(t.TempDir(), "settings.json")
	second := filepath.Join(t.TempDir(), "settings.json")
	cfg, err := settings.NewServiceAt(first)
	if err != nil {
		t.Fatal(err)
	}
	other, err := settings.NewServiceAt(second)
	if err != nil {
		t.Fatal(err)
	}
	next := other.GetSettings()
	next.DiscordRemoteControl = true
	if err := other.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	token := ""
	stop, err := startRemoteControl(t.Context(), remoteControlDeps{
		installationID: "test-device",
		access:         account.SessionAccess{Token: func() (string, error) { return token, nil }},
		settings:       cfg, downloads: &download.Manager{}, messaging: &messaging.Service{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := cfg.UseProfile(second, func() error { token = "second"; return nil }); err != nil {
		t.Fatalf("signing into a profile with remote control enabled: %v", err)
	}
	if requests.Load() != 0 || !cfg.GetSettings().DiscordRemoteControl {
		t.Fatalf("profile change sent %d remote edits, enabled = %v", requests.Load(), cfg.GetSettings().DiscordRemoteControl)
	}
	next.DiscordRemoteControl = false
	if err := cfg.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	next.DiscordRemoteControl = true
	if err := cfg.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	if err := cfg.UseProfile(first, func() error { token = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if n := requests.Load(); n != 2 || cfg.GetSettings().DiscordRemoteControl {
		t.Fatalf("remote edits = %d, want only the two explicit changes", n)
	}
}
