package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"typhon/internal/download"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReferencedGameIDs(t *testing.T) {
	cases := []struct {
		name string
		ids  []string
		want []string
	}{
		{name: "empty", want: []string{}},
		{name: "empty ids are skipped", ids: []string{"", "g1", ""}, want: []string{"g1"}},
		{name: "duplicates collapse, sorted", ids: []string{"zz", "aa", "zz", "mm", "aa"}, want: []string{"aa", "mm", "zz"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newTestService(t)
			s.mu.Lock()
			for _, id := range tc.ids {
				s.items = append(s.items, &Installation{Origin: download.Origin{GameID: id}})
			}
			s.mu.Unlock()
			got, err := s.ReferencedGameIDs()
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("ReferencedGameIDs() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// Until the stored list is read the service holds no installs, and an empty
// answer would let the catalog drop the records they need.
func TestReferencedGameIDsRefuseAListThatWasNotRead(t *testing.T) {
	t.Run("not started", func(t *testing.T) {
		s := mustServiceAt(t, t.TempDir())

		if ids, err := s.ReferencedGameIDs(); !errors.Is(err, errStoreNotLoaded) {
			t.Fatalf("ReferencedGameIDs() = %#v, %v, want errStoreNotLoaded", ids, err)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "installations.json"), []byte("not json at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := mustServiceAt(t, dir)
		if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err == nil {
			t.Fatal("an unreadable list must stop the start")
		}

		if ids, err := s.ReferencedGameIDs(); !errors.Is(err, errStoreNotLoaded) {
			t.Fatalf("ReferencedGameIDs() = %#v, %v, want errStoreNotLoaded", ids, err)
		}
	})
}
