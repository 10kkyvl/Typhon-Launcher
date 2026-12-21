package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOptionalPaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := Exists(file); err != nil || !ok {
		t.Fatalf("existing file: %v, %v", ok, err)
	}
	for _, path := range []string{"", filepath.Join(dir, "already-gone")} {
		if ok, err := Exists(path); err != nil || ok {
			t.Errorf("missing path %q: %v, %v", path, ok, err)
		}
		if err := RemoveTree(path); err != nil {
			t.Error(err)
		}
	}
	if err := RemoveIfExists(dir); err == nil {
		t.Fatal("expected an error removing a nonempty directory as a file")
	}
	for range 2 {
		if err := RemoveIfExists(file); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
}
