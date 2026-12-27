package updates

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"typhon/internal/library"
)

func TestRollbackCleanupDoesNotOfferTheConsumedBackupAfterRestart(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "restored")
	replaced := c.installDir + replacedSuffix
	mkTree(t, replaced, "displaced")
	// The rollback record was removed before cleanup, but updates.json still
	// carries the offer from before the swap.
	if err := c.svc.store.saveUpdates([]Update{{GameID: "g1", State: StateIdle, CanRollback: true}}); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.store.saveJournals([]SwapJournal{{
		GameID: "g1", Kind: JournalCleanup, InstallDir: c.installDir, Staging: c.previous,
		Previous: replaced, RetainedPrevious: replaced,
	}}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if readMarker(t, c.installDir) != "restored" || exists(t, replaced) || c.svc.HasRollback("g1") {
		t.Fatal("rollback cleanup left unexpected files or metadata")
	}
	if u, err := c.svc.GetUpdate("g1"); err != nil || u.CanRollback {
		t.Fatalf("rollback still offered after cleanup: %+v, error = %v", u, err)
	}
}

func TestRestartOffersTheSavedRollbackBeforeTheNextUpdateCheck(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "current")
	mkTree(t, c.previous, "old")
	if err := c.svc.store.saveUpdates([]Update{{GameID: "g1", State: StateUpdating}}); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.store.saveRollbacks([]Rollback{{
		GameID: "g1", InstallDir: c.installDir, Path: c.previous, Version: "0.9",
	}}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if u, err := c.svc.GetUpdate("g1"); err != nil || !u.CanRollback {
		t.Fatalf("saved rollback missing after restart: %+v, error = %v", u, err)
	}
}

