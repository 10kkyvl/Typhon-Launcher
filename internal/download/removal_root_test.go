package download

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/uierr"
)

// rootFixture lays out a destination with the data of a three file torrent
// named Game and, next to it, a folder that has nothing to do with it but
// carries the title the feed gave the release.
func rootFixture(t *testing.T) (dest string, game, feed string) {
	t.Helper()
	_, dest = threeFileTorrent(t)
	game = filepath.Join(dest, "Game")
	feed = filepath.Join(dest, "Feed Title")
	if err := os.MkdirAll(feed, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(feed, "keep.txt"), "not part of the torrent")
	return dest, game, feed
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	t.Fatalf("stat %s: %v", path, err)
	return false
}

func addFeedTask(t *testing.T, m *Manager, dest string) Download {
	t.Helper()
	mi, _ := threeFileTorrent(t)
	d, err := m.AddTask(t.Context(), AddRequest{Source: writeTorrentFile(t, mi), Destination: dest, Name: "Feed Title"})
	if err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if d.Name != "Feed Title" {
		t.Fatalf("setup: the task is shown as %q", d.Name)
	}
	return d
}

func TestCancelDeletesTheFolderTheTorrentWroteNotTheOneNamedLikeTheFeedTitle(t *testing.T) {
	dest, game, feed := rootFixture(t)
	m := managerWithClient(t, 1)
	d := addFeedTask(t, m, dest)

	if err := m.Cancel(d.ID); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()

	if exists(t, game) {
		t.Error("the data of the torrent is still there")
	}
	if !exists(t, filepath.Join(feed, "keep.txt")) {
		t.Fatal("a folder that only shares the feed title with the download was deleted")
	}
}

func TestDeleteDataRemovesTheFolderTheTorrentWroteNotTheOneNamedLikeTheFeedTitle(t *testing.T) {
	dest, game, feed := rootFixture(t)
	m := managerWithClient(t, 1)
	d := addFeedTask(t, m, dest)
	setItem(m, d.ID, func(d *Download) { d.Status = StatusCompleted })

	if err := m.DeleteData(d.ID); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()

	if exists(t, game) {
		t.Error("the data of the torrent is still there")
	}
	if !exists(t, filepath.Join(feed, "keep.txt")) {
		t.Fatal("a folder that only shares the feed title with the download was deleted")
	}
}

