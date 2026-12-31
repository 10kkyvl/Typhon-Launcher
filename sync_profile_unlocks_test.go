package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/achievements"
	"typhon/internal/library"
	"typhon/internal/playlog"
	"typhon/internal/storage"
)

type profileUnlocks struct {
	switchAccount func() error
}

func (*profileUnlocks) Lookup(string) (achievements.GameRef, bool, error) {
	return achievements.GameRef{AppID: "620"}, true, nil
}

func (*profileUnlocks) Titles([]string) map[string]string { return nil }

func (p *profileUnlocks) Schema(context.Context, string, string) ([]achievements.SchemaItem, error) {
	if p.switchAccount == nil {
		return nil, achievements.ErrNoSchema
	}
	if err := p.switchAccount(); err != nil {
		return nil, err
	}
	return []achievements.SchemaItem{{Key: "first", Name: "Old title"}}, nil
}

func testProfileUnlocks(t *testing.T, dir string, source *profileUnlocks) *achievements.Service {
	t.Helper()
	svc, err := achievements.New(achievements.Config{
		ConfigDir: dir, Games: source, Schema: source, Language: func() string { return "en" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestProfileSwitchIsolatesRecentUnlocksAndLateSchema(t *testing.T) {
	first, guest := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(first, "achievements.json")
	must(storage.Save(path, 1, map[string]any{"games": map[string]any{"same": map[string]any{
		"appId": "620", "scannedAt": time.Now(), "unlocked": map[string]time.Time{"first": time.Now()},
	}}}))
	lib, err := library.NewServiceAt(filepath.Join(first, "library.json"))
	must(err)
	log, err := playlog.NewServiceAt(filepath.Join(first, "playlog.json"))
	must(err)
	source := &profileUnlocks{}
	svc := testProfileUnlocks(t, first, source)
	adapter := syncLibrary{svc: lib, log: log, unlocks: svc}
	selectDir := func(dir string) error {
		return adapter.UseProfile(dir, func() error { return nil })
	}
	refused := errors.New("credential refused")
	if err := adapter.UseProfile(guest, func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("profile activation: %v", err)
	}
	before, err := svc.RecentUnlocks(8)
	must(err)
	if len(before) != 1 || before[0].Key != "first" {
		t.Fatal("failed sign-in lost the active account's achievements")
	}
	source.switchAccount = func() error { return selectDir(guest) }
	_, err = svc.GameAchievements(t.Context(), "same")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("returned a view from the previous account: %v", err)
	}
	got, err := svc.RecentUnlocks(8)
	must(err)
	if len(got) != 0 {
		t.Errorf("guest received another account's achievements: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(guest, "achievements.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("late reply wrote to the guest cache: %v", err)
	}
	must(selectDir(first))
	got, err = svc.RecentUnlocks(8)
	must(err)
	if len(got) != 1 || got[0].Key != "first" || got[0].Name != "" {
		t.Fatalf("previous account's achievements after return: %+v", got)
	}
}
