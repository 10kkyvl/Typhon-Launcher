package install

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// blockPartialRemoval подменяет удаление .partial: оно сообщает о начале и стоит,
// пока тест его не отпустит, а затем удаляет по-настоящему.
func blockPartialRemoval(t *testing.T, s *Service) (started <-chan string, release func()) {
	t.Helper()
	begun := make(chan string, 4)
	gate := make(chan struct{})
	s.hooks.removeStaged = func(_ context.Context, path string) error {
		begun <- path
		<-gate
		return os.RemoveAll(path)
	}
	released := false
	release = func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(release)
	return begun, release
}

func partialRecord(r *rig, id string, status Status) (Installation, string) {
	r.t.Helper()
	dest := filepath.Join(r.games, id)
	partial := dest + partialSuffix
	mkFile(r.t, filepath.Join(partial, "data.bin"), 64)
	item := Installation{ID: id, Name: id, Type: TypePortable, Status: status, Destination: dest, Mode: ModeCopy}
	r.add(item)
	return item, partial
}

// Подметание .partial после Cancel и Dismiss идёт в фоне, но принадлежит сервису:
// выключение дожидается его (инвариант 19), иначе процесс завершается посреди
// удаления каталога.
func TestShutdownWaitsForThePartialSweep(t *testing.T) {
	cases := []struct {
		name   string
		status Status
		do     func(r *rig, id string) error
	}{
		{"Dismiss of a failed install", StatusFailed, func(r *rig, id string) error { return r.s.Dismiss(id) }},
		{"Cancel of a pending install", StatusPending, func(r *rig, id string) error { return r.s.Cancel(id) }},
		{"cancellation confirmed by a resumed worker", StatusInstalling, func(r *rig, id string) error {
			r.s.cancelResumed(r.s.ctx, id)
			return nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			started, release := blockPartialRemoval(t, r.s)
			item, partial := partialRecord(r, "sweep1", tc.status)

			if err := tc.do(r, item.ID); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-started:
				pending, err := r.s.PendingRemovals()
				if got != partial+removingSuffix || err != nil || len(pending) != 1 || pending[0] != got || exists(partial) {
					t.Fatalf("sweeping %q before staging %q and journaling it: pending %v, %v", got, partial, pending, err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the partial sweep never started")
			}

			down := make(chan struct{})
			go func() {
				defer close(down)
				r.shutdown()
			}()
			select {
			case <-down:
				t.Fatal("ServiceShutdown returned while the partial sweep was still running")
			case <-time.After(150 * time.Millisecond):
			}
			release()
			select {
			case <-down:
			case <-time.After(15 * time.Second):
				t.Fatal("ServiceShutdown never returned after the sweep finished")
			}
			if exists(partial) {
				t.Fatalf("%s survived the sweep that shutdown waited for", partial)
			}
		})
	}
}

func TestRetryWhileOldPartialIsAlreadyStaged(t *testing.T) {
	r := newRig(t)
	dest := archiveSource(t, r, "game.zip", func(path string) { writeZip(t, path, gameZipEntries()) })
	item := Installation{ID: "retry", DownloadID: "d1", Name: "Game", Type: TypeArchiveZip,
		Status: StatusInterrupted, Destination: dest, Owned: true}
	r.add(item)
	mkFile(t, filepath.Join(dest+partialSuffix, "old.bin"), 16)
	started, release := blockPartialRemoval(t, r.s)
	defer release()
	r.s.spawnSweep(t.Context(), item)
	select {
	case path := <-started:
		if path != dest+partialSuffix+removingSuffix {
			t.Fatalf("staged %q", path)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("old partial never staged")
	}
	if err := r.s.Retry(item.ID); err != nil {
		t.Fatalf("retry after staging: %v", err)
	}
	release()
	done := r.settle(item.ID)
	if done.Status != StatusCompleted || !exists(filepath.Join(dest, "Game.exe")) {
		t.Fatalf("retry did not survive cleanup: %s, %s", done.Status, done.Error)
	}
}
