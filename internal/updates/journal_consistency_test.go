package updates

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestInterruptedPatchRejectsUnrelatedBackup(t *testing.T) {
	for _, source := range []string{"live", "other", "live missing"} {
		t.Run(source, func(t *testing.T) {
			c := newCrashScenario(t)
			backup := c.installDir + patchBackupSuffix
			if source != "live missing" {
				mkTree(t, c.installDir, "game")
				backup = c.installDir
			}
			if source == "other" {
				backup = filepath.Join(c.root, "other")
			}
			if source != "live" {
				mkTree(t, backup, "keep")
			}
			j := SwapJournal{GameID: "g1", Kind: JournalPatch, InstallDir: c.installDir, Previous: backup}
			if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
				t.Fatal(err)
			}
			c.startup(t)
			if source != "live" && readMarker(t, backup) != "keep" {
				t.Fatal("consumed unrelated or incomplete directory")
			}
			if source == "live missing" {
				if exists(t, c.installDir) {
					t.Error("a patch backup alone cannot reconstruct the whole game")
				}
			} else if readMarker(t, c.installDir) != "game" {
				t.Fatal("changed the installation")
			}
			if len(journalsOnDisk(t, c.svc)) != 1 {
				t.Fatal("lost the patch journal")
			}
		})
	}
}

func TestInterruptedSwapKeepsOnlyStagingWhenRetainedIsMissing(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.staging, "only copy")
	j := SwapJournal{GameID: "g1", Kind: JournalSwap, InstallDir: c.installDir, Previous: c.previous, RetainedPrevious: c.previous + ".retained", Staging: c.staging}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.store.saveUpdates([]Update{{GameID: "g1", State: StateUpdating}}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if readMarker(t, c.staging) != "only copy" || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Fatal("lost the last copy or its journal")
	}
}

func TestRollbackJournalRequiresMatchingBackup(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	mkTree(t, c.previous, "backup")
	other := filepath.Join(c.root, "other")
	mkTree(t, other, "other")
	j := SwapJournal{GameID: "g1", Kind: JournalRollback, InstallDir: c.installDir, Previous: c.installDir + replacedSuffix, Staging: other,
		Rollback: &Rollback{GameID: "g1", Path: c.previous, InstallDir: c.installDir, Version: "0.9"}}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if readMarker(t, c.installDir) != "live" || readMarker(t, other) != "other" || readMarker(t, c.previous) != "backup" || len(c.lib.applied) != 0 || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Fatal("rollback committed a different directory than its recorded backup")
	}
}

func TestDuplicateRecoveryJournalsFailBeforeAnyReplay(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	mkTree(t, c.staging, "pending")
	entries := []SwapJournal{
		{GameID: "g1", Kind: JournalSwap, InstallDir: c.installDir, Previous: c.previous, Staging: c.staging},
		{GameID: "g1", Kind: JournalPatch, InstallDir: c.installDir, Previous: c.installDir + patchBackupSuffix},
	}
	if err := c.svc.store.saveJournals(entries); err != nil {
		t.Fatal(err)
	}
	path := c.svc.store.path("journal.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.svc.ServiceStartup(t.Context(), application.ServiceOptions{}); err == nil {
		if err := c.svc.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		t.Error("two pending transactions for one game were accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) || readMarker(t, c.staging) != "pending" {
		t.Fatalf("recovery rewrote conflicting state: %s, %v", after, err)
	}
}

func TestOfflineRecoveryKeepsJournalUntilGameReturns(t *testing.T) {
	for _, kind := range []string{JournalSwap, JournalInplace, JournalPatch} {
		t.Run(kind, func(t *testing.T) {
			c := newCrashScenario(t)
			j := SwapJournal{GameID: "g1", Kind: kind, InstallDir: c.installDir, Previous: c.previous}
			if kind == JournalPatch {
				j.Previous = c.installDir + patchBackupSuffix
			}
			if kind == JournalSwap {
				j.Staging = c.staging
			}
			if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
				t.Fatal(err)
			}
			if err := c.svc.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := c.svc.ServiceShutdown(); err != nil {
				t.Fatal(err)
			}
			if len(journalsOnDisk(t, c.svc)) != 1 {
				t.Fatal("lost journal while game was offline")
			}
			mkTree(t, c.installDir, "new")
			mkTree(t, j.Previous, "old")
			fresh := startedService(t, c.configDir, c.lib)
			if readMarker(t, c.installDir) != "old" || len(journalsOnDisk(t, fresh)) != 0 {
				t.Fatal("pending recovery did not resume")
			}
		})
	}
}

func TestSwapRecoveryLeavesUnrelatedStagingAlone(t *testing.T) {
	c := newCrashScenario(t)
	mkTree(t, c.installDir, "live")
	other := filepath.Join(c.root, "other")
	mkTree(t, other, "keep")
	j := SwapJournal{GameID: "g1", Kind: JournalSwap, InstallDir: c.installDir, Previous: c.previous, Staging: other}
	if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
		t.Fatal(err)
	}
	c.startup(t)
	if readMarker(t, other) != "keep" || len(journalsOnDisk(t, c.svc)) != 1 {
		t.Fatal("consumed unrelated staging")
	}
}

func TestRecoveryRefusesUnrelatedPreviousDirectory(t *testing.T) {
	for _, kind := range []string{JournalSwap, JournalInplace} {
		t.Run(kind, func(t *testing.T) {
			c := newCrashScenario(t)
			mkTree(t, c.installDir, "live")
			other := filepath.Join(c.root, "Other"+previousSuffix)
			mkTree(t, other, "keep")
			j := SwapJournal{GameID: "g1", Kind: kind, InstallDir: c.installDir, Previous: other}
			if kind == JournalSwap {
				j.Staging = c.staging
			}
			if err := c.svc.store.saveJournals([]SwapJournal{j}); err != nil {
				t.Fatal(err)
			}
			c.startup(t)
			if readMarker(t, c.installDir) != "live" || readMarker(t, other) != "keep" || len(journalsOnDisk(t, c.svc)) != 1 {
				t.Fatal("unrelated files replaced the live game")
			}
		})
	}
}
