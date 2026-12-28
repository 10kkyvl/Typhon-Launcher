//go:build !windows

package download

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
)

func TestCopyTreeRecreatesSymlinksAsLinks(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	writeTree(t, src, map[string]string{"real.txt": "payload"})
	links := map[string]string{"alias.txt": "real.txt", "dangling.txt": "nowhere.txt"}
	for link, target := range links {
		if err := os.Symlink(target, filepath.Join(src, link)); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(t.TempDir(), "dst")

	if err := copyTree(t.Context(), src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}

	for link, want := range links {
		got, err := os.Readlink(filepath.Join(dst, link))
		if err != nil {
			t.Fatalf("%s was not copied as a link: %v", link, err)
		}
		if got != want {
			t.Fatalf("%s points at %q, want %q", link, got, want)
		}
	}
	assertTree(t, dst, map[string]string{"real.txt": "payload"})
	if info, err := os.Lstat(filepath.Join(dst, "real.txt")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("the regular file became a link: %v", err)
	}
}

func TestCopyTreeRefusesAFileThatIsNeitherRegularNorALink(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	writeTree(t, src, map[string]string{"real.txt": "payload"})
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := copyTree(t.Context(), src, filepath.Join(t.TempDir(), "dst"))

	if !errors.Is(err, errRepointNonRegular) {
		t.Fatalf("error = %v, want errRepointNonRegular: dropping the file would lose it with the source", err)
	}
	assertTree(t, src, map[string]string{"real.txt": "payload"})
}

func repointCopyFixture(t *testing.T, contents string) (string, string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can rename entries in a read-only folder")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	old := filepath.Join(locked, "old")
	writeTree(t, old, map[string]string{"data": contents})
	if err := os.Chmod(locked, 0o500); err != nil { //nolint:gosec // G302: owner needs traversal on this temporary directory.
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(locked, 0o700); err != nil { //nolint:gosec // G302: owner needs traversal on this temporary directory.
			t.Errorf("unlock: %v", err)
		}
	})
	return old, filepath.Join(root, "next")
}

func TestRepointCopyLeavesUnownedStagingAlone(t *testing.T) {
	old, next := repointCopyFixture(t, "download")
	foreign := next + ".repoint-staging"
	writeTree(t, foreign, map[string]string{"unrelated": "keep"})
	err := moveTreeIfPresent(t.Context(), old, next)
	if !errors.Is(err, errRepointOldRootStuck) {
		t.Fatalf("expected a copied tree and a locked source folder: %v", err)
	}
	assertTree(t, next, map[string]string{"data": "download"})
	assertTree(t, foreign, map[string]string{"unrelated": "keep"})
}

// Use the copy loop's cancellation check as a deterministic point to
// write new data after the old bytes have reached staging.
type changeAfterCopy struct {
	context.Context
	once      sync.Once
	old, next string
	err       error
}

func (c *changeAfterCopy) Err() error {
	staged, err := filepath.Glob(c.next + ".repoint-staging*/data")
	if err != nil {
		return err
	}
	if len(staged) == 1 {
		if data, err := os.ReadFile(staged[0]); err == nil && string(data) == "before" {
			c.once.Do(func() { c.err = os.WriteFile(filepath.Join(c.old, "data"), []byte("latest"), 0o600) })
		}
	}
	return c.Context.Err()
}

func TestRepointCopyKeepsAChangedSource(t *testing.T) {
	old, next := repointCopyFixture(t, "before")
	ctx := &changeAfterCopy{Context: t.Context(), old: old, next: next}
	err := moveTreeIfPresent(ctx, old, next)
	if ctx.err != nil {
		t.Fatal(ctx.err)
	}
	if !errors.Is(err, errRepointVerifyFailed) {
		t.Errorf("changed source was not detected: %v", err)
	}
	assertTree(t, old, map[string]string{"data": "latest"})
	if _, err := os.Lstat(next); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale tree published: %v", err)
	}
}
