package lan

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	tstorage "github.com/anacrolix/torrent/storage"
)

func TestSeedStorageLeavesInstalledFilesAlone(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("shared data"), 13000)
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.dat", nil)
	write("b.dat", content)
	write("c.dat", nil)
	info, err := BuildInfo(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	const newer = "written by the game after sharing"
	write("a.dat", []byte(newer))
	if err := os.Remove(filepath.Join(dir, "c.dat")); err != nil {
		t.Fatal(err)
	}
	seed := flatStorage(dir, true)
	t.Cleanup(func() {
		if err := seed.Close(); err != nil {
			t.Error(err)
		}
	})
	torrent, err := tstorage.NewClient(seed).OpenTorrent(t.Context(), info, metainfo.Hash{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := torrent.Close(); err != nil {
			t.Error(err)
		}
	})
	if b, err := os.ReadFile(filepath.Join(dir, "a.dat")); err != nil || string(b) != newer {
		t.Errorf("reopening a share truncated an installed file: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "c.dat")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("recreated a removed file: %v", err)
	}
	if len(info.Files) != 3 || info.Files[0].Length != 0 || info.Files[2].Length != 0 {
		t.Fatal("changed the published metainfo")
	}
	if info.NumPieces() < 2 {
		t.Fatal("need an interior piece")
	}
	var got bytes.Buffer
	for i := range info.NumPieces() {
		p := info.Piece(i)
		piece := torrent.PieceWithHash(p, g.None[[]byte]())
		n, err := piece.WriteTo(&got)
		if n != p.Length() || err != nil {
			t.Errorf("piece %d: read %d of %d: %v", i, n, p.Length(), err)
		}
		if err := piece.MarkComplete(); err != nil {
			t.Fatal(err)
		}
		if c := piece.Completion(); c.Err != nil || !c.Ok || !c.Complete {
			t.Fatalf("piece %d not complete: %+v", i, c)
		}
		if err := piece.MarkNotComplete(); err != nil {
			t.Fatal(err)
		}
		if c := piece.Completion(); c.Err != nil || !c.Ok || c.Complete {
			t.Fatalf("piece %d still complete: %+v", i, c)
		}
	}
	if !bytes.Equal(got.Bytes(), content) {
		t.Error("shared bytes differ")
	}
	piece := torrent.PieceWithHash(info.Piece(0), g.None[[]byte]())
	if n, err := piece.WriteAt([]byte("bad"), 0); n != 0 || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("seed accepted a write: %d, %v", n, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "b.dat")); err != nil || !bytes.Equal(b, content) {
		t.Errorf("game data changed: %v", err)
	}
}

func TestRestartedShareCannotEmptyOrRecreateGameFiles(t *testing.T) {
	lib, game, dir := newTestLibraryWithGame(t)
	changed, removed := filepath.Join(dir, "data", "settings.dat"), filepath.Join(dir, "obsolete.dat")
	for _, name := range []string{changed, removed} {
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := newTestService(t, lib, nil)
	if err := s.enable(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	})
	share, err := s.Share(game.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.disable()
	const next = "new settings"
	if err := os.WriteFile(changed, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	announced := make(chan struct{}, 1)
	s.setHook(func(name string, data any) {
		if stats, ok := data.(Stats); name == EventStats && ok && stats.AnnouncesSent > 0 {
			select {
			case announced <- struct{}{}:
			default:
			}
		}
	})
	if err := s.enable(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-announced:
	case <-time.After(3 * time.Second):
		t.Fatal("cached share was not announced")
	}
	if shares := s.Shares(); len(shares) != 1 || shares[0].InfoHash != share.InfoHash {
		t.Fatal("cached share was not resumed")
	}
	if got, err := os.ReadFile(changed); err != nil || string(got) != next {
		t.Errorf("settings lost: %q, %v", got, err)
	}
	if _, err := os.Stat(removed); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("removed file returned: %v", err)
	}
}
