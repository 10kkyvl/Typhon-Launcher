package accountsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileMigrationDoesNotGuessOrAdoptForeignLedgers(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		root := t.TempDir()
		seed := func(id string) {
			st := emptyState()
			st.Owner = id
			st.DeviceID = "device-" + id
			st.Games["42"] = gameState{Baseline: 100}
			if err := (&store{dir: root, owner: id}).save(st); err != nil {
				t.Fatal(err)
			}
		}
		seed("a")
		if multiple {
			seed("b")
		}
		b, err := ProfileDir(root, "b")
		if err != nil || b == root {
			t.Fatalf("B claimed old root: %s %v", b, err)
		}
		a, err := ProfileDir(root, "a")
		if err != nil || a == b || (a == root) == multiple {
			t.Fatalf("A root: %s %v", a, err)
		}
		for _, id := range []string{"a", "b", ""} {
			dir, err := ProfileDir(root, id)
			if err != nil {
				t.Fatal(err)
			}
			st, err := (&store{owner: id, dir: dir}).load()
			if err != nil || (dir != root && len(st.Games) != 0) {
				t.Fatalf("stale deletion hazard %q %v", id, err)
			}
		}
		orig, err := (&store{owner: "a", dir: root}).load()
		if err != nil || orig.Games["42"].Baseline != 100 {
			t.Fatal("legacy state modified")
		}
		if err := os.WriteFile(filepath.Join(root, rootOwnerFile), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ProfileDir(root, "b"); err == nil {
			t.Fatal("corrupt owner accepted")
		}
	}
}

func TestLegacyLedgerFollowsOnlyItsOriginalOwner(t *testing.T) {
	root := t.TempDir()
	st := emptyState()
	st.Owner = "old"
	st.DeviceID = "original"
	if err := newStore(root).save(st); err != nil {
		t.Fatal(err)
	}
	if dir, err := ProfileDir(root, "new"); err != nil || dir == root {
		t.Fatalf("new user inherited old root %q, %v", dir, err)
	}
	if dir, err := ProfileDir(root, "old"); err != nil || dir != root {
		t.Fatalf("original account lost files %q %v", dir, err)
	}
}
