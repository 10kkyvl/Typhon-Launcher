package download

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/platform"
	"typhon/internal/uierr"

	"github.com/anacrolix/torrent/metainfo"
)

// A repack re-released under the same torrent name has another infohash, so
// the duplicate check lets it through; its files would land in the folder of
// the download already there, and deleting either one would take both.
func TestStartRefusesTheFolderOfAnotherDownload(t *testing.T) {
	cases := []struct{ name, second string }{
		{"same name", "Game"},
		{"name in another letter case", "GAME"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !platform.SamePath("Game", c.second) {
				t.Skip("names that differ in case are different folders here")
			}
			first, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 20000}})
			second, _ := buildTorrent(t, c.second, []tFile{{"a.bin", 30000}})
			m := managerWithClient(t, 2)
			dest := t.TempDir()

			firstHash := fetchedHash(t, m, first)
			if _, err := m.StartDownloadFrom(firstHash, dest, nil, Origin{}); err != nil {
				t.Fatalf("first start: %v", err)
			}
			secondHash := fetchedHash(t, m, second)
			_, err := m.StartDownloadFrom(secondHash, dest, nil, Origin{})

			if err == nil {
				t.Fatal("a second download took the folder of the first one")
			}
			if !errors.Is(err, errFolderTaken) || uierr.Code(err) != "download.folder_taken" {
				t.Fatalf("second start = %v (code %q), want errFolderTaken with download.folder_taken", err, uierr.Code(err))
			}
			if got := len(m.List()); got != 1 {
				t.Fatalf("downloads = %d, want only the first", got)
			}
			if _, err := m.StartDownloadFrom(secondHash, t.TempDir(), nil, Origin{}); err != nil {
				t.Fatalf("the refused torrent does not start in another folder: %v", err)
			}
			m.wg.Wait()
		})
	}
}

func TestAddTaskRefusesTheFolderOfAnotherDownload(t *testing.T) {
	first, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 20000}})
	second, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 30000}})
	m := managerWithClient(t, 2)
	dest := t.TempDir()
	if _, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, first), Destination: dest}); err != nil {
		t.Fatalf("first task: %v", err)
	}

	_, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, second), Destination: dest})

	if !errors.Is(err, errFolderTaken) || uierr.Code(err) != "download.folder_taken" {
		t.Fatalf("second task = %v (code %q), want errFolderTaken with download.folder_taken", err, uierr.Code(err))
	}
	if got := len(m.List()); got != 1 {
		t.Fatalf("downloads = %d, want only the first", got)
	}
	m.wg.Wait()
}

// gameRelease is the origin of the release a game was installed from: the
// catalog game and the distribution an update of it shares (I-8).
var gameRelease = Origin{ReleaseID: "r1", SourceID: "src", DistributionID: "main", GameID: "canon-1"}

// updateOf is the origin internal/updates gives the download of an update of
// the library card local-1 to release r2 of the same distribution.
func updateOf(game Origin) Origin {
	return Origin{ReleaseID: "r2", SourceID: game.SourceID, DistributionID: game.DistributionID, GameID: game.GameID,
		Purpose: PurposeUpdate, UpdatePlanID: "plan-1", LibraryID: "local-1"}
}

// earlierDownload lists a download of the game in dest/Game, as the record of
// the release the game was installed from stays listed.
func earlierDownload(t *testing.T, m *Manager, dest string, status Status, origin Origin, seeding bool) {
	t.Helper()
	m.addTestItem("earlier", status)
	setItem(m, "earlier", func(d *Download) {
		d.Destination = dest
		d.root = "Game"
		d.Origin = origin
		d.Seeding = seeding
	})
	saveList(t, m)
}

// A full-release update of a game downloads into the downloads folder. A
// repack keeps its torrent name across versions, so the update's folder is the
// one the game's own earlier download, finished and listed, already has: that
// record is done with its files and must not stop the game's update.
func TestUpdateTaskWritesOverTheFinishedDownloadOfTheSameGame(t *testing.T) {
	for _, tc := range []struct {
		name    string
		earlier Origin
	}{
		{"the release the game was installed from", gameRelease},
		{"the game's earlier update", updateOf(gameRelease)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			update, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 30000}})
			m := managerWithClient(t, 2)
			dest := t.TempDir()
			earlierDownload(t, m, dest, StatusCompleted, tc.earlier, false)

			task, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, update), Destination: dest, Origin: updateOf(gameRelease)})

			if err != nil {
				t.Fatalf("update task into the folder of the game's finished download = %v (code %q), want it accepted", err, uierr.Code(err))
			}
			if task.Destination != dest || len(m.List()) != 2 {
				t.Fatalf("update task = %+v, downloads %d; want it listed next to the earlier one", task, len(m.List()))
			}
			m.wg.Wait()
		})
	}
}

