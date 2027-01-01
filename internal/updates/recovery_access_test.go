package updates

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A restart must keep the transaction until the copy can actually be checked.
// A rollback can have an independently inaccessible backup. For a swap or
// in-place update both directories are siblings under the same parent.
func TestRecoveryWaitsForAccessToTheCopy(t *testing.T) {
	skipOnWindowsPermissions(t)
	for _, kind := range []string{JournalInplace, JournalRollback, JournalSwap} {
		t.Run(kind, func(t *testing.T) {
			c := newCrashScenario(t)
			copyDir := c.previous
			if kind == JournalRollback {
				copyDir = filepath.Join(c.root, "backups", "old")
			}
			mkTree(t, c.installDir, "new")
			mkTree(t, copyDir, "old")
			j := SwapJournal{GameID: "g1", Kind: kind, InstallDir: c.installDir, Previous: copyDir}
			if kind == JournalRollback {
				j.Previous = c.installDir + replacedSuffix
				j.Staging = copyDir
				j.Rollback = &Rollback{GameID: j.GameID, Path: copyDir, InstallDir: c.installDir, Version: "0.9"}
			}
			if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
				t.Fatal(err)
			}
			open := closeGamesDir(t, filepath.Dir(copyDir))
			if err := c.svc.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := c.svc.ServiceShutdown(); err != nil {
				t.Fatal(err)
			}
			open()
			if got := journalsOnDisk(t, c.svc); len(got) != 1 || got[0].Kind != kind {
				t.Fatalf("lost pending %s when checking the copy failed: %+v", kind, got)
			}
			if readMarker(t, c.installDir) != "new" || readMarker(t, copyDir) != "old" || len(c.lib.applied) != 0 {
				t.Fatal("changed files or committed library metadata before recovery")
			}
			next, err := newServiceAt(c.configDir, nil)
			if err != nil {
				t.Fatal(err)
			}
			next.library = c.lib
			fresh := *c
			fresh.svc = next
			fresh.startup(t)
			if readMarker(t, c.installDir) != "old" || len(journalsOnDisk(t, next)) != 0 {
				t.Fatal("recovery did not finish once access returned")
			}
		})
	}
}

func TestRestoreChecksLiveDirectoryBeforeDiscardingReplaced(t *testing.T) {
	skipOnWindowsPermissions(t)
	current := filepath.Join(t.TempDir(), "game")
	previous := current + previousSuffix
	mkTree(t, previous, "old")
	mkTree(t, current+replacedSuffix, "replaced")
	// A self-referential link makes Stat fail even on a writable parent.
	if err := os.Symlink(current, current); err != nil {
		t.Fatal(err)
	}
	if err := restoreDirectories(current, previous); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("failed lookup treated as a missing directory: %v", err)
	}
	if readMarker(t, previous) != "old" || readMarker(t, current+replacedSuffix) != "replaced" {
		t.Fatal("changed a recovery copy before the live directory could be inspected")
	}
}

func TestInterruptedSwapKeepsStagingWhenRecoveryCannotReadTheParent(t *testing.T) {
	skipOnWindowsPermissions(t)
	c := newCrashScenario(t)
	mkTree(t, c.staging, "only remaining copy")
	blocked := filepath.Join(c.root, "unavailable")
	mkTree(t, blocked, "parent")
	j := SwapJournal{GameID: "g1", Kind: JournalSwap, InstallDir: c.installDir, Staging: c.staging, Previous: filepath.Join(blocked, "previous")}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.store.saveUpdates([]Update{{GameID: "g1", State: StateUpdating}}); err != nil {
		t.Fatal(err)
	}
	open := closeGamesDir(t, blocked)
	c.startup(t)
	open()
	if len(journalsOnDisk(t, c.svc)) != 1 || readMarker(t, c.staging) != "only remaining copy" {
		t.Fatal("interrupted staging or recovery journal lost")
	}
}

func TestRollbackReportsInaccessibleCopyWithoutStartingTheSwap(t *testing.T) {
	skipOnWindowsPermissions(t)
	c := newCrashScenario(t)
	dir := filepath.Join(c.root, "backups")
	previous := filepath.Join(dir, "old")
	mkTree(t, c.installDir, "new")
	mkTree(t, previous, "old")
	c.svc.rollbacks["g1"] = &Rollback{GameID: "g1", Path: previous, InstallDir: c.installDir}
	open := closeGamesDir(t, dir)
	err := c.svc.Rollback(t.Context(), "g1")
	open()
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected the failed lookup, got %v", err)
	}
	if len(journalsOnDisk(t, c.svc)) != 0 || readMarker(t, c.installDir) != "new" || readMarker(t, previous) != "old" {
		t.Fatal("started rollback despite failed lookup")
	}
}

func TestFullReleaseDoesNotDownloadIntoBlockedStaging(t *testing.T) {
	skipOnWindowsPermissions(t)
	h := newHarness(t)
	plan := h.plan(t)
	staging, err := stagingDir(h.installDir, plan.GameID)
	if err != nil {
		t.Fatal(err)
	}
	mkTree(t, staging, "stale")
	open := closeDirAs(t, staging, 0o500)
	err = h.service.applyFullRelease(t.Context(), plan)
	open()
	if len(h.downloads.requests) != 0 {
		t.Errorf("started a download before clearing the previous staging directory")
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("expected the cleanup error, got %v", err)
	}
	if readMarker(t, staging) != "stale" || readGameFile(t, h.installDir) != "old executable" {
		t.Fatal("changed staging or the live game on a cleanup failure")
	}
}

func TestPatchDoesNotOverwriteAnUnremovableBackup(t *testing.T) {
	skipOnWindowsPermissions(t)
	s, _, dir := newPatchScenario(t, "")
	backup := dir + patchBackupSuffix
	mkTree(t, backup, "held")
	open := closeDirAs(t, backup, 0o500)
	err := s.applyPatchChain(t.Context(), patchChainPlan())
	open()
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("expected the cleanup error, got %v", err)
	}
	if readMarker(t, backup) != "held" || readGameFile(t, dir) != "v1.0" {
		t.Fatal("changed the existing backup or installation")
	}
	if len(journalsOnDisk(t, s)) != 0 {
		t.Fatal("created a journal naming an unusable backup")
	}
}
