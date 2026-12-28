package relocate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typhon/internal/download"
	"typhon/internal/hashdir"
)

func TestMoveKeepsFilesCreatedAfterRename(t *testing.T) {
	lib := newTestLibrary(t)
	game, src := addTestGame(t, lib)
	s := newTestService(t, nil, lib, nil, nil, nil)
	waitUntil(t, "startup recovery", func() bool { return !s.WorkRunning() })
	prev := renameDir
	renameDir = func(old, next string) error {
		if err := prev(old, next); err != nil {
			return err
		}
		return createNewSave(old)
	}
	t.Cleanup(func() { renameDir = prev })

	job, err := s.MoveGame(game.ID, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.wait(job.ID)
	card, err := lib.Find(game.ID)
	if err != nil || !samePathT(card.InstallDir, job.Target) || len(journalOf(t, s)) != 0 {
		t.Fatalf("move did not finish at %s: %+v, %v", job.Target, card, err)
	}
	if got, err := os.ReadFile(filepath.Join(src, "save.dat")); err != nil || string(got) != "fresh" {
		t.Fatalf("new save at the old path = %q, %v", got, err)
	}
}

func createNewSave(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(path, "save.dat"), []byte("fresh"), 0o600)
}

type downloadsRecreatingSource struct{ download.Manager }

func (*downloadsRecreatingSource) Repoint(_ context.Context, old, next string) error {
	if err := os.MkdirAll(filepath.Dir(next), 0o755); err != nil {
		return err
	}
	if err := os.Rename(old, next); err != nil {
		return err
	}
	return createNewSave(old)
}

func TestRecoveryKeepsFilesCreatedAfterDownloadsRepoint(t *testing.T) {
	set := newTestSettings(t)
	cfg := set.GetSettings()
	root, err := set.ProposeLibraryPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, filepath.Base(cfg.DownloadsPath))
	mustMkdirFile(t, cfg.DownloadsPath, "part.bin", "data")
	dir := t.TempDir()
	job := failedDownloadsJob("lib", cfg.DownloadsPath, target)
	if err := newStore(dir).saveJournal([]Job{job}); err != nil {
		t.Fatal(err)
	}
	s, err := NewServiceAt(dir, set, newTestLibrary(t), &downloadsRecreatingSource{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.recoverAll(t.Context())
	if !samePathT(set.GetSettings().LibraryPath, root) || len(journalOf(t, s)) != 0 {
		t.Fatalf("library did not finish moving to %s: %+v", root, s.List())
	}
	if got, err := os.ReadFile(filepath.Join(target, "part.bin")); err != nil || string(got) != "data" {
		t.Fatalf("moved download = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(cfg.DownloadsPath, "save.dat")); err != nil || string(got) != "fresh" {
		t.Fatalf("new file in old downloads folder = %q, %v", got, err)
	}
}

func TestRecoveryChecksCopyEvenWithoutSource(t *testing.T) {
	f := newRecoveryFixture(t, StageFailed, StageRepoint)
	moved := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(f.src, moved); err != nil {
		t.Fatal(err)
	}
	mustMkdirFile(t, f.target, "game.exe", "lost")
	f.s.recoverAll(t.Context())
	card, err := f.lib.Find(f.game.ID)
	if err != nil || !samePathT(card.InstallDir, f.src) {
		t.Fatalf("card repointed to a corrupt copy: %q, %v", card.InstallDir, err)
	}
	if got := f.s.soleJob(t); got.Stage != StageFailed || got.FailedAt != "" || !strings.Contains(got.Error, "relocate.verify_failed") {
		t.Fatalf("expected terminal verification failure, got %+v", got)
	}
}

func TestRecoveryKeepsSaveWrittenDuringTargetVerification(t *testing.T) {
	f := newRecoveryFixture(t, StageFailed, StageRepoint)
	prev := verifyTree
	written := false
	verifyTree = func(ctx context.Context, dir string, m hashdir.Manifest, progress func(hashdir.Progress)) (hashdir.Result, error) {
		if !written && samePathT(dir, f.target) {
			mustMkdirFile(t, f.src, "save.dat", "fresh")
			written = true
		}
		return prev(ctx, dir, m, progress)
	}
	t.Cleanup(func() { verifyTree = prev })
	f.s.recoverAll(t.Context())
	f.s.recoverAll(t.Context())
	if got, err := os.ReadFile(filepath.Join(f.src, "save.dat")); err != nil || string(got) != "fresh" {
		t.Fatalf("save written during recovery = %q, %v", got, err)
	}
	if card, err := f.lib.Find(f.game.ID); err != nil || !samePathT(card.InstallDir, f.src) {
		t.Fatalf("card left the updated source: %q, %v", card.InstallDir, err)
	}
}

func TestMoveRechecksSourceAfterCopy(t *testing.T) {
	for _, existing := range []bool{false, true} {
		lib := newTestLibrary(t)
		game, source := addTestGame(t, lib)
		s := newTestService(t, nil, lib, nil, nil, nil)
		waitUntil(t, "startup recovery", func() bool { return !s.WorkRunning() })
		forceCopyPath(t)
		if existing {
			mustMkdirFile(t, source, "save.dat", "older")
		}
		prev := afterCopyBeforeVerify
		afterCopyBeforeVerify = func(string) {
			if err := createNewSave(source); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() { afterCopyBeforeVerify = prev })

		job, err := s.MoveGame(game.ID, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		final := s.wait(job.ID)
		if b, err := os.ReadFile(filepath.Join(source, "save.dat")); err != nil || string(b) != "fresh" {
			t.Errorf("existing=%t: source save = %q, %v", existing, b, err)
		}
		if card, err := lib.Find(game.ID); err != nil || !samePathT(card.InstallDir, source) || final.Stage != StageFailed {
			t.Errorf("existing=%t: expected move to stop at original game, got %s, %q, %v", existing, final.Stage, card.InstallDir, err)
		}
	}
}

func TestMoveKeepsStagingWhenSourceDisappearsAfterCopy(t *testing.T) {
	lib := newTestLibrary(t)
	game, source := addTestGame(t, lib)
	s := newTestService(t, nil, lib, nil, nil, nil)
	waitUntil(t, "startup recovery", func() bool { return !s.WorkRunning() })
	forceCopyPath(t)
	prev := afterCopyBeforeVerify
	afterCopyBeforeVerify = func(string) {
		if err := os.Rename(source, source+".offline"); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { afterCopyBeforeVerify = prev })

	job, err := s.MoveGame(game.ID, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	final := s.wait(job.ID)
	if final.Stage != StageFailed || exists(job.Target) {
		t.Fatalf("missing source should prevent the commit, got %+v", final)
	}
	if data, err := os.ReadFile(filepath.Join(job.Target+stagingSuffix, "game.exe")); err != nil || string(data) != "stub" {
		t.Fatalf("staging copy = %q, %v", data, err)
	}
}
