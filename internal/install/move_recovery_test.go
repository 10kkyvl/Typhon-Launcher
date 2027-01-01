package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/library"
)

func legacyMove(t *testing.T) (*rig, Installation, string) {
	t.Helper()
	r := newRig(t)
	dest := filepath.Join(r.games, "Game")
	partial := dest + partialSuffix
	mkFile(t, filepath.Join(partial, "Game.exe"), 4096)
	mkFile(t, filepath.Join(partial, "data", "content.pak"), 2048)
	item := Installation{ID: "move", Name: "Game", DownloadID: "d1", Type: TypePortable, Mode: ModeMove, Destination: dest, Status: StatusInstalling, ContentRoot: filepath.Join(t.TempDir(), "gone")}
	return r, item, partial
}

func TestLegacyMoveProtectsBothDirectoriesWhenRecoveryIsUncertain(t *testing.T) {
	for _, kind := range []string{"unrelated save", "changed bytes", "extra directory", "other game", "broken journal", "nested link", "wrong destination type", "interrupted with no source path"} {
		t.Run(kind, func(t *testing.T) {
			r, item, partial := legacyMove(t)
			dest := item.Destination
			keep := filepath.Join(dest, "Game.exe")
			want := "xxx"
			switch kind {
			case "unrelated save":
				keep = filepath.Join(dest, "private.sav")
			case "changed bytes":
				want = "other"
			case "extra directory":
				if err := os.MkdirAll(filepath.Join(dest, "empty"), 0o700); err != nil {
					t.Fatal(err)
				}
				keep = filepath.Join(dest, "data", "content.pak")
				mkFile(t, filepath.Join(dest, "Game.exe"), 4096)
			case "other game":
				r.reg.mu.Lock()
				r.reg.records = map[string]library.Game{"foreign": {ID: "foreign", Title: "Other", InstallDir: dest, Executable: keep}}
				r.reg.mu.Unlock()
			case "broken journal":
				if err := os.MkdirAll(r.s.removals.path(), 0o700); err != nil {
					t.Fatal(err)
				}
			case "nested link":
				mkFile(t, keep, 3)
				if err := os.Symlink(t.TempDir(), filepath.Join(dest, "docs")); err != nil {
					t.Skipf("symlink: %v", err)
				}
				mkFile(t, filepath.Join(partial, "another"), 4)
			case "wrong destination type":
				keep = dest
			case "interrupted with no source path":
				item.ContentRoot = ""
			}
			mkText(t, keep, want)
			r.seedRecords(item)
			r.s.wg.Wait()
			got, err := os.ReadFile(keep)
			if err != nil || string(got) != want || !exists(filepath.Join(partial, "data", "content.pak")) || len(r.reg.registered()) != 0 {
				t.Fatalf("changed live or staged files: live size=%d, err=%v, state=%s", len(got), err, r.get(item.ID).Status)
			}
		})
	}
}

func TestLegacyMoveRecoversTruncatedFilesEvenWithMatchingNames(t *testing.T) {
	r, item, partial := legacyMove(t)
	mkFile(t, filepath.Join(item.Destination, "Game.exe"), 4096)
	pak := filepath.Join(item.Destination, "data", "content.pak")
	mkFile(t, pak, 100)
	r.seedRecords(item)
	r.s.wg.Wait()
	if got := r.get(item.ID); got.Status != StatusCompleted || got.GameID == "" {
		t.Fatalf("recovery: %s %s", got.Status, got.Error)
	}
	if data, err := os.ReadFile(pak); err != nil || len(data) != 2048 || exists(partial) {
		t.Fatalf("game data = %d bytes, err=%v", len(data), err)
	}
}

func TestLegacyMoveDoesNotStartAfterDismissal(t *testing.T) {
	r, item, partial := legacyMove(t)
	item.Status = StatusCancelled
	r.s.sweepPartialItem(t.Context(), item, false)
	r.s.wg.Wait()
	if !exists(partial) || exists(item.Destination) {
		t.Fatal("promoted files after owner record disappeared")
	}
}

