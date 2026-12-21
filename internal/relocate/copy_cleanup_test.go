package relocate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"typhon/internal/download"
	"typhon/internal/library"
)

func redundantCopy(t *testing.T, kind string) (*Service, *library.Service, OrphanedCopy, string) {
	t.Helper()
	lib := newTestLibrary(t)
	game, live := addTestGame(t, lib)
	job := Job{ID: "copy-job", Scope: ScopeGame, Stage: StageFailed, Orphaned: true, OrphanedAt: StageRepoint,
		GameID: game.ID, Source: filepath.Join(t.TempDir(), "Game"), Target: filepath.Join(t.TempDir(), "Game")}
	spare := job.Target
	switch kind {
	case CopySource:
		job.OrphanedAt = StageCleanup
		job.Target = live
		spare = job.Source
	case CopyStaging:
		job.OrphanedAt = StageCommit
		job.Staging = job.Target + stagingSuffix
		spare = job.Staging
	}
	mustMkdirFile(t, spare, "game.exe", "stub")
	for _, dir := range []string{spare, live} {
		mustMkdirFile(t, filepath.Join(dir, "data"), "large.bin", strings.Repeat("z", 256<<10))
	}
	s := newRecoverTestService(t, job)
	s.lib = lib
	s.dl = &download.Manager{}
	copies, err := s.OrphanedCopies()
	if err != nil || len(copies) != 1 || copies[0].Kind != kind {
		t.Fatalf("copies: %+v %v", copies, err)
	}
	return s, lib, copies[0], live
}

func TestRemoveOrphanedCopyChecksBothTreesBeforeRemovingFiles(t *testing.T) {
	for _, kind := range []string{CopySource, CopyTarget, CopyStaging} {
		t.Run(kind, func(t *testing.T) {
			s, lib, c, live := redundantCopy(t, kind)
			mustMkdirFile(t, live, "new.sav", "latest")
			before := snapshotTree(t, live)
			if !s.CopyRemovalAvailable(c) {
				t.Fatal("duplicate unavailable")
			}
			if err := s.RemoveOrphanedCopy(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(c.Path); !os.IsNotExist(err) {
				t.Fatalf("duplicate left: %v", err)
			}
			if got := snapshotTree(t, live); !reflect.DeepEqual(got, before) {
				t.Fatal("live game changed")
			}
			if copies, err := s.OrphanedCopies(); err != nil || len(copies) != 0 {
				t.Fatalf("leftovers after removal: %+v %v", copies, err)
			}
			if lib.FolderHeld(c.Path) || lib.FolderHeld(live) {
				t.Fatal("library holds leaked")
			}
			if err := s.RemoveOrphanedCopy(t.Context(), c); err == nil {
				t.Fatal("reused a stale copy")
			}
		})
	}
}

func TestRemoveOrphanedCopyRefusesUncertainData(t *testing.T) {
	for _, why := range []string{"unique save", "changed bytes", "missing live", "live link", "spare link", "moved card", "another game", "stale job", "incomplete move", "wrong job", "cancel", "running install", "update", "download cleanup"} {
		t.Run(why, func(t *testing.T) {
			s, lib, c, live := redundantCopy(t, CopySource)
			ctx := t.Context()
			switch why {
			case "unique save":
				mustMkdirFile(t, c.Path, "z.sav", "unique")
			case "changed bytes":
				mustMkdirFile(t, c.Path, "game.exe", "STUB")
			case "missing live":
				if err := os.Remove(filepath.Join(live, "game.exe")); err != nil {
					t.Fatal(err)
				}
			case "live link", "spare link":
				dir := live
				if why == "spare link" {
					dir = c.Path
				}
				linked := mustMkdirFile(t, t.TempDir(), "value", "same")
				opposite := live
				if dir == live {
					opposite = c.Path
				}
				mustMkdirFile(t, opposite, "linked", "same")
				if err := os.Symlink(linked, filepath.Join(dir, "linked")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "moved card":
				if err := lib.RemoveGame(c.GameID); err != nil {
					t.Fatal(err)
				}
			case "another game":
				addGameAt(t, lib, c.Path, "nested")
			case "stale job":
				if err := s.removeJob(c.JobID); err != nil {
					t.Fatal(err)
				}
			case "incomplete move":
				s.jobs[0].FailedAt = StageRepoint
			case "wrong job":
				c.JobID = "different"
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "running install":
				s.inst = &installMoveCheck{refuse: true}
			case "update":
				release, err := lib.BeginUpdate(c.GameID)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			case "download cleanup":
				release, err := s.dl.ReserveMoveFolders(live, c.Path)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			before := snapshotTree(t, c.Path)
			if err := s.RemoveOrphanedCopy(ctx, c); err == nil {
				t.Fatal("unsafe delete")
			} else if why == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if got := snapshotTree(t, c.Path); !reflect.DeepEqual(got, before) {
				t.Fatal("copy was partly deleted")
			}
		})
	}
}

func TestCopyRemovalHoldsLiveGameAndSpareAgainstNewCards(t *testing.T) {
	s, lib, c, live := redundantCopy(t, CopyTarget)
	release, err := s.lib.BeginCopyRemoval(c.GameID, live, c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, dir := range []string{live, c.Path, filepath.Dir(c.Path), filepath.Join(c.Path, "nested")} {
		_, _, err := lib.ApplyDiscovered(library.Discovered{InstallDir: dir, Title: "another game"})
		if !errors.Is(err, library.ErrFolderBusy) {
			t.Fatalf("discovery at %q: %v", dir, err)
		}
	}
	if _, err := lib.BeginUpdate(c.GameID); !errors.Is(err, library.ErrGameRelocating) {
		t.Fatalf("update during deletion: %v", err)
	}
}
