package download

import (
	"errors"
	"path/filepath"
	"testing"

	"typhon/internal/uierr"
)

// The library move shows the words of the code Repoint fails with
// (moveMessages.ts); its own sentinel stays reachable for the callers here.
func TestRepointFailuresCarryTheirCode(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data"}
	cases := []struct {
		name  string
		run   func(t *testing.T) error
		code  string
		cause error
	}{
		{"empty old path", func(t *testing.T) error {
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), " ", filepath.Join(t.TempDir(), "new"))
		}, "download.repoint_no_path", errRepointEmptyPath},
		{"empty new path", func(t *testing.T) error {
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), filepath.Join(t.TempDir(), "old"), "")
		}, "download.repoint_no_path", errRepointEmptyPath},
		{"the same path", func(t *testing.T) error {
			same := filepath.Join(t.TempDir(), "same")
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), same, same)
		}, "download.repoint_same_path", errRepointSamePath},
		{"new inside old", func(t *testing.T) error {
			old := filepath.Join(t.TempDir(), "old")
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), old, filepath.Join(old, "new"))
		}, "download.repoint_nested", errRepointNested},
		{"old inside new", func(t *testing.T) error {
			next := filepath.Join(t.TempDir(), "new")
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), filepath.Join(next, "old"), next)
		}, "download.repoint_nested", errRepointNested},
		{"a download still running", func(t *testing.T) error {
			root := t.TempDir()
			m := mustManagerAt(t, t.TempDir())
			m.addRepointItem("a", filepath.Join(root, "old", "GameA"), StatusDownloading, nil)
			return m.Repoint(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, "download.repoint_active", errDownloadsActive},
		{"old downloads path is a file", func(t *testing.T) error {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "old"), "x")
			return moveTreeIfPresent(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, "download.repoint_not_dir", errRepointNotDir},
		{"new downloads path is a file", func(t *testing.T) error {
			root := t.TempDir()
			writeTree(t, filepath.Join(root, "old"), files)
			writeFile(t, filepath.Join(root, "new"), "x")
			return moveTreeIfPresent(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, "download.repoint_target_not_dir", errRepointTargetNotDir},
		{"the new folder differs from the old one", func(t *testing.T) error {
			root := t.TempDir()
			writeTree(t, filepath.Join(root, "old"), files)
			writeTree(t, filepath.Join(root, "new"), map[string]string{"GameA/file.bin": "DATA"})
			return moveTreeIfPresent(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, "download.repoint_verify_failed", errRepointVerifyFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run(t)

			if got := uierr.Code(err); got != c.code {
				t.Fatalf("code = %q, want %q (error %v)", got, c.code, err)
			}
			if !errors.Is(err, c.cause) {
				t.Fatalf("error = %v, want %v reachable", err, c.cause)
			}
		})
	}
}

// A library move leaves a downloads step the manager refused for the next
// start without counting a failed attempt (internal/relocate). The refusals
// are the ones Repoint really gives, and nothing that touched the files is
// told as one.
func TestRepointRefusedTellsTheManagersOwnRefusals(t *testing.T) {
	files := map[string]string{"GameA/file.bin": "data"}
	cases := []struct {
		name    string
		run     func(t *testing.T) error
		refused bool
	}{
		{"a download still running", func(t *testing.T) error {
			root := t.TempDir()
			m := mustManagerAt(t, t.TempDir())
			m.addRepointItem("a", filepath.Join(root, "old", "GameA"), StatusDownloading, nil)
			return m.Repoint(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, true},
		{"the manager not started", func(t *testing.T) error {
			root := t.TempDir()
			return (&Manager{}).Repoint(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, true},
		{"the same path", func(t *testing.T) error {
			same := filepath.Join(t.TempDir(), "same")
			return mustManagerAt(t, t.TempDir()).Repoint(t.Context(), same, same)
		}, false},
		{"the new folder differs from the old one", func(t *testing.T) error {
			root := t.TempDir()
			writeTree(t, filepath.Join(root, "old"), files)
			writeTree(t, filepath.Join(root, "new"), map[string]string{"GameA/file.bin": "DATA"})
			m := mustManagerAt(t, t.TempDir())
			defer m.wg.Wait() // A failed move restores the engines and writes the list in the background.
			return m.Repoint(t.Context(), filepath.Join(root, "old"), filepath.Join(root, "new"))
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run(t)
			if err == nil {
				t.Fatal("Repoint succeeded, want an error")
			}
			if got := RepointRefused(err); got != c.refused {
				t.Fatalf("RepointRefused(%v) = %v, want %v", err, got, c.refused)
			}
		})
	}
}
