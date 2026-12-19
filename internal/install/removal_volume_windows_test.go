//go:build windows

package install

import (
	"os"
	"path/filepath"
	"testing"
)

func freeDriveLetter(t *testing.T) string {
	t.Helper()
	for letter := 'Z'; letter >= 'D'; letter-- {
		root := string(letter) + `:\`
		if _, err := os.Stat(root); err != nil {
			return root
		}
	}
	t.Skip("no free drive letter")
	return ""
}

// A drive letter that is not there at all, as after a USB drive is unplugged.
func TestPendingRemovalOnAnUnpluggedDriveLetterIsKept(t *testing.T) {
	dir := t.TempDir()
	game := filepath.Join(freeDriveLetter(t), "Games", "Game")
	staged := game + removingSuffix
	lib := &fakeRegistrar{}
	putOwnedCard(t, lib, "g1", game)
	writeJournal(t, dir, journalEntry(t, staged, "g1", game, false))

	newJournalRig(t, dir, lib).restart(t)

	if _, err := lib.Find("g1"); err != nil {
		t.Fatalf("card = %v, want it kept while its drive is away", err)
	}
	requireJournalHolds(t, dir, staged)
}
