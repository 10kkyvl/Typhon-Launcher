package download

import (
	"errors"
	"testing"
)

func TestFilePageBoundsAndSnapshot(t *testing.T) {
	files := make([]FileState, 5000)
	for i := range files {
		files[i].BytesDone = int64(i)
	}
	m := &Manager{items: []*Download{{ID: "a", Files: files}}}
	for _, c := range []struct{ start, limit, offset, count int }{
		{0, 40, 0, 40}, {4990, 40, 4990, 10}, {5010, 40, 5000, 0}, {-1, 100000, 0, 200}, {20, -1, 20, 0},
	} {
		got, err := m.GetFilePage("a", c.start, c.limit)
		if err != nil || got.Offset != c.offset || len(got.Files) != c.count || got.Total != len(files) {
			t.Fatalf("unexpected page for %+v: %+v %v", c, got, err)
		}
		if len(got.Files) > 0 {
			if got.Files[0].BytesDone != int64(c.offset) {
				t.Fatalf("wrong offset %d", c.offset)
			}
			got.Files[0].BytesDone = -1
			if files[c.offset].BytesDone < 0 {
				t.Fatal("shared file data")
			}
		}
	}
	if _, err := m.GetFilePage("missing", 0, 40); !errors.Is(err, errNotFound) {
		t.Fatalf("missing download: %v", err)
	}
}
