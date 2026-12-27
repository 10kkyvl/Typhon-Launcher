//go:build !windows

package install

import (
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/uierr"
)

// The drive that held the game disappeared during the uninstaller. Its path
// can be missing or it can already name files on a different filesystem.
func TestRemovalRefusesAChangedVolume(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Games", "Vendor", "Game")
	entry := removalEntry{GameID: "g1", InstallDir: game}
	s, _, _ := newTestService(t)
	other, err := removalVolumeAt(game)
	if err != nil {
		t.Fatal(err)
	}
	other.Val[0] ^= 1
	check := func() {
		t.Helper()
		staged, err := s.deleteGameFolder(other, entry)
		if staged != "" || uierr.Code(err) != "install.drive_missing" {
			t.Fatalf("staged %q, error %v, want the card kept and no files staged", staged, err)
		}
	}
	check()
	marker := filepath.Join(game, "keep.txt")
	mkFile(t, marker, 32)
	check()
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("a different volume's file: %v", err)
	}
}
