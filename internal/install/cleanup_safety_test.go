package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/library"
)

func TestPartialClaimRequiresAnEarlierInstall(t *testing.T) {
	for _, kind := range []string{"portable", "archive", "only move copy"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t)
			dest := filepath.Join(r.games, "Game")
			keep := filepath.Join(dest+partialSuffix, "private.sav")
			mkFile(t, keep, 82)
			if kind == "archive" {
				zipDownload(t, r)
			} else {
				root := t.TempDir()
				portableSource(t, root, "Game")
				r.download("d1", "Game", root)
			}
			if kind == "only move copy" {
				r.add(Installation{ID: "lost", Type: TypePortable, Mode: ModeMove, Status: StatusInterrupted, Destination: dest, ContentRoot: filepath.Join(r.games, "gone")})
			}
			item, err := r.s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
			if err == nil {
				r.settle(item.ID)
				t.Error("claimed a partial folder that is not safe to remove")
			} else if !errors.Is(err, errPartialRefused) {
				t.Errorf("unexpected refusal: %v", err)
			}
			if !exists(keep) || exists(dest) {
				t.Error("untouched files required after refusal")
			}
		})
	}
}

func TestInstallCleanupRequiresAWritableJournal(t *testing.T) {
	for _, kind := range []string{"failed installer", "startup", "failed extraction", "before new archive", "before portable"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t)
			dest := filepath.Join(r.games, "Game")
			partial := dest + partialSuffix
			keep := filepath.Join(partial, "old.bin")
			item := Installation{ID: "old", Destination: dest, Type: TypeArchiveZip, Status: StatusFailed, Mode: ModeCopy}
			if kind == "failed installer" {
				item.Type = TypeExeInstaller
				item.OwnedDestination = dest
				keep = filepath.Join(dest, "writing.bin")
			}
			r.add(item)
			mkFile(t, keep, 64)
			if err := os.MkdirAll(r.s.removals.path(), 0o700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "failed installer":
				r.s.discardSilent(item, fsSnapshot{}, errors.New("failed"))
			case "startup":
				r.s.sweepPartialItem(t.Context(), item, false)
			case "failed extraction":
				r.s.cleanupPartial(partial)
			default:
				if kind == "before new archive" {
					zipDownload(t, r)
				} else {
					root := t.TempDir()
					portableSource(t, root, "Game")
					r.download("d1", "Game", root)
				}
				started, err := r.s.Start("d1", StartOptions{Destination: dest, Mode: ModeCopy})
				if err == nil {
					r.settle(started.ID)
					t.Error("started while cleanup could not be recorded")
				}
			}
			if !exists(keep) {
				t.Fatal("removed files before recording intent")
			}
		})
	}
}

func TestDiscardSilentPreservesNewlyReferencedTargets(t *testing.T) {
	r := newRig(t)
	for _, kind := range []string{"library", "other install", "source", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			dest := filepath.Join(r.games, kind)
			item := Installation{ID: "silent", Type: TypeExeInstaller, Destination: dest, OwnedDestination: dest}
			switch kind {
			case "library":
				r.reg.mu.Lock()
				r.reg.records = map[string]library.Game{"other": {ID: "other", Title: "Other", InstallDir: dest, Executable: filepath.Join(dest, "Game.exe")}}
				r.reg.mu.Unlock()
			case "other install":
				r.add(Installation{ID: "other", Type: TypePortable, Destination: dest, Status: StatusInstalling})
			case "source":
				item.InstallerPath = filepath.Join(dest, "setup.exe")
			case "symlink":
				if err := os.Symlink(t.TempDir(), dest); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			mkFile(t, filepath.Join(dest, "Game.exe"), 256)
			r.s.discardSilent(item, fsSnapshot{}, errors.New("failed"))
			if !exists(filepath.Join(dest, "Game.exe")) {
				t.Fatal("removed a target the failed installer no longer owns")
			}
		})
	}
}

func TestSilentFailureRetainsCustomFolderOutsideTheScan(t *testing.T) {
	r := newRig(t)
	silentSource(t, r, rgInnoMarker)
	dest := filepath.Join(t.TempDir(), "Existing")
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dest, "other.sav")
	r.setRunner(newRgRunner(t, rgStep{code: 1, act: func(runSpec) { mkFile(t, keep, 82) }}))
	item, err := r.s.Start("d1", StartOptions{Destination: dest})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.settle(item.ID); got.Status != StatusFailed {
		t.Fatalf("status %s", got.Status)
	}
	if !exists(keep) {
		t.Fatal("removed an existing custom directory after a failed installation")
	}
}

func TestPartialCleanupResumesFromTheStagedPathOnly(t *testing.T) {
	r := newRig(t)
	item, partial := partialRecord(r, "retry", StatusFailed)
	r.s.hooks.removeStaged = func(_ context.Context, path string) error {
		if path != partial+removingSuffix {
			t.Fatalf("unexpected cleanup of %s", path)
		}
		return os.ErrPermission
	}
	r.s.sweepPartialItem(t.Context(), item, false)
	staged := partial + removingSuffix
	if pending, err := r.s.PendingRemovals(); err != nil || len(pending) != 1 || pending[0] != staged || !exists(staged) || exists(partial) {
		t.Fatalf("deferred cleanup = %v, %v", pending, err)
	}
	keep := filepath.Join(partial, "later.sav")
	mkFile(t, keep, 128)
	r.restart()
	waitFor(t, "staged cleanup", func() bool {
		pending, err := r.s.PendingRemovals()
		return err == nil && len(pending) == 0
	})
	if exists(staged) || !exists(keep) {
		t.Fatal("cleanup followed the old name after restart")
	}
}

func TestNewInstallCanReclaimAnAbandonedPartial(t *testing.T) {
	r := newRig(t)
	dest := filepath.Join(r.games, "Game")
	partial := dest + partialSuffix
	mkFile(t, filepath.Join(partial, "half.bin"), 64)
	r.add(Installation{ID: "old", Destination: dest, Type: TypeArchiveZip, Status: StatusFailed})
	zipDownload(t, r)
	item, err := r.s.Start("d1", StartOptions{Destination: dest})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.settle(item.ID); got.Status != StatusCompleted || exists(partial) {
		t.Fatalf("status %s, %s", got.Status, got.Error)
	}
	if pending, err := r.s.PendingRemovals(); err != nil || len(pending) != 0 {
		t.Fatalf("pending %v, %v", pending, err)
	}
}
