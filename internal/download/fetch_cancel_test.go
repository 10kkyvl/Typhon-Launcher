package download

import (
	"errors"
	"log/slog"
	"testing"
	"time"
)

// TestCancelFetchMetadataReleasesReservationImmediately reproduces the real
// user report: closing the add-download window while FetchMetadata is still
// waiting for a magnet's metadata used to leave the torrent added and its
// infohash reserved for the full metadataTimeout (90s), because FetchMetadata
// only ever listened on the manager's whole-lifetime m.ctx. A second attempt
// for the same hash in that window hit errHashBusy with a message implying
// another download owns it, when really it is the user's own abandoned
// attempt. CancelFetchMetadata must make the first call return at once and
// release the reservation, so the very next call is not hash-busy.
func TestCancelFetchMetadataReleasesReservationImmediately(t *testing.T) {
	m := newTestManager(t, 1)
	m.client = offlineClient(t)

	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	source := "magnet:?xt=urn:btih:" + hash

	attempt := func() error {
		done := make(chan error, 1)
		go func() {
			_, err := m.FetchMetadata(source)
			done <- err
		}()

		waitUntil(t, "FetchMetadata to reserve the infohash", func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			_, held := m.reserved[hash]
			return held
		})

		m.CancelFetchMetadata(source)

		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			t.Fatal("FetchMetadata did not return after CancelFetchMetadata")
			return nil
		}
	}

	if err := attempt(); err == nil {
		t.Fatal("cancelled FetchMetadata returned no error")
	}

	m.mu.Lock()
	_, stillReserved := m.reserved[hash]
	m.mu.Unlock()
	if stillReserved {
		t.Fatal("infohash reservation was not released right after cancellation")
	}

	if err := attempt(); errors.Is(err, errHashBusy) {
		t.Fatal("retrying FetchMetadata right after cancellation still reports errHashBusy")
	}
}

func TestDiscardOrCancelDuringFetchDoesNotPublishMetadata(t *testing.T) {
	for _, tc := range []string{"discard", "cancel after a duplicate"} {
		t.Run(tc, func(t *testing.T) {
			m := managerWithClient(t, 1)
			mi, _ := threeFileTorrent(t)
			hash, source := mi.HashInfoBytes().HexString(), writeTorrentFile(t, mi)
			once := true
			m.client.filterTrackers = func(tiers [][]string) ([][]string, []lostTracker) {
				if once {
					once = false
					if tc == "discard" {
						m.DiscardMetadata(hash)
					} else {
						if _, err := m.FetchMetadata(source); !errors.Is(err, errHashBusy) {
							t.Fatalf("duplicate: %v", err)
						}
						m.CancelFetchMetadata(source)
					}
				}
				return tiers, nil
			}
			if _, err := m.FetchMetadata(source); !errors.Is(err, errNoMetadata) {
				t.Fatalf("abandoned metadata returned: %v", err)
			}
			assertNothingLeftOfTheDiscarded(t, m, hash, source, true)
		})
	}
}

func TestKeepingMetadataDoesNotHoldTheDownloadList(t *testing.T) {
	for _, op := range []string{"manual", "task"} {
		t.Run(op, func(t *testing.T) {
			m := managerWithClient(t, 1)
			mi, _ := threeFileTorrent(t)
			hash := mi.HashInfoBytes().HexString()
			source := "magnet:?xt=urn:btih:" + hash
			observed := false
			old := slog.Default()
			slog.SetDefault(slog.New(&onLog{msg: "save metainfo", act: func() {
				observed = true
				if !m.mu.TryLock() {
					t.Error("cache write held the whole manager")
					return
				}
				_, reserved := m.reserved[hash]
				m.mu.Unlock()
				if !reserved {
					t.Error("lost the infohash while caching metadata")
				}
			}}))
			defer slog.SetDefault(old)
			if op == "manual" {
				lt, err := m.client.addMetainfo(mi, m.client.metaDir, storageOpts{})
				if err != nil {
					t.Fatal(err)
				}
				m.pending[hash] = &pending{torrent: lt, source: source}
				blockCacheDir(t, m)
				if _, err := m.StartDownload(hash, t.TempDir(), nil); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := m.store.saveMetainfo(hash, mi); err != nil {
					t.Fatal(err)
				}
				m.client.filterTrackers = func(tiers [][]string) ([][]string, []lostTracker) {
					blockCacheDir(t, m)
					return tiers, nil
				}
				if _, err := m.AddTask(t.Context(), AddRequest{InfoHash: hash, Source: source, Destination: t.TempDir()}); err != nil {
					t.Fatal(err)
				}
			}
			if !observed {
				t.Fatal("did not reach the cache write")
			}
		})
	}
}

func TestShutdownWaitsForMetadataWorkAndCancelsTheWait(t *testing.T) {
	for _, op := range []string{"fetch", "task"} {
		t.Run(op, func(t *testing.T) {
			m := managerWithClient(t, 1)
			const source = "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			dest := t.TempDir()
			client := m.client
			result := make(chan error, 1)
			go func() {
				if op == "fetch" {
					_, err := m.FetchMetadata(source)
					result <- err
				} else {
					_, err := m.AddTask(t.Context(), AddRequest{Source: source, Destination: dest})
					result <- err
				}
			}()
			waitUntil(t, "metadata request", func() bool { return len(client.cl.Torrents()) == 1 })
			stopped := make(chan error, 1)
			go func() { stopped <- m.ServiceShutdown() }()
			select {
			case err := <-stopped:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("shutdown waited for the metadata timeout")
			}
			m.mu.Lock()
			left := len(m.fetching) + len(m.pending) + len(m.reserved) + m.admitting
			m.mu.Unlock()
			if left != 0 || !clientClosed(client) {
				t.Fatalf("left %d requests, closed = %t", left, clientClosed(client))
			}
			if err := <-result; err == nil {
				t.Fatal("metadata accepted after shutdown")
			}
		})
	}
}
