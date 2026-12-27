package download

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReferencedGameIDs(t *testing.T) {
	cases := []struct {
		name  string
		items map[string]Status
		games map[string]string
		want  []string
	}{
		{name: "empty", want: []string{}},
		{
			name:  "empty ids are skipped",
			items: map[string]Status{"a": StatusQueued, "b": StatusCompleted},
			games: map[string]string{"a": "", "b": "g1"},
			want:  []string{"g1"},
		},
		{
			name:  "duplicates collapse and every status counts, sorted",
			items: map[string]Status{"a": StatusQueued, "b": StatusCompleted, "c": StatusFailed, "d": StatusDownloading},
			games: map[string]string{"a": "zz", "b": "aa", "c": "zz", "d": "mm"},
			want:  []string{"aa", "mm", "zz"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t, 2)
			for id, status := range tc.items {
				d := m.addTestItem(id, status)
				m.mu.Lock()
				d.Origin.GameID = tc.games[id]
				m.mu.Unlock()
			}
			got, err := m.ReferencedGameIDs()
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("ReferencedGameIDs() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// Until the stored list is read the manager holds no downloads, and an empty
// answer would let the catalog drop the records they need.
func TestReferencedGameIDsRefuseAListThatWasNotRead(t *testing.T) {
	t.Run("not started", func(t *testing.T) {
		m, err := newManagerAt(t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		closePieceCompletionOnCleanup(t, m)

		if ids, err := m.ReferencedGameIDs(); !errors.Is(err, errStateUnread) {
			t.Fatalf("ReferencedGameIDs() = %#v, %v, want errStateUnread", ids, err)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "downloads.json"), []byte("not json at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		m := mustManagerAt(t, dir)
		if err := m.ServiceStartup(t.Context(), application.ServiceOptions{}); err == nil {
			t.Fatal("an unreadable list must stop the start")
		}

		if ids, err := m.ReferencedGameIDs(); !errors.Is(err, errStateUnread) {
			t.Fatalf("ReferencedGameIDs() = %#v, %v, want errStateUnread", ids, err)
		}
	})
}