func TestADownloadStartedFromMetadataRemovesItsOwnFolder(t *testing.T) {
	mi, dest := threeFileTorrent(t)
	hash := mi.HashInfoBytes().HexString()
	m := managerWithClient(t, 1)
	if _, err := m.FetchMetadata(writeTorrentFile(t, mi)); err != nil {
		t.Fatal(err)
	}
	d, err := m.StartDownload(hash, dest, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := m.Cancel(d.ID); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()

	if exists(t, filepath.Join(dest, "Game")) {
		t.Fatal("the data of the torrent is still there")
	}
}

func TestTheFolderOfADownloadSurvivesARestartWithoutTheCachedTorrent(t *testing.T) {
	dest, game, feed := rootFixture(t)
	first := managerWithClient(t, 1)
	d := addFeedTask(t, first, dest)
	if got := persistedRecords(t, first)[0].Root; got != "Game" {
		t.Fatalf("persisted root = %q, want the name the torrent carries", got)
	}
	if err := os.RemoveAll(filepath.Join(first.store.dir, "torrents")); err != nil {
		t.Fatal(err)
	}

	second := loadStored(t, first.store.dir)
	if err := second.Cancel(d.ID); err != nil {
		t.Fatal(err)
	}
	second.wg.Wait()

	if exists(t, game) {
		t.Error("the data of the torrent is still there")
	}
	if !exists(t, filepath.Join(feed, "keep.txt")) {
		t.Fatal("a folder that only shares the feed title with the download was deleted")
	}
}

func TestARecordWithoutARootTakesItFromTheCachedTorrent(t *testing.T) {
	mi, _ := threeFileTorrent(t)
	hash := mi.HashInfoBytes().HexString()
	dest, game, feed := rootFixture(t)
	dir := t.TempDir()
	s := newStore(dir)
	if err := s.saveMetainfo(hash, mi); err != nil {
		t.Fatal(err)
	}
	stored := storedRecord(hash, nil, 60000)
	stored.Name, stored.Destination = "Feed Title", dest
	if err := s.save([]record{stored}); err != nil {
		t.Fatal(err)
	}
	m := loadStored(t, dir)

	if err := m.Cancel("a"); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()

	if exists(t, game) {
		t.Error("the data of the torrent is still there")
	}
	if !exists(t, filepath.Join(feed, "keep.txt")) {
		t.Fatal("a folder that only shares the feed title with the download was deleted")
	}
}

func TestNothingIsDeletedWhenTheFolderOfADownloadCannotBeDetermined(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(r *record)
	}{
		{"an old record whose torrent is not cached", func(r *record) {}},
		{"a stored root that climbs out of the destination", func(r *record) { r.Root = "../Feed Title" }},
		{"a nested path instead of a root name", func(r *record) { r.Root, r.RootKind = "Game/a.bin", payloadDirectory }},
		{"a stored root with a separator in it", func(r *record) { r.Root = "Game/../Feed Title" }},
		{"a flat download has no folder of its own", func(r *record) { r.Flat, r.Root = true, "Game" }},
	}
	for _, c := range cases {
		t.Run(c.name+" is not cancelled with its data", func(t *testing.T) {
			dest, game, feed := rootFixture(t)
			dir := t.TempDir()
			stored := storedRecord("aaaa", nil, 60000)
			stored.Name, stored.Destination = "Feed Title", dest
			c.mutate(&stored)
			if err := newStore(dir).save([]record{stored}); err != nil {
				t.Fatal(err)
			}
			m := loadStored(t, dir)

			if err := m.Cancel("a"); err != nil {
				t.Fatalf("Cancel stops the download whatever becomes of its files: %v", err)
			}
			m.wg.Wait()

			if _, err := m.Get("a"); !errors.Is(err, errNotFound) {
				t.Fatalf("the download is still tracked: %v", err)
			}
			if !exists(t, filepath.Join(game, "a.bin")) || !exists(t, filepath.Join(feed, "keep.txt")) {
				t.Fatal("files were deleted although nothing says which folder is the download's")
			}
		})
		if c.name == "a flat download has no folder of its own" {
			continue
		}
		t.Run(c.name+" refuses to delete the data of a finished download", func(t *testing.T) {
			dest, game, feed := rootFixture(t)
			dir := t.TempDir()
			stored := storedRecord("aaaa", nil, 60000)
			stored.Name, stored.Destination, stored.Status = "Feed Title", dest, StatusCompleted
			c.mutate(&stored)
			if err := newStore(dir).save([]record{stored}); err != nil {
				t.Fatal(err)
			}
			m := loadStored(t, dir)

			err := m.DeleteData("a")
			m.wg.Wait()

			if !errors.Is(err, errRootUnknown) {
				t.Fatalf("error = %v, want errRootUnknown", err)
			}
			if got := uierr.Code(err); got != "download.root_unknown" {
				t.Fatalf("code = %q (%v), want download.root_unknown: the window would show its generic text", got, err)
			}
			if _, getErr := m.Get("a"); getErr != nil {
				t.Fatalf("the record was dropped although nothing was deleted: %v", getErr)
			}
			if !exists(t, filepath.Join(game, "a.bin")) || !exists(t, filepath.Join(feed, "keep.txt")) {
				t.Fatal("files were deleted although nothing says which folder is the download's")
			}
		})
	}
}

