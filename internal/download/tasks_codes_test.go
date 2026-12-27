package download

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

// AddTask serves an update and a repair, whose card says the words of the
// download code it gets (updateErrors.ts); an uncoded refusal reads there as
// "could not complete the update".
func TestAddTaskRefusalsCarryTheirDownloadCode(t *testing.T) {
	cached := func(t *testing.T, m *Manager) string {
		t.Helper()
		mi, _ := threeFileTorrent(t)
		hash := mi.HashInfoBytes().HexString()
		if err := m.store.saveMetainfo(hash, mi); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, m *Manager) AddRequest
		code  string
		cause error
	}{
		{"blank destination", func(t *testing.T, m *Manager) AddRequest {
			return AddRequest{InfoHash: cached(t, m), Destination: "  "}
		}, "download.empty_destination", errEmptyDestination},
		{"destination below a file", func(t *testing.T, m *Manager) AddRequest {
			file := filepath.Join(t.TempDir(), "occupied")
			writeFile(t, file, "x")
			return AddRequest{InfoHash: cached(t, m), Destination: filepath.Join(file, "sub")}
		}, "download.destination_unavailable", errDestUnavailable},
		{"malformed magnet link", func(t *testing.T, m *Manager) AddRequest {
			return AddRequest{Source: "magnet:?xt=urn:btih:not-a-hash", Destination: t.TempDir()}
		}, "download.invalid_magnet", errInvalidMagnet},
		{"torrent file over the size limit", func(t *testing.T, m *Manager) AddRequest {
			return AddRequest{Source: writeBencoded(t, maxMetainfoSize+1), Destination: t.TempDir()}
		}, "download.torrent_read_failed", errMetainfoTooLarge},
		{"torrent file that is missing", func(t *testing.T, m *Manager) AddRequest {
			return AddRequest{Source: filepath.Join(t.TempDir(), "gone.torrent"), Destination: t.TempDir()}
		}, "download.torrent_read_failed", os.ErrNotExist},
		{"cached torrent over the size limit", func(t *testing.T, m *Manager) AddRequest {
			writeCacheBytes(t, m.store, "cccc", bencodedComment(maxMetainfoSize+1))
			return AddRequest{InfoHash: "cccc", Destination: t.TempDir()}
		}, "download.torrent_read_failed", errMetainfoTooLarge},
		{"an infohash that is already a download", func(t *testing.T, m *Manager) AddRequest {
			hash := cached(t, m)
			m.addTestItem("a", StatusPaused)
			setItem(m, "a", func(d *Download) { d.InfoHash = hash })
			attachFake(m, "a")
			return AddRequest{InfoHash: hash, Destination: t.TempDir()}
		}, "download.duplicate_download", errDuplicateTask},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := managerWithClient(t, 1)
			req := c.setup(t, m)
			before := len(m.List())

			_, err := m.AddTask(t.Context(), req)

			if got := uierr.Code(err); got != c.code {
				t.Fatalf("code = %q, want %q (error %v)", got, c.code, err)
			}
			if !errors.Is(err, c.cause) {
				t.Fatalf("error = %v, want its cause %v kept", err, c.cause)
			}
			if got := len(m.List()); got != before {
				t.Fatalf("downloads = %d, want %d", got, before)
			}
		})
	}
}

// The failed update's telemetry event classifies the error, and the update
// card and the history keep its text: a magnet the URL parser refuses is the
// download code there, never a network error, and its text is not kept.
func TestAddTaskRefusesAMalformedMagnetAsItsCodeAlone(t *testing.T) {
	for name, magnet := range map[string]string{
		"a control character": "magnet:?xt=urn:btih:a748597437835a2fd0d2e06f8edd86fee316a84d&dn=bad\x01name",
		"not a hash":          "magnet:?xt=urn:btih:not-a-hash",
	} {
		t.Run(name, func(t *testing.T) {
			m := managerWithClient(t, 1)

			_, err := m.AddTask(t.Context(), AddRequest{Source: magnet, Destination: t.TempDir()})

			if got := usagestats.Classify(err); got != "download_invalid_magnet" {
				t.Fatalf("classified as %q, want download_invalid_magnet (error %v)", got, err)
			}
			if err != nil && strings.Contains(err.Error(), "btih") {
				t.Fatalf("the error text %q carries the magnet", err)
			}
		})
	}
}

func TestAddTaskSaysANonWritableDestinationIsAPermissionProblem(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only folder refuses a new subfolder only to an unprivileged user on a POSIX system")
	}
	parent := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		//nolint:gosec // G302: the folder gets its usual mode back, or t.TempDir() cannot remove it
		if err := os.Chmod(parent, 0o755); err != nil {
			t.Errorf("unlock %s: %v", parent, err)
		}
	})
	m := managerWithClient(t, 1)
	mi, _ := threeFileTorrent(t)
	hash := mi.HashInfoBytes().HexString()
	if err := m.store.saveMetainfo(hash, mi); err != nil {
		t.Fatal(err)
	}

	_, err := m.AddTask(t.Context(), AddRequest{InfoHash: hash, Destination: filepath.Join(parent, "sub")})

	if got := uierr.Code(err); got != "download.destination_permission" {
		t.Fatalf("code = %q, want download.destination_permission (error %v)", got, err)
	}
	if len(m.List()) != 0 {
		t.Fatal("a refused task was added")
	}
}
