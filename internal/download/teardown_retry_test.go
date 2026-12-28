package download

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"typhon/internal/settings"
)

func TestRetrySameTorrentDuringCancellation(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		name := "retry"
		if cancel {
			name = "cancel retry"
		}
		t.Run(name, func(t *testing.T) {
			mi, dest := makeSeedData(t, 64<<10)
			file := writeTorrentFile(t, mi)
			hash := mi.HashInfoBytes().HexString()
			m := managerWithClient(t, 1)
			m.addTestItem("old", StatusDownloading)
			setItem(m, "old", func(d *Download) {
				d.InfoHash, d.Destination, d.root = hash, dest, "payload.bin"
				d.rootKind = payloadFile
			})
			release := holdDownloadDrop(t, m, "old")
			if err := m.Cancel("old"); err != nil {
				t.Fatal(err)
			}
			if len(m.List()) != 0 {
				t.Fatal("cancelled item still listed")
			}

			result := make(chan error, 1)
			go func() {
				_, err := m.FetchMetadata(file)
				result <- err
			}()
			waitUntil(t, "retry to enter metadata fetch", func() bool {
				return m.fetchingSource(file) || len(result) != 0
			})
			select {
			case err := <-result:
				t.Fatalf("old engine still owns the hash, retry returned %v", err)
			case <-time.After(30 * time.Millisecond):
			}
			if cancel {
				m.CancelFetchMetadata(file)
			} else {
				release()
			}
			select {
			case err := <-result:
				if cancel {
					if !errors.Is(err, errNoMetadata) {
						t.Fatalf("cancelled retry: %v", err)
					}
					release()
					if got := fetchedHash(t, m, mi); got != hash {
						t.Fatal("retry after cancellation lost its hash")
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("retry is stuck")
			}
			if _, err := os.Stat(filepath.Join(dest, "payload.bin")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("metadata published before old files were removed: %v", err)
			}
			if _, err := m.StartDownload(hash, dest, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCancelProtectsDestinationUntilLastWriterStops(t *testing.T) {
	for _, mode := range []string{"dialog", "task", "in place", "flat", "part file"} {
		t.Run(mode, func(t *testing.T) {
			m := managerWithClient(t, 2)
			dest := t.TempDir()
			m.addTestItem("old", StatusDownloading)
			setItem(m, "old", func(d *Download) {
				d.Destination, d.root = dest, "Game"
			})
			name := "Game"
			if mode == "part file" {
				name += PartFileSuffix
			}
			mi, _ := buildTorrent(t, name, []tFile{{"payload.dat", 1024}})
			replacement := fetchedHash(t, m, mi)
			other, _ := buildTorrent(t, "Other", []tFile{{"neighbor.dat", 256}})
			otherHash := fetchedHash(t, m, other)
			release := holdDownloadDrop(t, m, "old")
			if err := m.Cancel("old"); err != nil {
				t.Fatal(err)
			}

			start := func() error {
				if mode == "task" || mode == "in place" || mode == "flat" {
					req := AddRequest{Source: writeTorrentFile(t, mi), Destination: dest}
					if mode == "in place" || mode == "flat" {
						req.Destination = filepath.Join(dest, "Game")
						req.InPlace, req.Flat = mode == "in place", mode == "flat"
					}
					_, err := m.AddTask(t.Context(), req)
					return err
				}
				_, err := m.StartDownload(replacement, dest, nil)
				return err
			}
			if mode == "task" || mode == "in place" || mode == "flat" {
				m.DiscardMetadata(replacement)
			}
			if err := start(); !errors.Is(err, errFolderTaken) {
				t.Fatalf("replacement admitted while previous files still scheduled for deletion: %v", err)
			}
			if _, err := m.StartDownload(otherHash, dest, nil); err != nil {
				t.Fatalf("unrelated folder in the same downloads directory blocked: %v", err)
			}
			release()
			if err := m.StopAndWait("old"); err != nil {
				t.Fatal(err)
			}
			if err := start(); err != nil {
				t.Fatalf("folder still held: %v", err)
			}
		})
	}
}

func TestDeleteDuringSeedStop(t *testing.T) {
	for _, mode := range []string{"manual", "settings"} {
		t.Run(mode, func(t *testing.T) {
			log := recordEmits(t)
			m, root, _ := seedingWithFolder(t)
			release := holdDownloadDrop(t, m, "a")
			stopped := make(chan error, 1)
			if mode == "manual" {
				go func() { stopped <- m.StopSeeding("a") }()
			} else {
				cfg := settings.Defaults()
				cfg.SeedAfterDownload = false
				m.applySettings(cfg)
				stopped <- nil
			}
			waitUntil(t, "seeding disabled", func() bool {
				d, err := m.Get("a")
				return err == nil && !d.Seeding
			})
			removed := make(chan error, 1)
			go func() { removed <- m.DeleteData("a") }()
			waitUntil(t, "deletion scheduled", func() bool { return len(m.List()) == 0 || len(removed) > 0 })
			select {
			case err := <-removed:
				t.Fatalf("delete returned before the seeding engine stopped: %v", err)
			case <-time.After(30 * time.Millisecond):
			}
			if _, err := os.Stat(filepath.Join(root, "game.bin")); err != nil {
				t.Fatal(err)
			}
			updates := log.count(EventUpdated)
			release()
			for _, result := range []chan error{stopped, removed} {
				select {
				case err := <-result:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("deletion stuck")
				}
			}
			if log.count(EventUpdated) != updates {
				t.Fatal("late seeding event after removal")
			}
			if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("folder survived: %v", err)
			}
		})
	}
}

func TestCancelledDownloadStillOwnsTheMagnet(t *testing.T) {
	const hash = "dddddddddddddddddddddddddddddddddddddddd"
	m := managerWithClient(t, 1)
	m.addTestItem("old", StatusDownloading)
	setItem(m, "old", func(d *Download) { d.InfoHash = hash })
	release := holdDownloadDrop(t, m, "old")
	if err := m.Cancel("old"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	_, err := m.AddTask(ctx, AddRequest{Source: "magnet:?xt=urn:btih:" + hash, Destination: t.TempDir()})
	if !errors.Is(err, errHashBusy) {
		t.Fatalf("magnet accepted while old engine holds hash: %v", err)
	}
	release()
}