func TestDirectoryTorrentDoesNotOwnASiblingPart(t *testing.T) {
	for _, tc := range []struct {
		name           string
		status         Status
		dir, loseCache bool
	}{
		{"cancel with unrelated folder", StatusPaused, true, false},
		{"delete with unrelated file", StatusCompleted, false, false},
		{"delete after cache loss", StatusCompleted, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mi, dest := threeFileTorrent(t)
			hash := mi.HashInfoBytes().HexString()
			state := t.TempDir()
			s := newStore(state)
			if err := s.saveMetainfo(hash, mi); err != nil {
				t.Fatal(err)
			}
			row := storedRecord(hash, nil, 60000)
			row.Destination, row.Status = dest, tc.status
			if err := s.save([]record{row}); err != nil {
				t.Fatal(err)
			}
			m := loadStored(t, state)
			if tc.loseCache {
				persistNow(t, m)
				if err := os.Remove(s.metainfoPath(hash)); err != nil {
					t.Fatal(err)
				}
				m = loadStored(t, state)
			}
			root := filepath.Join(dest, "Game")
			other := root + PartFileSuffix
			if tc.dir {
				if err := os.Mkdir(other, 0o755); err != nil {
					t.Fatal(err)
				}
				other = filepath.Join(other, "keep.txt")
			}
			writeFile(t, other, "someone else's data")
			if tc.status == StatusCompleted {
				if ok, _, _ := m.PartFileVerdict(root + PartFileSuffix); ok {
					t.Error("disk cleanup offers to remove a sibling of the torrent folder")
				}
				if err := m.DeleteData(row.ID); err != nil {
					t.Fatal(err)
				}
			} else if err := m.Cancel(row.ID); err != nil {
				t.Fatal(err)
			}
			m.wg.Wait()
			if exists(t, root) {
				t.Error("the torrent folder was not removed")
			}
			if b, err := os.ReadFile(other); err != nil || string(b) != "someone else's data" {
				t.Fatalf("unrelated data = %q, %v", b, err)
			}
		})
	}
}

func TestSingleFileTorrentRemovesOnlyFilesAfterRestart(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		mi, dest := makeSeedData(t, 1024)
		state := t.TempDir()
		s := newStore(state)
		hash := mi.HashInfoBytes().HexString()
		if err := s.saveMetainfo(hash, mi); err != nil {
			t.Fatal(err)
		}
		row := storedRecord(hash, nil, 1024)
		row.Destination = dest
		if err := s.save([]record{row}); err != nil {
			t.Fatal(err)
		}
		persistNow(t, loadStored(t, state))
		if err := os.Remove(s.metainfoPath(hash)); err != nil {
			t.Fatal(err)
		}
		m := loadStored(t, state)
		file := filepath.Join(dest, "payload.bin")
		part := file + PartFileSuffix
		if replacement {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			writeTree(t, dest, map[string]string{"payload.bin/keep.txt": "original", "payload.bin.part/keep.txt": "original"})
		} else if err := os.Rename(file, part); err != nil {
			t.Fatal(err)
		}
		if err := m.Cancel(row.ID); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if replacement {
			for _, dir := range []string{file, part} {
				if b, err := os.ReadFile(filepath.Join(dir, "keep.txt")); err != nil || string(b) != "original" {
					t.Errorf("folder that replaced a file = %q, %v", b, err)
				}
			}
		} else if exists(t, part) {
			t.Fatal("part file left behind")
		}
	}
}

