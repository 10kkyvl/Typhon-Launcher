package download

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// A removal of the old root that stops half way (an antivirus holds a file, a
// handle is open) leaves a remainder there and the complete tree at the new
// root. Running the move again has to finish it, not fail for good because the
// new root holds more than the remainder does.
func TestMoveTreeFinishesWhenTheOldRootHoldsOnlyWhatTheNewOneAlreadyHas(t *testing.T) {
	full := map[string]string{"GameA/file.bin": "data", "GameB/other.bin": "more", "GameB/deep/x.bin": "x"}
	cases := []struct {
		name       string
		remainder  map[string]string
		emptyDirs  []string
		wantFailed bool
	}{
		{name: "a file that is left", remainder: map[string]string{"GameB/other.bin": "more"}},
		{name: "several files that are left", remainder: map[string]string{"GameA/file.bin": "data", "GameB/deep/x.bin": "x"}},
		{name: "only the directories are left", emptyDirs: []string{"GameA", "GameB/deep"}},
		{name: "a left file whose content differs", remainder: map[string]string{"GameB/other.bin": "MORE"}, wantFailed: true},
		{name: "a left file of another size", remainder: map[string]string{"GameB/other.bin": "m"}, wantFailed: true},
		{name: "a left file the new root does not have", remainder: map[string]string{"GameB/other.bin": "more", "GameC/new.bin": "n"}, wantFailed: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
			writeTree(t, old, c.remainder)
			for _, dir := range c.emptyDirs {
				if err := os.MkdirAll(filepath.Join(old, filepath.FromSlash(dir)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			writeTree(t, next, full)

			err := moveTreeIfPresent(t.Context(), old, next)

			assertTree(t, next, full)
			if c.wantFailed {
				if !errors.Is(err, errRepointVerifyFailed) {
					t.Fatalf("error = %v, want errRepointVerifyFailed", err)
				}
				if _, statErr := os.Stat(old); statErr != nil {
					t.Fatalf("the old root was touched although it holds something the new one lacks: %v", statErr)
				}
				assertTree(t, old, c.remainder)
				return
			}
			if err != nil {
				t.Fatalf("moveTreeIfPresent: %v", err)
			}
			if _, statErr := os.Stat(old); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("old root still present: %v", statErr)
			}
		})
	}
}

func TestMoveTreeNeverReplacesAnythingButAnEmptyDirectoryAtTheTarget(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data"}
	cases := []struct {
		name   string
		target func(t *testing.T, path string)
		body   string
	}{
		{"a regular file with content", func(t *testing.T, path string) { writeFile(t, path, "precious") }, "precious"},
		{"an empty regular file", func(t *testing.T, path string) { writeFile(t, path, "") }, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			old, next := filepath.Join(root, "old"), filepath.Join(root, "new")
			writeTree(t, old, files)
			c.target(t, next)

			err := moveTreeIfPresent(t.Context(), old, next)

			if !errors.Is(err, errRepointTargetNotDir) {
				t.Fatalf("error = %v, want errRepointTargetNotDir", err)
			}
			st, statErr := os.Stat(next)
			if statErr != nil || !st.Mode().IsRegular() {
				t.Fatalf("the file at the target was replaced: %v", statErr)
			}
			got, readErr := os.ReadFile(next)
			if readErr != nil || string(got) != c.body {
				t.Fatalf("the file at the target = %q, %v", got, readErr)
			}
			assertTree(t, old, files)
		})
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRepointNeverTreatsASourceAliasAsACopy(t *testing.T) {
	for _, kind := range []string{"root", "parent", "game", "file", "dangling target"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			old := filepath.Join(root, "old", "downloads")
			next := filepath.Join(root, "new", "downloads")
			files := map[string]string{"Game/data.bin": "only copy"}
			writeTree(t, old, files)
			src, link := old, next
			switch kind {
			case "parent":
				src, link = filepath.Dir(old), filepath.Dir(next)
			case "game":
				src, link = filepath.Join(old, "Game"), filepath.Join(next, "Game")
			case "file":
				src, link = filepath.Join(old, "Game", "data.bin"), filepath.Join(next, "Game", "data.bin")
			case "dangling target":
				src = filepath.Join(root, "missing")
			}
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(src, link); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			m := mustManagerAt(t, t.TempDir())
			dest := filepath.Join(old, "Game")
			m.addRepointItem("a", dest, StatusPaused, nil)
			err := m.Repoint(t.Context(), old, next)
			m.wg.Wait()
			if err == nil {
				t.Error("move succeeded without an independent destination")
			}
			assertTree(t, old, files)
			if got, err := os.Readlink(link); err != nil || got != src {
				t.Fatalf("target link changed: %q %v", got, err)
			}
			if got := mustGet(t, m, "a"); got.Destination != dest {
				t.Fatalf("destination changed to %s", got.Destination)
			}
		})
	}
}

func TestMoveTreeRetryPreservesLinksMissingFromTheCopy(t *testing.T) {
	root := t.TempDir()
	old, next := filepath.Join(root, "old"), filepath.Join(root, "next")
	files := map[string]string{"game.exe": "data"}
	writeTree(t, old, files)
	writeTree(t, next, files)
	link := filepath.Join(old, "shortcut")
	if err := os.Symlink("game.exe", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := moveTreeIfPresent(t.Context(), old, next); !errors.Is(err, errRepointVerifyFailed) {
		t.Errorf("missing link not detected: %v", err)
	}
	if got, err := os.Readlink(link); err != nil || got != "game.exe" {
		t.Fatalf("source link lost: %q, %v", got, err)
	}
	if err := os.Symlink("game.exe", filepath.Join(next, "shortcut")); err != nil {
		t.Fatal(err)
	}
	if err := moveTreeIfPresent(t.Context(), old, next); err != nil {
		t.Fatalf("retry with matching link: %v", err)
	}
	assertTree(t, next, map[string]string{"shortcut": "data"})
}