func TestRecoveryAtEachRollbackBoundary(t *testing.T) {
	for _, boundary := range []int{0, 1, 2} {
		t.Run(strconv.Itoa(boundary), func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, "game")
			previous := current + previousSuffix
			replaced := current + replacedSuffix
			for dir, content := range map[string]string{current: "new", previous: "old"} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "game.exe"), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			lib, err := library.NewServiceAt(filepath.Join(t.TempDir(), "library.json"))
			if err != nil {
				t.Fatal(err)
			}
			game, err := lib.RegisterInstalled(t.Context(), library.InstalledGame{
				Title: "Game", InstallDir: current,
				Executable: filepath.Join(current, "game.exe"),
				Version:    "2",
				Provenance: library.Provenance{ReleaseID: "r2", SourceID: "s", DistributionID: "d"},
			})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			s, err := newServiceAt(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			s.library = lib
			entry := &Rollback{GameID: game.ID, Path: previous, InstallDir: current, Executable: filepath.Join(current, "game.exe"), Version: "1", ReleaseID: "r1", SourceID: "s", DistributionID: "d"}
			s.rollbacks[game.ID] = entry
			if err := s.persistRollbacksLocked(); err != nil {
				t.Fatal(err)
			}
			if err := s.setJournal(SwapJournal{GameID: game.ID, Kind: JournalRollback, InstallDir: current, Staging: previous, Previous: replaced, Rollback: entry, StartedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if boundary >= 1 {
				if err := os.Rename(current, replaced); err != nil {
					t.Fatal(err)
				}
			}
			if boundary >= 2 {
				if err := os.Rename(previous, current); err != nil {
					t.Fatal(err)
				}
			}
			fresh, err := newServiceAt(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			fresh.library = lib
			if err := fresh.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := fresh.ServiceShutdown(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(current, "game.exe"))
			if err != nil || string(data) != "old" {
				t.Fatalf("files=%q error=%v", data, err)
			}
			after, err := lib.Find(game.ID)
			if err != nil || after.ReleaseID != "r1" || after.Version != "1" {
				t.Fatalf("library=%+v error=%v", after, err)
			}
			if exists(t, previous) || exists(t, replaced) || fresh.HasRollback(game.ID) {
				t.Fatal("rollback left stale files or metadata")
			}
		})
	}
}

func TestRecoveryRetainsOlderRollback(t *testing.T) {
	for _, boundary := range []int{0, 1, 2, 3} {
		t.Run(strconv.Itoa(boundary), func(t *testing.T) {
			root := t.TempDir()
			current := filepath.Join(root, "game")
			previous := current + previousSuffix
			staging := current + ".staging"
			retained := previous + ".retained"
			for dir, content := range map[string]string{current: "v2", previous: "v1", staging: "v3"} {
				mkTree(t, dir, content)
			}
			j := SwapJournal{InstallDir: current, Previous: previous, Staging: staging, RetainedPrevious: retained}
			if boundary >= 1 {
				if err := os.Rename(previous, retained); err != nil {
					t.Fatal(err)
				}
			}
			if boundary >= 2 {
				if err := os.Rename(current, previous); err != nil {
					t.Fatal(err)
				}
			}
			if boundary >= 3 {
				if err := os.Rename(staging, current); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := restoreSwapFiles(j); err != nil {
				t.Fatal(err)
			}
			if readMarker(t, current) != "v2" || readMarker(t, previous) != "v1" {
				t.Fatal("lost current or older rollback")
			}
		})
	}
}

func TestRecoveryRefusesFileInPlaceOfPreviousDirectory(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "Game")
	previous := current + previousSuffix
	mkTree(t, current, "playable")
	mkTree(t, current+replacedSuffix, "earlier")
	if err := os.WriteFile(previous, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	j := SwapJournal{InstallDir: current, Previous: previous, Staging: current + ".new"}
	if promoted, err := restoreSwapFiles(j); err == nil || promoted {
		t.Error("an invalid previous version replaced the installation")
	}
	if readMarker(t, current) != "playable" || readMarker(t, current+replacedSuffix) != "earlier" {
		t.Fatal("changed files before validating recovery inputs")
	}
}

func TestSwapRecoveryDoesNotGuessWithAllThreeDirectories(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	mkTree(t, c.previous, "old")
	mkTree(t, c.staging, "new")
	c.seedJournal(t)
	c.startup(t)
	if len(journalsOnDisk(t, c.svc)) != 1 {
		t.Error("ambiguous journal was cleared")
	}
	if readMarker(t, c.installDir) != "live" || readMarker(t, c.previous) != "old" || readMarker(t, c.staging) != "new" {
		t.Fatal("recovery changed ambiguous folders")
	}
}

func TestSwapCannotInstallAnUnexpectedStagingFile(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	mkTree(t, c.previous, "old")
	if err := os.MkdirAll(filepath.Dir(c.staging), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.staging, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.swapDirectories("g1", c.installDir, c.staging, c.previous, "2"); err == nil {
		t.Error("staging file installed")
	}
	if readMarker(t, c.installDir) != "live" || readMarker(t, c.previous) != "old" || len(journalsOnDisk(t, c.svc)) != 0 {
		t.Fatal("failed preflight changed the game or its rollback")
	}
}

func TestFinishRollbackCannotUseFileAsBackup(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	if err := os.WriteFile(c.previous, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	j := SwapJournal{
		GameID: "g1", Kind: JournalRollback, InstallDir: c.installDir, Staging: c.previous, Previous: c.installDir + replacedSuffix,
		Rollback: &Rollback{GameID: "g1", InstallDir: c.installDir, Path: c.previous, Version: "0.9"},
	}
	if err := c.svc.setJournal(j); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.finishRollback(t.Context(), j); err == nil {
		t.Error("rollback used an invalid backup")
	}
	if readMarker(t, c.installDir) != "live" || len(c.lib.applied) != 0 || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Fatal("rollback touched game files or metadata")
	}
	if err := os.Remove(c.previous); err != nil {
		t.Fatal(err)
	}
	mkTree(t, c.previous, "old")
	if err := c.svc.finishRollback(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if readMarker(t, c.installDir) != "old" || len(journalsOnDisk(t, c.svc)) != 0 {
		t.Fatal("rollback did not resume after restoring a valid backup")
	}
}

func TestRecoveryProtectsOtherSwapSlots(t *testing.T) {
	for _, slot := range []string{"retained", "replaced", "alias"} {
		t.Run(slot, func(t *testing.T) {
			c := newCrashScenario(t)
			mkTree(t, c.installDir, "live")
			target := c.installDir + replacedSuffix
			j := SwapJournal{GameID: "g1", InstallDir: c.installDir, Staging: c.staging, Previous: c.previous}
			if slot == "alias" {
				j.Previous = target
			} else {
				if slot == "retained" {
					target = c.previous + ".retained"
					j.RetainedPrevious = target
				}
				if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			mkTree(t, j.Previous, "old")
			if _, err := restoreSwapFiles(j); err == nil {
				t.Error("performed an unsafe restore")
			}
			if readMarker(t, c.installDir) != "live" || readMarker(t, j.Previous) != "old" {
				t.Fatal("recovery touched game files")
			}
			if slot != "alias" {
				if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
					t.Fatal("removed conflicting file")
				}
			}
		})
	}
}

func TestCleanupJournalKeepsUnexpectedFile(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	retained := c.previous + ".retained"
	if err := os.WriteFile(retained, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	j := SwapJournal{GameID: "g1", Kind: JournalCleanup, InstallDir: c.installDir, Previous: c.previous, RetainedPrevious: retained}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if got, err := os.ReadFile(retained); err != nil || string(got) != "preserve" || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Fatalf("unexpected cleanup of conflicting file = %q, %v", got, err)
	}
}

func TestCleanupJournalCannotRemoveTheUsableBackup(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	mkTree(t, c.previous, "old")
	j := SwapJournal{GameID: "g1", Kind: JournalCleanup, InstallDir: c.installDir, Previous: c.previous, RetainedPrevious: c.previous}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if readMarker(t, c.previous) != "old" || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Error("deleted the rollback instead of the retired version")
	}
}
