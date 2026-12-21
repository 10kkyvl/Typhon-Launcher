package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Cancel at a checkpoint inside the first directory without depending on
// how quickly a particular filesystem or CI machine can unlink files.
type stopSweep struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *stopSweep) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestStagedSweepCanStopAndResumeInsideOneTree(t *testing.T) {
	for _, n := range []int{0, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			config := t.TempDir()
			s := mustServiceAt(t, config)
			staged := filepath.Join(base, "Game"+removingSuffix)
			later := filepath.Join(base, "Later"+removingSuffix)
			group := filepath.Join(staged, "data")
			const count = 310
			for i := 0; i < count; i++ {
				mkFile(t, filepath.Join(group, fmt.Sprintf("chunk-%03d", i)), 1)
			}
			mkFile(t, filepath.Join(later, "last"), 1)
			outside := filepath.Join(base, "outside")
			mkFile(t, filepath.Join(outside, "keep.sav"), 64)
			if err := os.Symlink(outside, filepath.Join(staged, "link")); err != nil {
				t.Logf("symlink unavailable: %v", err)
			}
			for _, dir := range []string{staged, later} {
				if err := s.removals.add(removalEntry{Path: dir}); err != nil {
					t.Fatal(err)
				}
			}
			entries, err := s.removals.load()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if n == 0 {
				cancel()
			}
			checkpoints := &stopSweep{Context: ctx, cancel: cancel, remaining: n}
			s.sweepRemovals(checkpoints, entries)
			left, err := os.ReadDir(group)
			if err != nil || len(left) == 0 || !exists(later) || ctx.Err() == nil {
				t.Fatalf("cancel did not stop the first sweep, left=%d err=%v", len(left), err)
			}
			if n == 0 && len(left) != count || n > 0 && len(left) == count {
				t.Fatalf("unexpected number of files after stopping: %d", len(left))
			}
			fresh := mustServiceAt(t, config)
			pending, err := fresh.removals.load()
			if err != nil || len(pending) != 2 {
				t.Fatalf("lost unfinished entries %v, %v", pending, err)
			}
			fresh.sweepRemovals(t.Context(), pending)
			if paths, err := fresh.PendingRemovals(); err != nil || len(paths) != 0 || exists(staged) || exists(later) || !exists(filepath.Join(outside, "keep.sav")) {
				t.Fatalf("recovery failed: %v, %v", paths, err)
			}
		})
	}
}

func TestShutdownPausesStagedCleanupAndWaitsForItsExit(t *testing.T) {
	config := t.TempDir()
	s := mustServiceAt(t, config)
	staged := filepath.Join(t.TempDir(), "Old"+removingSuffix)
	mkFile(t, filepath.Join(staged, "data"), 512)
	if err := s.removals.add(removalEntry{Path: staged}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	exited := make(chan struct{})
	s.hooks.removeStaged = func(ctx context.Context, path string) error {
		defer close(exited)
		close(started)
		select {
		case <-ctx.Done():
			return removeStagedTree(ctx, path)
		case <-time.After(10 * time.Second):
			t.Error("shutdown did not cancel the staged cleanup")
			return context.DeadlineExceeded
		}
	}
	if err := s.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		if err := s.ServiceShutdown(); err != nil {
			t.Error(err)
		}
		t.Fatal("sweep never started")
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	default:
		t.Fatal("shutdown returned with an active sweep")
	}
	if !exists(staged) {
		t.Fatal("canceled sweep deleted the tree")
	}
	requireJournalHolds(t, config, staged)
	fresh := newJournalRig(t, config, &fakeRegistrar{})
	fresh.restart(t)
	if exists(staged) {
		t.Fatal("next launch did not finish the cleanup")
	}
	requireJournalClear(t, config)
}

func TestStagedSweepRefusesReplacementBeforeRemovingAnyFiles(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "Old"+removingSuffix)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	before, err := stageIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "keep.sav")
	mkFile(t, keep, 64)
	if err := removeCheckedStage(t.Context(), dir, before); !errors.Is(err, errUnsafeRemoval) {
		t.Errorf("unexpected removal result: %v", err)
	}
	if !exists(keep) {
		t.Fatal("cleaned a replacement directory before checking its identity")
	}
}

func TestStagedSweepRefusesLinkToRenamedOriginal(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "Original"+removingSuffix)
	mkFile(t, filepath.Join(dir, "keep.sav"), 64)
	before, err := stageIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	moved := dir + ".moved"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(moved), dir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := removeCheckedStage(t.Context(), dir, before); !errors.Is(err, errUnsafeRemoval) {
		t.Errorf("unexpected result: %v", err)
	}
	if !exists(filepath.Join(moved, "keep.sav")) {
		t.Fatal("cleared a renamed directory through a replacement link")
	}
}
