package library

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"typhon/internal/emulators"
)

var errStopBeforeLaunch = errors.New("stop before real launch")

// An update or a repair replaces the game's files from its start to its end:
// every way a game starts (the card, a profile, an emulated image, a store's
// launch link) is refused while one holds the game, before anything is
// prepared or remembered, and goes again once the hold is released.
func TestUpdateHoldRefusesEveryLaunch(t *testing.T) {
	type subject struct {
		s       *Service
		path    string
		id      string
		play    func() error
		started func() int
	}
	stubPrepare := func(s *Service) *int {
		calls := 0
		s.prepare = func(context.Context, launch) error {
			calls++
			return errStopBeforeLaunch
		}
		return &calls
	}
	kinds := []struct {
		name string
		make func(t *testing.T) subject
	}{
		{"card", func(t *testing.T) subject {
			s, path := libraryAt(t)
			game := addAt(t, s, filepath.Join(t.TempDir(), "Game", "game.exe"), "Game")
			calls := stubPrepare(s)
			return subject{s, path, game.ID, func() error { return s.PlayGame(game.ID) }, func() int { return *calls }}
		}},
		{"profile", func(t *testing.T) subject {
			s, game, path := profileGame(t)
			v := addProfile(t, s, game, "Mods", "mod.exe")
			calls := stubPrepare(s)
			return subject{s, path, game.ID, func() error { return s.PlayGameProfile(game.ID, v.ID) }, func() int { return *calls }}
		}},
		{"emulated", func(t *testing.T) subject {
			s, path := libraryAt(t)
			game := emulatedGame(t, s, "game.iso")
			resolved := 0
			s.SetEmulatorResolver(func(string) (string, error) {
				resolved++
				return filepath.Join(t.TempDir(), "emulator.exe"), nil
			})
			calls := stubPrepare(s)
			return subject{s, path, game.ID, func() error { return s.PlayGame(game.ID) }, func() int { return resolved + *calls }}
		}},
		{"launch link", func(t *testing.T) subject {
			path := filepath.Join(t.TempDir(), "library.json")
			s := mustServiceAt(t, path)
			item, _ := externalFixture(t)
			if _, err := s.ApplyExternal(t.Context(), []ExternalGame{item}); err != nil {
				t.Fatal(err)
			}
			id := s.GetGames()[0].ID
			opened := 0
			s.openURI = func(string) error {
				opened++
				return nil
			}
			return subject{s, path, id, func() error { return s.PlayGame(id) }, func() int { return opened }}
		}},
	}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			g := kind.make(t)
			last := mustFind(t, g.s, g.id).LastProfile
			updates := 0
			g.s.onUpdated = func([]Game) { updates++ }
			release, err := g.s.BeginUpdate(g.id)
			if err != nil {
				t.Fatal(err)
			}
			requireCode(t, "launch during an update", g.play(), "library.updating")
			if got := mustFind(t, g.s, g.id).LastProfile; got != last {
				t.Fatalf("launch during an update remembered profile %q, want %q kept", got, last)
			}
			if got := mustFind(t, mustServiceAt(t, g.path), g.id).LastProfile; got != last {
				t.Fatalf("launch during an update saved profile %q, want %q kept on disk", got, last)
			}
			if updates != 0 {
				t.Fatalf("launch during an update announced the library %d time(s)", updates)
			}
			if n := g.started(); n != 0 {
				t.Fatalf("launch during an update prepared or started %d time(s)", n)
			}
			if g.s.IsRunning(g.id) {
				t.Fatal("launch during an update left the game running or starting")
			}
			if _, err := g.s.BeginMove(g.id); !errors.Is(err, ErrGameUpdating) {
				t.Fatalf("BeginMove after the refused launch = %v, want ErrGameUpdating: the hold must stay", err)
			}

			release()
			err = g.play()
			if err != nil && !errors.Is(err, errStopBeforeLaunch) {
				t.Fatalf("launch after the update = %v, want it to go on", err)
			}
			if g.started() == 0 {
				t.Fatal("launch after the update prepared or started nothing")
			}
			g.s.wg.Wait()
		})
	}
}

func libraryAt(t *testing.T) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.json")
	s := mustServiceAt(t, path)
	home := t.TempDir()
	s.emulatorHome = func() (emulators.StorageHome, error) { return emulators.StorageHome{Root: home}, nil }
	return s, path
}
