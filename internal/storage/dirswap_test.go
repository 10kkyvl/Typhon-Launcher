package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectorySwapLeavesBothVersionsUntilTheOwnerCleansUp(t *testing.T) {
	base := t.TempDir()
	paths := DirectorySwap{Current: filepath.Join(base, "live"), Previous: filepath.Join(base, "old"), Staging: filepath.Join(base, "new")}
	put := func(dir, text string) {
		t.Helper()
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "save"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := func(dir, text string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "save"))
		if err != nil || string(data) != text {
			t.Fatalf("%s contains %q, %v", dir, data, err)
		}
	}
	inspect := func() SwapState {
		t.Helper()
		state, err := paths.Inspect()
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	put(paths.Current, "A")
	put(paths.Staging, "B")
	before := inspect()
	put(paths.Previous, "unrelated")
	if err := before.Install(); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("occupied previous slot: %v", err)
	}
	want(paths.Previous, "unrelated")
	want(paths.Current, "A")
	want(paths.Staging, "B")
	if err := os.Rename(paths.Previous, filepath.Join(base, "reserved")); err != nil {
		t.Fatal(err)
	}
	if err := inspect().Install(); err != nil {
		t.Fatal(err)
	}
	want(paths.Current, "B")
	want(paths.Previous, "A")
	aside := filepath.Join(base, "displaced")
	if promoted, err := inspect().Restore(aside); err != nil || promoted {
		t.Fatalf("undo = %v, %v", promoted, err)
	}
	want(paths.Current, "A")
	want(aside, "B")
	if promoted, err := inspect().Restore(""); err != nil || promoted {
		t.Fatalf("second undo = %v, %v", promoted, err)
	}
	want(paths.Current, "A")
}

func TestDirectorySwapRefusesOverlappingAndRelativePaths(t *testing.T) {
	base := t.TempDir()
	for _, path := range []string{base, filepath.Join(base, "incoming"), filepath.Dir(base), "relative"} {
		swap := DirectorySwap{Current: base, Staging: path, Previous: base + ".old"}
		if _, err := swap.Inspect(); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("accepted %s as staging: %v", path, err)
		}
	}
}
