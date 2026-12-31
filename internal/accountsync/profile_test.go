package accountsync

import (
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/handoffgate"
	"typhon/internal/storage"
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

func TestHandoffDefersOwnershipUntilTheLastLegacyWrite(t *testing.T) {
	root := t.TempDir()
	seed := func(id string) {
		t.Helper()
		state := emptyState()
		state.Owner = id
		if err := (&store{dir: root, owner: id}).save(state); err != nil {
			t.Fatal(err)
		}
	}
	seed("A")
	handoffgate.Arm()
	defer handoffgate.Open()
	if dir, err := StartupProfileDir(root, "A"); err != nil || dir != root {
		t.Fatalf("preview A: %q %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(root, rootOwnerFile)); !os.IsNotExist(err) {
		t.Fatalf("recorded a provisional owner: %v", err)
	}
	seed("B")
	for _, id := range []string{"A", "B", "", "A", ""} {
		dir, err := ProfileDir(root, id)
		if err != nil || (dir == root) != (id == "") {
			t.Fatalf("profile %q: %q %v", id, dir, err)
		}
	}
}

func TestSharedLegacyFilesStayWithGuest(t *testing.T) {
	for _, mode := range []string{"conflicting ledgers", "unclaimed marker"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			legacy := emptyState()
			legacy.Owner = "A"
			legacy.Games["5"] = gameState{Baseline: 50}
			if err := newStore(root).save(legacy); err != nil {
				t.Fatal(err)
			}
			if mode == "conflicting ledgers" {
				other := emptyState()
				other.Owner = "B"
				if err := (&store{dir: root, owner: "B"}).save(other); err != nil {
					t.Fatal(err)
				}
			} else if err := storage.Save(filepath.Join(root, rootOwnerFile), 1, "unclaimed"); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"", "A", "B", "new", ""} {
				dir, err := ProfileDir(root, id)
				if err != nil || (dir == root) != (id == "") {
					t.Fatalf("profile %q: %q %v", id, dir, err)
				}
				state, err := (&store{dir: dir, owner: id}).loadProfile()
				if err != nil || len(state.Games) != 0 || state.Owner != "" {
					t.Fatalf("profile %q adopted a stale sync ledger: %v", id, err)
				}
			}
		})
	}
}
