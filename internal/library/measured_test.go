package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUpdateMeasuredSize(t *testing.T) {
	setup := func(t *testing.T) (*Service, Game) {
		t.Helper()
		service := mustServiceAt(t, filepath.Join(t.TempDir(), "library.json"))
		dir := t.TempDir()
		exe := filepath.Join(dir, "game.exe")
		if err := os.WriteFile(exe, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		game, err := service.RegisterInstalled(t.Context(), InstalledGame{Title: "Game", InstallDir: dir, Executable: exe})
		if err != nil {
			t.Fatal(err)
		}
		return service, game
	}

	t.Run("changed size is stored and persisted", func(t *testing.T) {
		service, game := setup(t)
		changed, err := service.UpdateMeasuredSize(game.ID, game.InstallDir, 777, false)
		if err != nil || !changed {
			t.Fatalf("UpdateMeasuredSize = %v, %v", changed, err)
		}
		got, err := service.Find(game.ID)
		if err != nil || got.SizeBytes != 777 || got.SizeUnknown {
			t.Fatalf("game = %+v, %v", got, err)
		}
		reopened, err := NewServiceAt(service.path)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := reopened.Find(game.ID); err != nil || again.SizeBytes != 777 {
			t.Fatalf("reopened = %+v, %v", again, err)
		}
	})
	t.Run("same value is not rewritten", func(t *testing.T) {
		service, game := setup(t)
		changed, err := service.UpdateMeasuredSize(game.ID, game.InstallDir, game.SizeBytes, game.SizeUnknown)
		if err != nil || changed {
			t.Fatalf("UpdateMeasuredSize = %v, %v; want no change", changed, err)
		}
	})
	t.Run("unknown size is recorded as unknown, not zero", func(t *testing.T) {
		service, game := setup(t)
		if _, err := service.UpdateMeasuredSize(game.ID, game.InstallDir, 0, true); err != nil {
			t.Fatal(err)
		}
		got, err := service.Find(game.ID)
		if err != nil || !got.SizeUnknown {
			t.Fatalf("game = %+v, %v", got, err)
		}
	})
	t.Run("game moved since the measurement", func(t *testing.T) {
		service, game := setup(t)
		changed, err := service.UpdateMeasuredSize(game.ID, filepath.Join(t.TempDir(), "elsewhere"), 5, false)
		if err != nil || changed {
			t.Fatalf("UpdateMeasuredSize = %v, %v; want the stale value dropped", changed, err)
		}
		got, err := service.Find(game.ID)
		if err != nil || got.SizeBytes != game.SizeBytes {
			t.Fatalf("size = %d (%v), want %d", got.SizeBytes, err, game.SizeBytes)
		}
	})
	t.Run("unknown game", func(t *testing.T) {
		service, _ := setup(t)
		if _, err := service.UpdateMeasuredSize("nope", "x", 1, false); !errors.Is(err, errNotFound) {
			t.Fatalf("error = %v, want errNotFound", err)
		}
	})
	t.Run("save failure rolls the record back", func(t *testing.T) {
		service, game := setup(t)
		service.mu.Lock()
		service.path = t.TempDir()
		service.mu.Unlock()
		changed, err := service.UpdateMeasuredSize(game.ID, game.InstallDir, 12345, false)
		if err == nil || changed {
			t.Fatalf("UpdateMeasuredSize = %v, %v; want the save error", changed, err)
		}
		got, findErr := service.Find(game.ID)
		if findErr != nil || got.SizeBytes != game.SizeBytes {
			t.Fatalf("size = %d (%v) after a failed save, want %d", got.SizeBytes, findErr, game.SizeBytes)
		}
	})
}

func TestUpdateMeasuredSizesPublishesOnlyCommittedChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	s := mustServiceAt(t, path)
	for _, name := range []string{"first", "second"} {
		dir, exe := gameDir(t, t.TempDir(), name)
		if _, _, err := s.ApplyDiscovered(Discovered{Title: name, InstallDir: dir, Executable: exe, SizeBytes: 4}); err != nil {
			t.Fatal(err)
		}
	}
	first := s.GetGames()[0]
	if _, err := s.UpdateMeasuredSize(first.ID, first.InstallDir, 0, true); err != nil {
		t.Fatal(err)
	}
	before := s.GetGames()
	var sizes []SizeMeasurement
	for _, g := range before {
		sizes = append(sizes, SizeMeasurement{
			ID: g.ID, InstallDir: g.InstallDir, InstalledAt: g.InstalledAt,
			PreviousBytes: g.SizeBytes, PreviousUnknown: g.SizeUnknown, Bytes: 30,
		})
	}
	var updates [][]Game
	s.onUpdated = func(games []Game) { updates = append(updates, games) }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.UpdateMeasuredSizes(ctx, sizes); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled measurement: %v", err)
	}
	if len(updates) != 0 || !reflect.DeepEqual(before, s.GetGames()) {
		t.Fatal("cancelled measurements changed the library")
	}
	fixture := saveFixture{s: s, path: path}
	fixture.breakSaving(t)
	failed, err := s.UpdateMeasuredSizes(t.Context(), sizes)
	if err != nil || failed[before[0].ID] == nil || failed[before[1].ID] == nil {
		t.Fatalf("save failure: %v, %v", failed, err)
	}
	if len(updates) != 0 || !reflect.DeepEqual(before, s.GetGames()) {
		t.Fatal("failed measurements changed the library")
	}
	fixture.repairSaving(t)
	if failed, err := s.UpdateMeasuredSizes(t.Context(), sizes); err != nil || len(failed) != 0 {
		t.Fatalf("retry: %v, %v", failed, err)
	}
	for i := range sizes {
		sizes[i].PreviousBytes, sizes[i].PreviousUnknown = 30, false
	}
	if failed, err := s.UpdateMeasuredSizes(t.Context(), sizes); err != nil || len(failed) != 0 {
		t.Fatalf("repeat: %v, %v", failed, err)
	}
	if len(updates) != 1 || !reflect.DeepEqual(updates[0], s.GetGames()) {
		t.Fatalf("expected one complete update, got %v", updates)
	}
	reopened := mustServiceAt(t, path)
	for _, g := range before {
		if got, err := reopened.Find(g.ID); err != nil || got.SizeBytes != 30 || got.SizeUnknown {
			t.Fatalf("reopened game: %+v, %v", got, err)
		}
	}
}