// The update's exception covers only that case: another game's download, a
// download of the same game still writing or seeding its files, and a task
// that is not an update keep the folder to its download.
func TestTaskStillRefusesTheFolderOfAnotherDownload(t *testing.T) {
	otherGame := gameRelease
	otherGame.GameID = "canon-2"
	otherDistribution := gameRelease
	otherDistribution.DistributionID = "other"
	install := updateOf(gameRelease)
	install.Purpose = PurposeRelease
	for _, tc := range []struct {
		name    string
		status  Status
		earlier Origin
		seeding bool
		task    Origin
	}{
		{"another game", StatusCompleted, otherGame, false, updateOf(gameRelease)},
		{"another distribution of the game", StatusCompleted, otherDistribution, false, updateOf(gameRelease)},
		{"a download with no origin", StatusCompleted, Origin{}, false, updateOf(gameRelease)},
		{"the game's download still paused", StatusPaused, gameRelease, false, updateOf(gameRelease)},
		{"the game's download still seeding", StatusCompleted, gameRelease, true, updateOf(gameRelease)},
		{"a task that is no update", StatusCompleted, gameRelease, false, install},
	} {
		t.Run(tc.name, func(t *testing.T) {
			second, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 30000}})
			m := managerWithClient(t, 2)
			dest := t.TempDir()
			earlierDownload(t, m, dest, tc.status, tc.earlier, tc.seeding)

			_, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, second), Destination: dest, Origin: tc.task})

			if !errors.Is(err, errFolderTaken) || uierr.Code(err) != "download.folder_taken" {
				t.Fatalf("task = %v (code %q), want errFolderTaken with download.folder_taken", err, uierr.Code(err))
			}
			if got := len(m.List()); got != 1 {
				t.Fatalf("downloads = %d, want only the earlier one", got)
			}
			m.wg.Wait()
		})
	}
}

// A repair or an in-place update writes into a game's folder on purpose, also
// when that folder is the one the game was downloaded into.
func TestInPlaceTaskStillWritesIntoAFolderADownloadOwns(t *testing.T) {
	first, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 20000}})
	repair, _ := buildTorrent(t, "Game", []tFile{{"a.bin", 30000}})
	m := managerWithClient(t, 2)
	dest := t.TempDir()
	if _, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, first), Destination: dest}); err != nil {
		t.Fatalf("download: %v", err)
	}

	_, err := m.AddTask(context.Background(), AddRequest{InfoHash: cachedHash(t, m, repair), Destination: filepath.Join(dest, "Game"), InPlace: true})

	if err != nil {
		t.Fatalf("in-place task into the downloaded folder = %v, want it accepted", err)
	}
	m.wg.Wait()
}

// Two records that already share a folder (added before the start refused
// it): deleting one of them must leave the folder the other one owns.
func TestDeleteDataKeepsAFolderAnotherDownloadOwns(t *testing.T) {
	dest := t.TempDir()
	payload := filepath.Join(dest, "Game", "a.bin")
	writeTree(t, dest, map[string]string{"Game/a.bin": "payload"})
	m := newTestManager(t, 2)
	for _, id := range []string{"old", "new"} {
		m.addTestItem(id, StatusCompleted)
		setItem(m, id, func(d *Download) {
			d.Destination = dest
			d.root = "Game"
		})
	}

	err := m.DeleteData("old")
	m.wg.Wait()

	if !errors.Is(err, errFolderTaken) || uierr.Code(err) != "download.folder_taken" {
		t.Fatalf("DeleteData = %v (code %q), want errFolderTaken with download.folder_taken", err, uierr.Code(err))
	}
	if _, statErr := os.Stat(payload); statErr != nil {
		t.Fatalf("the other download's files were deleted: %v", statErr)
	}
	if _, getErr := m.Get("old"); getErr != nil {
		t.Fatalf("the refused record was dropped: %v", getErr)
	}
}

func TestCancelKeepsAFolderAnotherDownloadOwns(t *testing.T) {
	dest := t.TempDir()
	payload := filepath.Join(dest, "Game", "a.bin")
	writeTree(t, dest, map[string]string{"Game/a.bin": "payload"})
	m := newTestManager(t, 2)
	m.addTestItem("done", StatusCompleted)
	m.addTestItem("half", StatusPaused)
	for _, id := range []string{"done", "half"} {
		setItem(m, id, func(d *Download) {
			d.Destination = dest
			d.root = "Game"
		})
	}

	if err := m.Cancel("half"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	m.wg.Wait()

	if _, statErr := os.Stat(payload); statErr != nil {
		t.Fatalf("the completed download's files were deleted: %v", statErr)
	}
	if _, err := m.Get("half"); err == nil {
		t.Fatal("the cancelled record is still listed")
	}
}

// A download in a folder of its own is deleted as before.
func TestDeleteDataRemovesAFolderNoOtherDownloadOwns(t *testing.T) {
	dest := t.TempDir()
	writeTree(t, dest, map[string]string{"Game/a.bin": "payload", "Other/b.bin": "keep"})
	m := newTestManager(t, 2)
	m.addTestItem("game", StatusCompleted)
	m.addTestItem("other", StatusCompleted)
	setItem(m, "game", func(d *Download) { d.Destination, d.root = dest, "Game" })
	setItem(m, "other", func(d *Download) { d.Destination, d.root = dest, "Other" })

	if err := m.DeleteData("game"); err != nil {
		t.Fatalf("DeleteData: %v", err)
	}
	m.wg.Wait()

	if _, err := os.Stat(filepath.Join(dest, "Game")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the download's own folder is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Other", "b.bin")); err != nil {
		t.Fatalf("a neighbour's files were touched: %v", err)
	}
}

// fetchedHash runs the dialog's metadata step for the torrent.
func fetchedHash(t *testing.T, m *Manager, mi *metainfo.MetaInfo) string {
	t.Helper()
	info, err := m.FetchMetadata(writeTorrentFile(t, mi))
	if err != nil {
		t.Fatalf("FetchMetadata: %v", err)
	}
	return info.InfoHash
}

// cachedHash puts the torrent where AddTask finds it by infohash.
func cachedHash(t *testing.T, m *Manager, mi *metainfo.MetaInfo) string {
	t.Helper()
	hash := mi.HashInfoBytes().HexString()
	if err := m.store.saveMetainfo(hash, mi); err != nil {
		t.Fatalf("save metainfo: %v", err)
	}
	return hash
}
