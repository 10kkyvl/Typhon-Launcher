package download

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/settings"
)

func TestMoveTreeCopiesAndVerifiesWhenAnOpenFileBlocksTheRename(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data", "GameB/other.bin": "more"}
	root := t.TempDir()
	old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
	writeTree(t, old, files)
	holdOpen(t, filepath.Join(old, "GameA", "file.bin"))

	err := moveTreeIfPresent(t.Context(), old, next)

	if err == nil {
		t.Fatal("the old root was removed under an open file")
	}
	assertTree(t, next, files)
	if _, err := os.Stat(next + ".repoint-staging"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the staging copy was left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Join(old, "GameA", "file.bin")); err != nil {
		t.Fatalf("the file that is still open must stay where it is: %v", err)
	}
}

func TestMoveTreeRetryFinishesAfterTheLockThatStoppedTheRemovalIsGone(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data", "GameB/other.bin": "more", "GameB/deep/x.bin": "x"}
	root := t.TempDir()
	old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
	writeTree(t, old, files)
	held := holdOpen(t, filepath.Join(old, "GameA", "file.bin"))

	first := moveTreeIfPresent(t.Context(), old, next)

	if !errors.Is(first, errRepointOldRootStuck) {
		t.Fatalf("first attempt = %v, want errRepointOldRootStuck: the data is moved, only the old folder is stuck", first)
	}
	assertTree(t, next, files)
	if _, err := os.Stat(filepath.Join(old, "GameB", "other.bin")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("setup: the removal was expected to get through the files nothing holds: %v", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}

	if err := moveTreeIfPresent(t.Context(), old, next); err != nil {
		t.Fatalf("retry once the file is free: %v", err)
	}

	if _, err := os.Stat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old root still present: %v", err)
	}
	assertTree(t, next, files)
}

// lockedOldRoot is a downloads tree whose rename is stopped by an open handle
// on a file next to the download, so the copy fallback runs and the removal of
// the old root deletes the download's own files but not the held one.
type lockedOldRoot struct {
	m                *Manager
	oldRoot, newRoot string
	gameDir, newGame string
	held             *os.File
}

func newLockedOldRoot(t *testing.T) lockedOldRoot {
	t.Helper()
	cfg := settings.Defaults()
	cfg.SeedAfterDownload = true
	m, _ := newManagerWithSettings(t, cfg)
	m.client = offlineClient(t)
	d, mi := realDownload(t, m, "a", StatusCompleted, true)
	base := t.TempDir()
	oldRoot, newRoot := filepath.Join(base, "old"), filepath.Join(base, "new")
	gameDir := filepath.Join(oldRoot, "GameA")
	if err := os.MkdirAll(oldRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(d.Destination, gameDir); err != nil {
		t.Fatal(err)
	}
	setItem(m, "a", func(d *Download) { d.Destination = gameDir })
	saveList(t, m)
	attachReal(t, m, m.client, "a", mi, gameDir)
	writeTree(t, oldRoot, map[string]string{"Other/lock.bin": "held"})
	held := holdOpen(t, filepath.Join(oldRoot, "Other", "lock.bin"))
	return lockedOldRoot{m: m, oldRoot: oldRoot, newRoot: newRoot, gameDir: gameDir, newGame: filepath.Join(newRoot, "GameA"), held: held}
}

func savedDestination(t *testing.T, m *Manager, id string) string {
	t.Helper()
	reloaded, err := newManagerAt(m.store.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	closePieceCompletionOnCleanup(t, reloaded)
	withTestContext(t, reloaded)
	if err := reloaded.loadLocked(); err != nil {
		t.Fatal(err)
	}
	got, err := reloaded.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return got.Destination
}

// The removal of the old root stops on a held file after it has deleted the
// download's own files: the verified copy under the new root is the only
// complete one, so the record follows it and its engine comes back there,
// while the leftover is still reported for the caller's retry.
func TestRepointFollowsTheVerifiedCopyWhenTheOldRootCannotBeFullyRemoved(t *testing.T) {
	r := newLockedOldRoot(t)

	err := r.m.Repoint(t.Context(), r.oldRoot, r.newRoot)
	r.m.wg.Wait()

	if !errors.Is(err, errRepointOldRootStuck) {
		t.Fatalf("Repoint = %v, want errRepointOldRootStuck so the caller retries the cleanup", err)
	}
	if _, statErr := os.Stat(filepath.Join(r.gameDir, "payload.bin")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("setup: the removal was expected to delete the download's payload under the old root: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(r.newGame, "payload.bin")); statErr != nil {
		t.Fatalf("the verified copy is missing: %v", statErr)
	}
	if got := mustGet(t, r.m, "a").Destination; got != r.newGame {
		t.Fatalf("destination = %q, want %q: the record points at a folder whose files are gone", got, r.newGame)
	}
	if got := savedDestination(t, r.m, "a"); got != r.newGame {
		t.Fatalf("saved destination = %q, want %q", got, r.newGame)
	}
	if !hasEngine(r.m, "a") {
		t.Fatal("the engine was not restored after the files moved")
	}

	if err := r.held.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.m.Repoint(t.Context(), r.oldRoot, r.newRoot); err != nil {
		t.Fatalf("retry of the cleanup: %v", err)
	}
	r.m.wg.Wait()
	if _, statErr := os.Stat(r.oldRoot); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("old root after the retry: %v", statErr)
	}
	if got := mustGet(t, r.m, "a").Destination; got != r.newGame {
		t.Fatalf("destination after the retry = %q, want %q", got, r.newGame)
	}
	if got := savedDestination(t, r.m, "a"); got != r.newGame {
		t.Fatalf("saved destination after the retry = %q, want %q", got, r.newGame)
	}
}

// When the rebased records cannot be saved, memory keeps what is on disk: no
// record moves only in memory.
func TestRepointWithAStuckOldRootKeepsRecordsWhenTheSaveFails(t *testing.T) {
	r := newLockedOldRoot(t)
	blockDownloadsFile(t, r.m)

	err := r.m.Repoint(t.Context(), r.oldRoot, r.newRoot)
	r.m.wg.Wait()

	if err == nil {
		t.Fatal("Repoint succeeded although the records were not saved")
	}
	if !errors.Is(err, errRepointOldRootStuck) {
		t.Fatalf("Repoint = %v, want the leftover reported as well", err)
	}
	if got := mustGet(t, r.m, "a").Destination; got != r.gameDir {
		t.Fatalf("destination = %q, want the saved %q: a record moved only in memory", got, r.gameDir)
	}
	if _, statErr := os.Stat(filepath.Join(r.newGame, "payload.bin")); statErr != nil {
		t.Fatalf("the verified copy is missing: %v", statErr)
	}
}

func TestMoveTreeRetryReportsAnOldRootThatStaysLocked(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data"}
	root := t.TempDir()
	old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
	writeTree(t, old, files)
	writeTree(t, next, files)
	holdOpen(t, filepath.Join(old, "GameA", "file.bin"))

	err := moveTreeIfPresent(t.Context(), old, next)

	if !errors.Is(err, errRepointOldRootStuck) {
		t.Fatalf("error = %v, want errRepointOldRootStuck", err)
	}
	assertTree(t, next, files)
}
