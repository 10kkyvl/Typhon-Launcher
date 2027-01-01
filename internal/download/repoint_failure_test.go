package download

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/settings"
)

// Repoint drops every engine before moving the files. When the move itself
// fails, the downloads are still where they were and must keep seeding:
// the engines come back and the records keep their old destinations.
func TestRepointFailureRestoresTheEnginesAndKeepsDestinations(t *testing.T) {
	cfg := settings.Defaults()
	cfg.SeedAfterDownload = true
	m, _ := newManagerWithSettings(t, cfg)
	m.client = offlineClient(t)
	d, mi := realDownload(t, m, "a", StatusCompleted, true)
	// The seed data moves under an explicit root so that oldRoot and newRoot
	// are siblings, not the shared temp parent.
	oldRoot := filepath.Join(t.TempDir(), "old")
	gameDir := filepath.Join(oldRoot, "GameA")
	if err := os.MkdirAll(oldRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(d.Destination, gameDir); err != nil {
		t.Fatal(err)
	}
	setItem(m, "a", func(d *Download) { d.Destination = gameDir })
	d = mustGetPtr(m, "a")
	attachReal(t, m, m.client, "a", mi, gameDir)

	// A non-empty directory at the new location makes the move refuse (it
	// never replaces anything but an empty directory).
	newRoot := filepath.Join(t.TempDir(), "new")
	occupied := filepath.Join(newRoot, filepath.Base(d.Destination))
	if err := os.MkdirAll(occupied, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "someone-elses.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := m.Repoint(t.Context(), oldRoot, newRoot)
	if err == nil {
		t.Fatal("Repoint succeeded although the target directory is occupied")
	}
	if errors.Is(err, errRepointNested) || errors.Is(err, errRepointSamePath) {
		t.Fatalf("fixture error, the move itself never ran: %v", err)
	}
	m.wg.Wait()

	got := mustGet(t, m, "a")
	if got.Destination != d.Destination {
		t.Fatalf("destination = %q after a failed move, want the old %q", got.Destination, d.Destination)
	}
	if got.Status != StatusCompleted || got.Error != "" {
		t.Fatalf("download = %s error=%q after a failed move, want completed without an error", got.Status, got.Error)
	}
	if !hasEngine(m, "a") {
		t.Fatal("the engine was dropped for the move and never came back; seeding stopped until restart")
	}
	if _, statErr := os.Stat(filepath.Join(d.Destination, "payload.bin")); statErr != nil {
		t.Fatalf("payload moved or lost: %v", statErr)
	}
}

// Once the manager is shutting down, Repoint must refuse instead of adding a
// restore goroutine behind ServiceShutdown's wait.
func TestRepointRefusesWhileTheManagerIsClosing(t *testing.T) {
	m := managerWithClient(t, 2)
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
	err := m.Repoint(t.Context(), filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new"))
	if !errors.Is(err, errUnavailable) {
		t.Fatalf("Repoint while closing = %v, want %v", err, errUnavailable)
	}
}

func mustGetPtr(m *Manager, id string) *Download {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.findLocked(id)
}

func TestRepointRestoresFilesWhenTheQueueCannotBeSaved(t *testing.T) {
	m := newTestManager(t, 2)
	parent := t.TempDir()
	oldRoot, next := filepath.Join(parent, "old"), filepath.Join(parent, "next")
	dest := filepath.Join(oldRoot, "Game")
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(dest, "data")
	if err := os.WriteFile(payload, []byte("game"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.addRepointItem("a", dest, StatusPaused, nil)
	breakStore(t, m)
	err := m.Repoint(t.Context(), oldRoot, next)
	m.wg.Wait()
	if !errors.Is(err, errSaveFailed) {
		t.Fatalf("expected queue save failure, got %v", err)
	}
	if item := mustGet(t, m, "a"); item.Destination != dest {
		t.Fatalf("destination after rollback: %q", item.Destination)
	}
	if data, err := os.ReadFile(payload); err != nil || string(data) != "game" {
		t.Fatalf("payload after rollback: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(next, "Game", "data")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("duplicate payload after rollback: %v", err)
	}
}

func TestRepointSaveFailureNeverMovesAnExistingTreeBack(t *testing.T) {
	for _, left := range []bool{false, true} {
		name := "missing old folder"
		if left {
			name = "partially removed old folder"
		}
		t.Run(name, func(t *testing.T) {
			m := mustManagerAt(t, t.TempDir())
			root := t.TempDir()
			old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
			files := map[string]string{"Game/data.bin": "download", "Other/save.dat": "unrelated"}
			writeTree(t, next, files)
			if left {
				writeTree(t, old, map[string]string{"Game/data.bin": "download"})
			}
			dest := filepath.Join(old, "Game")
			m.addRepointItem("a", dest, StatusPaused, nil)
			blockDownloadsFile(t, m)
			err := m.Repoint(t.Context(), old, next)
			m.wg.Wait()
			if !errors.Is(err, errSaveFailed) {
				t.Fatalf("expected a queue save failure: %v", err)
			}
			assertTree(t, next, files)
			if got := mustGet(t, m, "a"); got.Destination != dest {
				t.Fatalf("destination changed to %s", got.Destination)
			}
			if err := os.Remove(filepath.Join(m.store.dir, "downloads.json")); err != nil {
				t.Fatal(err)
			}
			if err := m.Repoint(t.Context(), old, next); err != nil {
				t.Fatalf("retry: %v", err)
			}
			m.wg.Wait()
			if got := persistedRecords(t, m)[0].Destination; got != filepath.Join(next, "Game") {
				t.Fatalf("saved destination after retry: %s", got)
			}
			assertTree(t, next, files)
		})
	}
}
