//go:build darwin || linux

package relocate

import (
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/hashdir"
)

// A loop gives us a stat error reliably even as an administrator. A
// temporarily inaccessible folder is not proof that a rename succeeded.
func TestMoveRecoveryWaitsForReadablePaths(t *testing.T) {
	for _, stage := range []Stage{StagePrepare, StageCopy, StageVerify, StageCommit, StageRepoint, StageCleanup} {
		t.Run(string(stage), func(t *testing.T) {
			dir := t.TempDir()
			job := Job{ID: "held", Scope: ScopeGame, GameID: itemScreenshots, Stage: stage,
				Source: filepath.Join(dir, "old"), Target: filepath.Join(dir, "new"), Staging: filepath.Join(dir, "stage")}
			unreadable := job.Source
			if stage == StageCommit {
				unreadable = job.Staging
			}
			if err := os.Symlink(unreadable, unreadable); err != nil {
				t.Fatal(err)
			}
			if stage == StageCopy || stage == StageVerify {
				mustMkdirFile(t, job.Staging, "data", "kept")
			}
			s := newRecoverTestService(t, job)
			if err := s.st.saveManifest(job.ID, hashdir.Manifest{}); err != nil {
				t.Fatal(err)
			}
			switch stage {
			case StagePrepare:
				s.recoverPrepare(t.Context(), job)
			case StageCopy, StageVerify:
				s.recoverCopyOrVerify(job)
			case StageCommit:
				s.recoverCommit(t.Context(), job)
			case StageRepoint:
				if s.repointSafe(t.Context(), job) {
					t.Error("allowed repoint before reading source")
				}
			case StageCleanup:
				s.recoverCleanup(t.Context(), job)
			}
			jobs, err := s.st.loadJournal()
			if err != nil || len(jobs) != 1 || stageOf(jobs[0]) != stage {
				t.Errorf("recovery no longer pending: %+v, %v", jobs, err)
			}
			if _, err := s.st.loadManifest(job.ID); err != nil {
				t.Errorf("lost recovery manifest: %v", err)
			}
		})
	}
}
