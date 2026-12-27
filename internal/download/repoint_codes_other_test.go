//go:build !windows

package download

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"typhon/internal/uierr"
)

func TestRepointNamesAnUnsupportedFileByCode(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	writeTree(t, src, map[string]string{"real.txt": "payload"})
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := copyTree(t.Context(), src, filepath.Join(t.TempDir(), "dst"))

	if got := uierr.Code(err); got != "download.repoint_non_regular" {
		t.Fatalf("code = %q, want download.repoint_non_regular (error %v)", got, err)
	}
	if !errors.Is(err, errRepointNonRegular) {
		t.Fatalf("error = %v, want errRepointNonRegular reachable", err)
	}
}

// The old folder sits in a folder that refuses to unlink it: the tree is
// already at the new place, only the old one stays.
func TestRepointNamesAnOldFolderLeftBehindByCode(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes entries of a read-only folder")
	}
	files := map[string]string{"GameA/file.bin": "data"}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	old, next := filepath.Join(locked, "old"), filepath.Join(root, "new")
	writeTree(t, old, files)
	writeTree(t, next, files)
	//nolint:gosec // G302: a folder that refuses to unlink its entries is the case under test
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		//nolint:gosec // G302: the folder gets its usual mode back, or t.TempDir() cannot remove it
		if err := os.Chmod(locked, 0o755); err != nil {
			t.Errorf("unlock %s: %v", locked, err)
		}
	})

	err := moveTreeIfPresent(t.Context(), old, next)

	if got := uierr.Code(err); got != "download.repoint_old_root_left" {
		t.Fatalf("code = %q, want download.repoint_old_root_left (error %v)", got, err)
	}
	if !errors.Is(err, errRepointOldRootStuck) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("error = %v, want errRepointOldRootStuck with the removal's cause", err)
	}
	assertTree(t, next, files)
}
