package storage

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSnapshotGenerationAndSubstitution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "games.json")
	base := []string{"A", "B", "C"}
	if err := SaveList(path, 1, base); err != nil {
		t.Fatal(err)
	}
	var got []string
	old, err := LoadSnapshot(path, 1, &got)
	if err != nil || old == "" || !slices.Equal(got, base) {
		t.Fatalf("legacy load: %v %v", got, err)
	}
	if again, err := LoadSnapshot(path, 1, &got); err != nil || again != old {
		t.Fatal("unstable legacy revision")
	}
	rev, err := SaveListSnapshot(path, 1, base, map[int]string{0: "X", 2: "Y"})
	if err != nil || rev == old || rev == "" {
		t.Fatalf("replace snapshot: %q %v", rev, err)
	}
	if !slices.Equal(base, []string{"A", "B", "C"}) {
		t.Fatal("input changed")
	}
	want := []string{"X", "B", "Y"}
	if err := Load(path, 1, nil, &got); err != nil || !slices.Equal(got, want) {
		t.Fatalf("legacy reader: %v %v", got, err)
	}
	if _, err := SaveListSnapshot(path, 1, base, map[int]string{3: "D"}); err == nil {
		t.Fatal("accepted invalid index")
	}
	if id, err := LoadSnapshot(path, 1, &got); err != nil || id != rev || !slices.Equal(got, want) {
		t.Fatalf("reload: %q %v %v", id, got, err)
	}
}
