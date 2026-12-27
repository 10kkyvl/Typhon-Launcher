//go:build windows

package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockedPartialCannotPublishAPlayableDestination(t *testing.T) {
	s := mustServiceAt(t, t.TempDir())
	games := t.TempDir()
	dest := filepath.Join(games, "Game")
	partial := portableSource(t, games, "Game"+partialSuffix)
	held, err := os.Open(filepath.Join(partial, "data", "content.pak"))
	if err != nil {
		t.Fatal(err)
	}
	commitErr := s.commit(t.Context(), partial, dest)
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed commit published a directory that recovery could register: stat %v, commit %v", err, commitErr)
	}
	var renameErr *os.LinkError
	if !errors.Is(commitErr, errFilesLocked) || !errors.As(commitErr, &renameErr) {
		t.Fatalf("expected a locked folder and its rename error, got %v", commitErr)
	}
	if err := s.commit(t.Context(), partial, dest); err != nil {
		t.Fatalf("commit after releasing lock: %v", err)
	}
	if !exists(filepath.Join(dest, "Game.partial.exe")) || !exists(filepath.Join(dest, "data", "content.pak")) {
		t.Fatal("retry lost part of the installation")
	}
}
