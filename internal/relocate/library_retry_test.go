package relocate

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"typhon/internal/download"
	"typhon/internal/settings"
	"typhon/internal/uierr"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The settings write of a library move failed; the player presses the move
// again, to the same folder, in the same session. The retry is accepted and
// finishes the move: the games already there stay, the library path is
// written, and the failed move is ended by the new one.
func TestLibraryMoveRetriedToTheSameFolderFinishes(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	lib := newTestLibrary(t)
	game := addGameAt(t, lib, cfg.GamesPath, "Game")
	mustMkdirFile(t, cfg.ScreenshotsPath, "shot.png", "pixels")
	parent := t.TempDir()
	root, err := set.ProposeLibraryPath(parent)
	if err != nil {
		t.Fatal(err)
	}
	var refuse atomic.Bool
	refuse.Store(true)
	if err := set.AddApplier(func(_, next settings.Settings) error {
		if refuse.Load() && next.LibraryPath == root {
			return uierr.New("settings.library_not_writable", "refused by the test")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s := newTestService(t, set, lib, nil, nil, nil)
	waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })
	first, err := s.MoveLibrary(parent)
	if err != nil {
		t.Fatalf("MoveLibrary: %v", err)
	}
	if done := s.wait(first.ID); done.Stage != StageFailed || done.FailedAt != StageRepoint || done.GameID != itemSettings {
		t.Fatalf("first move = %s/%q on %s, want failed at %s on %s", done.Stage, done.FailedAt, done.GameID, StageRepoint, itemSettings)
	}
	refuse.Store(false)

	again, err := s.MoveLibrary(parent)
	if err != nil {
		t.Fatalf("the same move again = %v (code %q), want it accepted", err, uierr.Code(err))
	}

	if done := s.wait(again.ID); done.ID != "" {
		t.Fatalf("second move = %s/%q on %s (%q), want it finished and gone from the journal", done.Stage, done.FailedAt, done.GameID, done.Error)
	}
	if got := set.GetSettings().LibraryPath; !samePathT(got, root) {
		t.Fatalf("libraryPath = %q, want %q", got, root)
	}
	moved, err := lib.Find(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !samePathT(moved.InstallDir, filepath.Join(root, "Games", "Game")) {
		t.Fatalf("game at %q, want it in the new library", moved.InstallDir)
	}
	if got := snapshotTree(t, filepath.Join(root, filepath.Base(cfg.ScreenshotsPath))); got["shot.png"] != "pixels" {
		t.Fatalf("screenshots at the new library = %v", got)
	}
	for _, j := range s.List() {
		if j.ID == first.ID && (j.Stage != StageFailed || j.FailedAt != "" || !strings.HasPrefix(j.Error, "typhon:relocate.library_moved_on:")) {
			t.Fatalf("first move after the retry = %s/%q (%q), want it ended by the new one", j.Stage, j.FailedAt, j.Error)
		}
	}
}

// A library move left waiting at its downloads step (the manager refused
// it) is replaced by the same move pressed again: the new move is accepted,
// it is not refused for the folder the failed one waits on, and the failed
// one is ended in the same journal write.
func TestLibraryMoveRetriedToTheSameFolderReplacesTheOneWaitingAtItsDownloads(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	parent := t.TempDir()
	root, err := set.ProposeLibraryPath(parent)
	if err != nil {
		t.Fatal(err)
	}
	newDownloads := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	if err := os.MkdirAll(newDownloads, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := newStore(dir).saveJournal([]Job{failedDownloadsJob("a", cfg.DownloadsPath, newDownloads)}); err != nil {
		t.Fatal(err)
	}
	s, err := NewServiceAt(dir, set, newTestLibrary(t), &download.Manager{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("relocate shutdown: %v", err)
		}
	})
	waitUntil(t, "the startup's recovery to end", func() bool { return !s.WorkRunning() })

	job, err := s.MoveLibrary(parent)
	if err != nil {
		t.Fatalf("the same move again = %v (code %q), want it accepted", err, uierr.Code(err))
	}
	s.wait(job.ID)

	for _, j := range journalOf(t, s) {
		if j.ID == "a" && (j.Stage != StageFailed || j.FailedAt != "" || !strings.HasPrefix(j.Error, "typhon:relocate.library_moved_on:")) {
			t.Fatalf("saved earlier move = %s/%q (%q), want it ended for good by the new one", j.Stage, j.FailedAt, j.Error)
		}
	}
}

// Only the steps a new library move redoes are taken over. A game's copy or
// the screenshots' copy a failed library move keeps for its next start is
// still no place for a new library move, and a game's move is refused at the
// folder of a downloads step as before.
func TestLibraryMoveRetryStillRefusesTheCopiesItDoesNotRedo(t *testing.T) {
	root := filepath.Join(t.TempDir(), "TyphonLibrary")
	for _, tc := range []struct {
		name  string
		kept  Job
		retry Job
	}{
		{"a game's copy", Job{ID: "a", Scope: ScopeLibrary, Stage: StageFailed, FailedAt: StageRepoint, GameID: "g1",
			Source: filepath.Join(t.TempDir(), "Game"), Target: filepath.Join(root, "Games", "Game")},
			Job{ID: "b", Scope: ScopeLibrary, Stage: StagePrepare, Source: t.TempDir(), Target: root}},
		{"the screenshots' copy", Job{ID: "a", Scope: ScopeLibrary, Stage: StageFailed, FailedAt: StageCleanup, GameID: itemScreenshots,
			Source: filepath.Join(t.TempDir(), "Screenshots"), Target: filepath.Join(root, "Screenshots")},
			Job{ID: "b", Scope: ScopeLibrary, Stage: StagePrepare, Source: t.TempDir(), Target: root}},
		{"a game moved into a downloads step's folder", failedDownloadsJob("a", t.TempDir(), filepath.Join(root, "Downloads")),
			Job{ID: "b", Scope: ScopeGame, Stage: StagePrepare, GameID: "g2", Source: t.TempDir(), Target: filepath.Join(root, "Downloads", "Game")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRecoverTestService(t, tc.kept)

			err := s.registerJob(tc.retry)

			if uierr.Code(err) != "relocate.target_not_empty" {
				t.Fatalf("registerJob = %v, want relocate.target_not_empty", err)
			}
			if got := s.soleJob(t); got.FailedAt != tc.kept.FailedAt || got.Error != tc.kept.Error {
				t.Fatalf("kept move = %s/%q (%q), want it left as it was", got.Stage, got.FailedAt, got.Error)
			}
		})
	}
}
