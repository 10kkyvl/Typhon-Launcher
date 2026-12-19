package install

import (
	"errors"
	"path/filepath"
	"testing"
)

// The drive of a pending removal is not plugged in at startup: its folder is
// missing because its whole location is, not because it was deleted. The entry
// stays and the card is left as it is; once the drive is back, the next start
// deletes the files and settles the card.
func TestPendingRemovalOnAMissingDriveWaitsForIt(t *testing.T) {
	dir := t.TempDir()
	drive := filepath.Join(t.TempDir(), "Drive")
	game := filepath.Join(drive, "Games", "Game")
	staged := game + removingSuffix
	lib := &fakeRegistrar{}
	putOwnedCard(t, lib, "g1", game)
	writeJournal(t, dir, journalEntry(t, staged, "g1", game, false))

	newJournalRig(t, dir, lib).restart(t)

	if _, err := lib.Find("g1"); err != nil {
		t.Fatalf("card = %v, want it kept while its drive is away", err)
	}
	requireJournalHolds(t, dir, staged)

	mkFile(t, filepath.Join(staged, "data", "content.pak"), 64)
	newJournalRig(t, dir, lib).restart(t)

	if !missing(t, staged) {
		t.Fatal("the staged folder survived the start after the drive came back")
	}
	if _, err := lib.Find("g1"); !errors.Is(err, errFakeNoGame) {
		t.Fatalf("card = %v, want it removed once the removal finished", err)
	}
	requireJournalClear(t, dir)
}
