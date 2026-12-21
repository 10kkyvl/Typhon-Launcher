package relocate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"typhon/internal/library"
)

// The move asks the update service whether the game is busy before it takes
// the library's hold; an update that started after that answer holds the game
// in the library, and the hold refuses the move with the update's code,
// before anything is made at the target.
func TestMoveOfAGameAnUpdateHoldsIsRefused(t *testing.T) {
	lib := newTestLibrary(t)
	s := newTestService(t, nil, lib, nil, fakeBusy{false}, fakeBusy{false})
	game, src := addTestGame(t, lib)
	release, err := lib.BeginUpdate(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	parent := t.TempDir()

	_, moveErr := s.MoveGame(game.ID, parent)

	if !errors.Is(moveErr, ErrUpdateBusy) {
		t.Fatalf("MoveGame during an update = %v, want ErrUpdateBusy", moveErr)
	}
	if jobs := s.List(); len(jobs) != 0 {
		t.Fatalf("jobs = %+v, want none", jobs)
	}
	if _, err := os.Stat(filepath.Join(src, "game.exe")); err != nil {
		t.Fatalf("source touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "Game")); err == nil {
		t.Fatal("target made despite the refusal")
	}
}

// A move's recovery meets an update of its game the same way: the job is left
// as it was for a later start, nothing is touched, and once the update is
// over the next recovery finishes the move.
func TestRecoveryOfAGameAnUpdateHoldsWaitsForIt(t *testing.T) {
	f := newRecoveryFixture(t, StageFailed, StageRepoint)
	release, err := f.lib.BeginUpdate(f.game.ID)
	if err != nil {
		t.Fatal(err)
	}
	srcBefore, targetBefore := snapshotTree(t, f.src), snapshotTree(t, f.target)

	f.s.recoverAll(context.Background())

	got := f.s.soleJob(t)
	if got.Stage != StageFailed || got.FailedAt != StageRepoint || got.RecoveryAttempts != 0 {
		t.Fatalf("job = %s/%q attempts=%d, want it left as it was", got.Stage, got.FailedAt, got.RecoveryAttempts)
	}
	if !reflect.DeepEqual(srcBefore, snapshotTree(t, f.src)) || !reflect.DeepEqual(targetBefore, snapshotTree(t, f.target)) {
		t.Fatal("recovery touched the data while the update held the game")
	}
	card, err := f.lib.Find(f.game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !samePathT(card.InstallDir, f.src) {
		t.Fatalf("card repointed to %s during the update", card.InstallDir)
	}

	release()
	f.s.recoverAll(context.Background())
	card, err = f.lib.Find(f.game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !samePathT(card.InstallDir, f.target) || len(f.s.List()) != 0 {
		t.Fatalf("after the update: card at %s, jobs %+v; want the move finished", card.InstallDir, f.s.List())
	}
}

// The reverse: an update registered while a move holds its game is refused
// (P2b of the fifth review).
func TestUpdateRegisteredDuringALiveMoveIsRefused(t *testing.T) {
	lib := newTestLibrary(t)
	s := newTestService(t, nil, lib, nil, nil, nil)
	game, src := addTestGame(t, lib)
	parent := t.TempDir()
	var applyErr error
	prev := renameDir
	renameDir = func(oldpath, newpath string) error {
		if err := prev(oldpath, newpath); err != nil {
			return err
		}
		if samePathT(oldpath, src) {
			mustMkdirFile(t, src, "game.exe", "version 2")
			_, applyErr = lib.ApplyInstalledUpdate(t.Context(), library.InstalledUpdate{ID: game.ID, InstallDir: src, Executable: filepath.Join(src, "game.exe"), Version: "2"})
		}
		return nil
	}
	t.Cleanup(func() { renameDir = prev })

	job, err := s.MoveGame(game.ID, parent)
	if err != nil {
		t.Fatal(err)
	}
	done := s.wait(job.ID)

	if !errors.Is(applyErr, library.ErrGameMoving) {
		t.Fatalf("ApplyInstalledUpdate during the move = %v, want library.ErrGameMoving", applyErr)
	}
	card, err := lib.Find(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if card.Version == "2" || !samePathT(card.InstallDir, filepath.Join(parent, "Game")) {
		t.Fatalf("card = %s v%q, move %s %q; want the moved game without the refused version", card.InstallDir, card.Version, done.Stage, done.Error)
	}
}

// And after a move finished: the update captured the old folder, and its
// registration must not bring the card back to it (P2 of the fifth review).
func TestUpdateRegisteredIntoTheOldFolderAfterAMoveIsRefused(t *testing.T) {
	forceCopyPath(t)
	lib := newTestLibrary(t)
	s := newTestService(t, nil, lib, nil, nil, nil)
	game, src := addTestGame(t, lib)
	save := mustMkdirFile(t, src, "save.dat", "progress")
	parent := t.TempDir()
	job, err := s.MoveGame(game.ID, parent)
	if err != nil {
		t.Fatal(err)
	}
	if done := s.wait(job.ID); done.Stage != "" {
		t.Fatalf("move ended %s %q, want it finished", done.Stage, done.Error)
	}
	target := filepath.Join(parent, "Game")
	mustMkdirFile(t, src, "game.exe", "version 2")

	_, applyErr := lib.ApplyInstalledUpdate(t.Context(), library.InstalledUpdate{ID: game.ID, InstallDir: src, Executable: filepath.Join(src, "game.exe"), Version: "2"})

	if !errors.Is(applyErr, library.ErrFolderChanged) {
		t.Fatalf("ApplyInstalledUpdate into the old folder = %v, want library.ErrFolderChanged", applyErr)
	}
	card, err := lib.Find(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !samePathT(card.InstallDir, target) {
		t.Fatalf("card at %s, want the moved copy %s", card.InstallDir, target)
	}
	if _, err := os.Stat(filepath.Join(target, filepath.Base(save))); err != nil {
		t.Fatalf("moved saves: %v", err)
	}
}

type installMoveCheck struct {
	held   bool
	refuse bool
	paths  []string
}

func (c *installMoveCheck) Busy(string) bool { return false }
func (c *installMoveCheck) ReserveMove(paths ...string) (func(), error) {
	if c.refuse {
		return nil, errors.New("not yet registered")
	}
	c.held = true
	c.paths = paths
	return func() { c.held = false }, nil
}

func TestMoveWaitsForInstallBeforeItHasAGameID(t *testing.T) {
	check := &installMoveCheck{refuse: true}
	lib := newTestLibrary(t)
	s := newTestService(t, nil, lib, nil, check, nil)
	game, src := addTestGame(t, lib)
	parent := t.TempDir()
	if job, err := s.MoveGame(game.ID, parent); !errors.Is(err, ErrInstallBusy) {
		if err == nil {
			s.wait(job.ID)
		}
		t.Fatalf("move into an install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, "game.exe")); err != nil {
		t.Fatal(err)
	}
	check.refuse = false
	target := filepath.Join(parent, filepath.Base(src))
	job, err := s.MoveGame(game.ID, parent)
	if err != nil {
		t.Fatal(err)
	}
	done := s.wait(job.ID)
	g, err := lib.Find(game.ID)
	if err != nil || !samePathT(g.InstallDir, target) || len(s.List()) != 0 || check.held || !reflect.DeepEqual(check.paths, []string{src, target, target + stagingSuffix}) {
		t.Fatalf("job %s, holds %+v", done.Stage, check)
	}
}

func TestRecoveryWaitsForUnregisteredInstall(t *testing.T) {
	f := newRecoveryFixture(t, StageFailed, StageRepoint)
	check := &installMoveCheck{refuse: true}
	f.s.inst = check
	f.s.recoverAll(t.Context())
	current, err := f.s.jobSnapshot(f.job.ID)
	if err != nil || current.RecoveryAttempts != 0 || !sameStage(current, f.job) {
		t.Fatalf("changed journal during install: %+v %v", current, err)
	}
	check.refuse = false
	f.s.recoverAll(t.Context())
	g, err := f.lib.Find(f.game.ID)
	if err != nil || !samePathT(g.InstallDir, f.target) || check.held {
		t.Fatalf("recovery ended at %q, hold=%v, err=%v", g.InstallDir, check.held, err)
	}
}

func TestOnlyAResumableMoveBlocksTheNextUpdate(t *testing.T) {
	for _, tc := range []struct {
		stage, failed Stage
		orphan, want  bool
	}{
		{StageFailed, StageRepoint, false, true},
		{StageFailed, StageCleanup, false, true},
		{StageFailed, StageCommit, false, true},
		{StageFailed, StagePrepare, false, true},
		{StageRepoint, "", false, true},
		{StageFailed, StageCopy, false, false},
		{StageFailed, StageRepoint, true, false},
		{StageCancelled, "", false, false},
		{StageDone, "", false, false},
	} {
		dir := t.TempDir()
		job := Job{ID: "j", GameID: "a", Stage: tc.stage, FailedAt: tc.failed, Orphaned: tc.orphan}
		if err := newStore(dir).saveJournal([]Job{job}); err != nil {
			t.Fatal(err)
		}
		s, err := NewServiceAt(dir, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s.RecoveryPending("a") != tc.want || s.RecoveryPending("b") {
			t.Fatalf("move %+v, want pending=%v for a only", job, tc.want)
		}
	}
}
