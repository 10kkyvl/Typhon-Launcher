package download

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestDownloadRecordRoundTrip(t *testing.T) {
	added := time.Unix(1700000000, 0).UTC()
	completed := added.Add(time.Hour)
	autoInstall := false
	want := record{
		ID: "download", Name: "title", Type: TypeTorrent, Source: "source",
		InfoHash: "hash", Destination: "dir", Status: StatusCompleted,
		Downloaded: 1024, Total: 2048, Seeding: true, Flat: true, InPlace: true, Root: "root",
		Origin:  Origin{ReleaseID: "release", GameID: "game", AutoInstall: &autoInstall, ReleaseUploadedAt: &added},
		AddedAt: added, CompletedAt: &completed, Error: "message", IgnoreSchedule: true, ImageAttempted: true,
	}
	for _, selection := range [][]int{nil, {}, {0, 2}} {
		want.Selected = selection
		d := fromRecord(want)
		if got := toRecord(d); !reflect.DeepEqual(got, want) {
			t.Fatalf("round trip = %#v, want %#v", got, want)
		}
		if d.ETASeconds != -1 {
			t.Errorf("restored ETA = %d, want unknown", d.ETASeconds)
		}
	}

	d := fromRecord(record{Selected: []int{0}})
	if d.Type != TypeTorrent {
		t.Errorf("legacy type = %q, want torrent", d.Type)
	}
	d.Files = []FileState{{}, {Selected: true}}
	if got := toRecord(d).Selected; !reflect.DeepEqual(got, []int{1}) {
		t.Errorf("current selection = %v, want [1]", got)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s := newStore(t.TempDir())
	completedAt := time.Now().Truncate(time.Second)
	records := []record{
		{
			ID:          "a",
			Name:        "Game A",
			Type:        TypeTorrent,
			Source:      "magnet:?xt=urn:btih:aaaa",
			InfoHash:    "aaaa",
			Destination: `D:\Games`,
			Status:      StatusDownloading,
			Selected:    []int{0, 2},
			Downloaded:  512,
			Total:       2048,
			AddedAt:     time.Now().Truncate(time.Second),
		},
		{
			ID:          "b",
			Name:        "Game B",
			Type:        TypeTorrent,
			InfoHash:    "bbbb",
			Status:      StatusCompleted,
			Seeding:     true,
			CompletedAt: &completedAt,
		},
	}
	if err := s.save(records); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.listPath()); err != nil {
		t.Fatalf("downloads.json missing: %v", err)
	}

	loaded, err := newStore(s.dir).load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("loaded %d records, want 2", len(loaded))
	}
	if loaded[0].ID != "a" || loaded[1].ID != "b" {
		t.Fatalf("order not preserved: %v", loaded)
	}
	if len(loaded[0].Selected) != 2 || loaded[0].Selected[1] != 2 {
		t.Fatalf("selection = %v", loaded[0].Selected)
	}
	if loaded[1].CompletedAt == nil || !loaded[1].CompletedAt.Equal(completedAt) {
		t.Fatalf("completedAt = %v, want %v", loaded[1].CompletedAt, completedAt)
	}
}

func TestStoreSaveLeavesNoTempFile(t *testing.T) {
	s := newStore(t.TempDir())
	if err := s.save([]record{{ID: "a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.listPath() + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}

func TestStoreCorruptFileFailsLoad(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "downloads.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := newStore(dir).load()
	if err == nil {
		t.Fatalf("load = %v, want error", got)
	}
}

func writeTestMetainfo(t *testing.T, s *store, infoHash string) {
	t.Helper()
	path := s.metainfoPath(infoHash)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("d4:infod4:name1:aee"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStoreHasMetainfo(t *testing.T) {
	s := newStore(t.TempDir())
	if s.hasMetainfo("aaaa") {
		t.Fatal("reported metainfo that was never written")
	}
	writeTestMetainfo(t, s, "aaaa")
	if !s.hasMetainfo("aaaa") {
		t.Fatal("written metainfo not found")
	}
}

func TestStoreSweepMetainfoRemovesOrphans(t *testing.T) {
	s := newStore(t.TempDir())
	writeTestMetainfo(t, s, "keep")
	writeTestMetainfo(t, s, "orphan")

	s.sweepMetainfo(map[string]bool{"keep": true})

	if !s.hasMetainfo("keep") {
		t.Fatal("known metainfo removed")
	}
	if s.hasMetainfo("orphan") {
		t.Fatal("orphaned metainfo kept")
	}
}

func TestStoreSweepMetainfoWithoutDirectory(t *testing.T) {
	newStore(t.TempDir()).sweepMetainfo(nil)
}

func TestStoreKeepsOrigin(t *testing.T) {
	s := newStore(t.TempDir())
	origin := Origin{ReleaseID: "rel-1", SourceID: "src-1", GameID: "game-1"}
	if err := s.save([]record{{ID: "a", InfoHash: "aaaa", Origin: origin}}); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Origin != origin {
		t.Fatalf("origin = %+v, want %+v", loaded[0].Origin, origin)
	}
}
