//go:build darwin || linux

package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCannotFinalizeWithAnUnreadablePartial(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "game")
	mkFile(t, filepath.Join(dest, "game.exe"), 8)
	partial := dest + partialSuffix
	if err := os.Symlink(partial, partial); err != nil {
		t.Fatal(err)
	}
	if crashFinalizable(Installation{Type: TypeArchiveZip, Destination: dest}) {
		t.Fatal("accepted a partial whose state is unknown")
	}
}
