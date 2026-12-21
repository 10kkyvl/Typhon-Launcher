//go:build devmock && !windows

package updates

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/devmock"
	"typhon/internal/library"
	"typhon/internal/sources"
	"typhon/internal/uierr"
)

// blindToRunning hides a running game from the updates service's own check,
// as the moment between that check and the hold does; every other answer is
// the real library's.
type blindToRunning struct{ *library.Service }

func (blindToRunning) GetRunningGames() []string { return nil }

// On the real library, with the game launched through it (a devmock process:
// no runtime, no real program), the hold itself refuses the job: it answers
// updates.game_running and leaves no hold, no journal and the folder as it was.
func TestHoldOfTheRealLibraryRefusesARunningGame(t *testing.T) {
	t.Setenv(devmock.StateDirEnv, t.TempDir())
	root := t.TempDir()
	current := filepath.Join(root, "Game")
	mkTree(t, current, "v1")
	writeFile(t, current, "game.exe", "game")
	lib, err := library.NewServiceAt(filepath.Join(root, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	game, err := lib.RegisterInstalled(t.Context(), library.InstalledGame{
		Title: "Game", InstallDir: current,
		Executable: filepath.Join(current, "game.exe"),
		Version:    "1",
		Provenance: library.Provenance{ReleaseID: "r1", SourceID: "src", DistributionID: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lib.ServiceShutdown(); err != nil {
			t.Errorf("library shutdown: %v", err)
		}
	})
	if err := lib.PlayGame(game.ID); err != nil {
		t.Fatal(err)
	}
	if !lib.IsRunning(game.ID) {
		t.Fatal("the launched game is not running")
	}

	s, err := newServiceAt(filepath.Join(root, "updates"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.wg.Wait)
	s.library = blindToRunning{lib}
	s.ctx = t.Context()
	downloads := newFakeDownloads()
	s.downloads = downloads
	r1 := release("r1", "1", 1<<20)
	r1.InfoHash = "hash-r1"
	s.releases = &fakeReleases{list: []sources.Release{r1}}
	checked := time.Now()
	s.updates[game.ID] = &Update{GameID: game.ID, Plan: &UpdatePlan{GameID: game.ID}}
	s.verifications[game.ID] = &VerifyState{GameID: game.ID, Method: MethodTorrent, Repairable: true, InfoHash: "hash-r1", ReleaseID: "r1", Version: "1", InstallDir: current, CheckedAt: &checked}
	previous := current + previousSuffix
	mkTree(t, previous, "v0")
	s.rollbacks[game.ID] = &Rollback{GameID: game.ID, Path: previous, InstallDir: current, Executable: filepath.Join(current, "game.exe"), Version: "0"}

	for _, job := range []struct {
		name  string
		start func() error
	}{
		{"update", func() error { return s.StartUpdate(game.ID) }},
		{"repair", func() error { return s.RepairGame(game.ID) }},
		{"rollback", func() error { return s.Rollback(t.Context(), game.ID) }},
	} {
		err := job.start()
		if code := uierr.Code(err); code != "updates.game_running" {
			t.Fatalf("%s of a running game = %v, want updates.game_running from the hold", job.name, err)
		}
		if lib.FolderHeld(current) {
			t.Fatalf("the refused %s left the game's folder held", job.name)
		}
		if list, err := s.store.loadJournals(); err != nil || len(list) != 0 {
			t.Fatalf("journals after the refused %s = %+v (%v), want none", job.name, list, err)
		}
		if len(downloads.requests) != 0 || readMarker(t, current) != "v1" {
			t.Fatalf("the refused %s touched something: downloads %+v", job.name, downloads.requests)
		}
	}
}
