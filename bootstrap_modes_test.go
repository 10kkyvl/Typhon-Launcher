package main

import (
	"path/filepath"
	"testing"

	"typhon/internal/install"
)

func TestHelperModeExit(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		code    int
		handled bool
	}{
		{[]string{"typhon"}, 0, false},
		{[]string{"typhon", "--play", "game"}, 0, false},
		{[]string{"typhon", "--handoff", "file"}, 0, false},
		{[]string{"typhon", "--install-worker"}, 1, true},
		{[]string{"typhon", "--install-broker", "dir"}, 1, true},
		{[]string{"typhon", "--selfupdate-worker"}, 1, true},
		{[]string{"typhon", "--install-worker", filepath.Join(t.TempDir(), "spec")}, install.WorkerSpecRejectedExit, true},
	} {
		if code, handled := runHelperMode(tc.args); code != tc.code || handled != tc.handled {
			t.Errorf("runHelperMode(%q) = (%d, %t), want (%d, %t)", tc.args, code, handled, tc.code, tc.handled)
		}
	}
}