func TestLegacyMoveLeavesFilesAddedBeforeTheRemoval(t *testing.T) {
	for _, which := range []string{"live", "partial", "original"} {
		t.Run(which, func(t *testing.T) {
			r, item, partial := legacyMove(t)
			mkFile(t, filepath.Join(item.Destination, "Game.exe"), 128)
			path := item.Destination
			if which == "partial" {
				path = partial
			}
			if which == "original" {
				path = item.ContentRoot
			}
			keep := filepath.Join(path, "later.sav")
			calls := 0
			r.reg.mu.Lock()
			r.reg.onGetGames = func() {
				calls++
				if calls == 3 {
					mkFile(t, keep, 48)
				}
			}
			r.reg.mu.Unlock()
			err := r.s.finishMovePartial(t.Context(), item, partial)
			if err == nil || !exists(keep) || !exists(filepath.Join(partial, "Game.exe")) || !exists(filepath.Join(item.Destination, "Game.exe")) {
				t.Fatalf("retired a changed copy: %v (library reads %d)", err, calls)
			}
		})
	}
}

func TestLegacyMoveRechecksOwnerEvenWithoutDestination(t *testing.T) {
	r, item, partial := legacyMove(t)
	exe := filepath.Join(partial, "Game.exe")
	calls := 0
	r.reg.setOnGetGames(func() {
		calls++
		if calls == 2 {
			r.reg.mu.Lock()
			r.reg.records = map[string]library.Game{"other": {ID: "other", InstallDir: partial, Executable: exe}}
			r.reg.mu.Unlock()
		}
	})
	if err := r.s.finishMovePartial(t.Context(), item, partial); err == nil || !exists(exe) || exists(item.Destination) {
		t.Fatalf("moved a newly registered game: %v", err)
	}
}

func TestMoveSnapshotDistinguishesReplacementWithSameSizeAndTimes(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "data", "same.bin")
	mkText(t, name, "old")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	before, err := inspectMoveTree(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := before.recheck(t.Context(), root, dir); err != nil {
		t.Fatalf("unchanged tree rejected: %v", err)
	}
	if err := os.Rename(name, filepath.Join(t.TempDir(), "saved.bin")); err != nil {
		t.Fatal(err)
	}
	mkText(t, name, "new")
	for _, path := range []string{"data/same.bin", "data"} {
		stamp := before[path].ModTime()
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(path)), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if err := before.recheck(t.Context(), root, dir); err == nil {
		t.Fatal("accepted a different file with the same size and modification time")
	}
}

func TestRetryDoesNotUseANewDownloadToDiscardAMovedGame(t *testing.T) {
	r, item, partial := legacyMove(t)
	item.Status = StatusInterrupted
	r.add(item)
	root := t.TempDir()
	source := portableSource(t, root, "Game")
	r.download(item.DownloadID, "Game", root)
	keep := filepath.Join(partial, "save.dat")
	mkText(t, keep, "only copy")
	if err := r.s.Retry(item.ID); err == nil {
		r.settle(item.ID)
		t.Error("accepted retry with a different source")
	} else if !errors.Is(err, errPartialRefused) {
		t.Fatalf("unexpected retry error: %v", err)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "only copy" || !exists(source) || r.get(item.ID).ContentRoot != item.ContentRoot {
		t.Fatalf("retry lost the partial or its ownership: %q, %v", data, err)
	}
}

func TestDismissKeepsAnotherMovesOnlyCopy(t *testing.T) {
	r, item, partial := legacyMove(t)
	item.Status = StatusInterrupted
	r.add(item)
	r.add(Installation{ID: "older", Type: TypePortable, Mode: ModeCopy, Destination: item.Destination, Status: StatusFailed})
	if err := r.s.Dismiss("older"); err != nil {
		t.Fatal(err)
	}
	r.s.wg.Wait()
	if !exists(filepath.Join(partial, "Game.exe")) {
		t.Fatal("dismissing a different record removed the only game copy")
	}
}
