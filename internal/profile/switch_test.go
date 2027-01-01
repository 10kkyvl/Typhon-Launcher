package profile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"typhon/internal/account"
	"typhon/internal/library"
	"typhon/internal/playlog"
)

func TestProfileReadRejectsSwitchDuringLayout(t *testing.T) {
	for _, method := range []string{"snapshot", "preview"} {
		t.Run(method, func(t *testing.T) {
			first, second := t.TempDir(), t.TempDir()
			path := filepath.Join(first, "library.json")
			if err := os.WriteFile(path, []byte(`[{"id":"one","title":"Private game","favorite":true,"playtimeSeconds":3600}]`), 0600); err != nil {
				t.Fatal(err)
			}
			lib, err := library.NewServiceAt(path)
			if err != nil {
				t.Fatal(err)
			}
			log, err := playlog.NewServiceAt(filepath.Join(first, "playlog.json"))
			if err != nil {
				t.Fatal(err)
			}
			service, err := NewService(lib, log, stubCatalog{}, func() []string { return []string{"favorites"} }, func() []account.LayoutBlock {
				if err := lib.UseProfile(filepath.Join(second, "library.json"), func() error {
					return log.UseProfile(filepath.Join(second, "playlog.json"), func() error { return nil })
				}); err != nil {
					t.Fatal(err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			read := service.Snapshot
			if method == "preview" {
				read = service.Preview
			}
			if snap, err := read(); !errors.Is(err, context.Canceled) || snap.Stats.Games != 0 || len(snap.Showcase) != 0 {
				t.Fatalf("stale profile returned %d games and %d showcases, err=%v", snap.Stats.Games, len(snap.Showcase), err)
			}
			if snap, err := read(); err != nil || snap.Stats.Games != 0 {
				t.Fatalf("fresh profile returned %d games, err=%v", snap.Stats.Games, err)
			}
		})
	}
}