func TestInterruptedSingleFileDeletionCannotRemoveAReplacementFolder(t *testing.T) {
	mi, dest := makeSeedData(t, 1024)
	state := t.TempDir()
	s := newStore(state)
	hash := mi.HashInfoBytes().HexString()
	if err := s.saveMetainfo(hash, mi); err != nil {
		t.Fatal(err)
	}
	row := storedRecord(hash, nil, 1024)
	row.Status, row.Destination = StatusCompleted, dest
	if err := s.save([]record{row}); err != nil {
		t.Fatal(err)
	}
	m := loadStored(t, state)
	file := filepath.Join(dest, "payload.bin")
	part := file + PartFileSuffix
	addPending(t, m, row.ID, file, part)
	if err := s.save(nil); err != nil {
		t.Fatal(err)
	}
	writeTree(t, dest, map[string]string{"payload.bin.part/keep.txt": "original"})
	restarted := loadStored(t, state)
	if err := restarted.RemoveCleanup(part); !errors.Is(err, errCleanupUnsafe) {
		t.Fatalf("cleanup of a replacement directory = %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(part, "keep.txt")); err != nil || string(b) != "original" {
		t.Fatalf("unrelated data = %q, %v", b, err)
	}
	if err := restarted.RemoveCleanup(file); err != nil {
		t.Fatal(err)
	}
	if exists(t, file) {
		t.Fatal("completed file left behind")
	}
}

func TestLegacyCleanupCannotRemoveUnprovenFolders(t *testing.T) {
	dir, dest := t.TempDir(), t.TempDir()
	root := filepath.Join(dest, "Game")
	writeTree(t, dest, map[string]string{"Game/keep.txt": "folder", "Game.part/keep.txt": "part"})
	if err := newStore(dir).saveCleanups([]Cleanup{{Path: root, DownloadID: "old"}, {Path: root + PartFileSuffix, DownloadID: "old"}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, root + PartFileSuffix} {
		m := loadStored(t, dir)
		if ok, _, _ := m.CleanupVerdict(path); ok {
			t.Errorf("cleanup offered for %s", path)
		}
		if err := m.RemoveCleanup(path); err == nil {
			t.Errorf("cleanup accepted for %s", path)
		}
		if !exists(t, filepath.Join(path, "keep.txt")) {
			t.Errorf("lost data in %s", path)
		}
	}
}

func TestLegacyDownloadWithNoMetainfoCannotRemoveAReplacementFolder(t *testing.T) {
	for _, status := range []Status{StatusPaused, StatusCompleted} {
		dir, dest := t.TempDir(), t.TempDir()
		row := storedRecord("abcd", nil, 1024)
		row.Destination, row.Root, row.Status = dest, "payload.bin", status
		if err := newStore(dir).save([]record{row}); err != nil {
			t.Fatal(err)
		}
		persistNow(t, loadStored(t, dir))
		writeTree(t, dest, map[string]string{"payload.bin/keep.txt": "original"})
		m := loadStored(t, dir)
		if status == StatusCompleted {
			if err := m.DeleteData(row.ID); !errors.Is(err, errRootUnknown) {
				t.Errorf("delete = %v, want unknown root", err)
			}
		} else if err := m.Cancel(row.ID); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if !exists(t, filepath.Join(dest, "payload.bin", "keep.txt")) {
			t.Errorf("lost data on %s", status)
		}
	}
}

func TestLegacyDownloadCannotTakeTheKindFromADifferentRoot(t *testing.T) {
	mi, dest := threeFileTorrent(t)
	hash := mi.HashInfoBytes().HexString()
	state := t.TempDir()
	s := newStore(state)
	if err := s.saveMetainfo(hash, mi); err != nil {
		t.Fatal(err)
	}
	row := storedRecord(hash, nil, 60000)
	row.Destination, row.Root, row.Status = dest, "Other", StatusCompleted
	if err := s.save([]record{row}); err != nil {
		t.Fatal(err)
	}
	writeTree(t, dest, map[string]string{"Other/keep.txt": "original"})
	m := loadStored(t, state)
	if err := m.DeleteData(row.ID); !errors.Is(err, errRootUnknown) {
		t.Errorf("delete = %v, want unknown root", err)
	}
	m.wg.Wait()
	if !exists(t, filepath.Join(dest, "Other", "keep.txt")) {
		t.Fatal("another folder was deleted using the type of the cached torrent")
	}
}

func TestDirectoryTorrentDoesNotRemoveAReplacementFile(t *testing.T) {
	for _, action := range []string{"cancel", "delete"} {
		t.Run(action, func(t *testing.T) {
			m, root := completedWithFolder(t)
			if err := os.Rename(root, root+".moved"); err != nil {
				t.Fatal(err)
			}
			writeFile(t, root, "unrelated")
			if action == "cancel" {
				setItem(m, "a", func(d *Download) { d.Status = StatusPaused })
				if err := m.Cancel("a"); err != nil {
					t.Fatal(err)
				}
			} else if err := m.DeleteData("a"); err != nil {
				t.Fatal(err)
			}
			m.wg.Wait()
			if data, err := os.ReadFile(root); err != nil || string(data) != "unrelated" {
				t.Fatalf("replacement file changed: %q, %v", data, err)
			}
		})
	}
}
