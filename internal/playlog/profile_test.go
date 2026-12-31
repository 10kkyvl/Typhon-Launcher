package playlog

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestProfileSwitchDuringTitleLookup(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		sessions, returnToFirst bool
	}{
		{"stats", false, false},
		{"sessions", true, false},
		{"stats round trip", false, true},
		{"sessions round trip", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := filepath.Join(t.TempDir(), "first.json")
			second := filepath.Join(t.TempDir(), "second.json")
			s, err := newServiceAt(first, fixedNow)
			if err != nil {
				t.Fatal(err)
			}
			s.Record("same", fixedNow().Add(-time.Minute), fixedNow())
			switchTo := func(path string) {
				t.Helper()
				if err := s.UseProfile(path, func() error { return nil }); err != nil {
					t.Fatal(err)
				}
			}
			// The library switches before the lookup reads the title and can
			// even switch back before the result reaches the play log.
			s.SetTitleResolver(func([]string) map[string]string {
				switchTo(second)
				s.Record("same", fixedNow().Add(-2*time.Minute), fixedNow())
				titles := map[string]string{"same": "Second profile"}
				if tc.returnToFirst {
					switchTo(first)
				}
				return titles
			})
			if tc.sessions {
				got, err := s.Sessions("week")
				if !errors.Is(err, context.Canceled) || got.Count != 0 || len(got.Sessions) != 0 {
					t.Fatalf("stale sessions %+v, err %v", got, err)
				}
			} else {
				got, err := s.Stats("week")
				if !errors.Is(err, context.Canceled) || got.TotalSeconds != 0 || len(got.Top) != 0 || got.Longest != nil {
					t.Fatalf("stale stats %+v, err %v", got, err)
				}
			}
			s.SetTitleResolver(nil)
			want := int64(120)
			if tc.returnToFirst {
				want = 60
			}
			if got, err := s.Stats("week"); err != nil || got.TotalSeconds != want {
				t.Fatalf("fresh stats %+v, err %v, want %d seconds", got, err, want)
			}
		})
	}
}
