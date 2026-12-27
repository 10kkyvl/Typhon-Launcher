package wine

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRelativeGameRequiresAConfirmedCrossOverImage(t *testing.T) {
	const root = "/Applications/CrossOver.app"
	const child = "/Games/Space Journey/bin/Real.exe"
	const wine = root + "/Contents/SharedSupport/CrossOver/lib/wine/x86_64-unix/wine"
	const stamp = "511 Sun Sep  6 07:31:35 2026 "
	const command = stamp + ".\\bin\\real.exe child-run"
	b := Bottle{Games: "/Games", Drive: "t", Key: "/Games/Space Journey"}
	if rows := parsePS(command); len(rows) != 0 {
		t.Fatalf("relative command was trusted for process control: %+v", rows)
	}
	for _, tc := range []struct {
		name, cmd, loader, image string
		want                     bool
	}{
		{"child", command, wine, child, true},
		{"bare filename", stamp + "Real.exe /launch", wine, child, true},
		{"missing image", command, wine, "", false},
		{"not CrossOver", command, "/usr/bin/wine", child, false},
		{"another bundle", command, strings.Replace(wine, "app/", "app.old/", 1), child, false},
		{"wrong subfolder", command, wine, "/Games/Space Journey/real.exe", false},
		{"another game", command, wine, "/Games/Space Journey 2/bin/Real.exe", false},
		{"wrong binary", command, wine, "/Games/Space Journey/bin/service.exe", false},
		{"arguments only", stamp + "/bin/sh .\\bin\\real.exe", wine, child, false},
		{"absolute stays separate", stamp + "T:\\Space Journey\\bin\\Real.exe", wine, child, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lookup := func(pid int, start time.Time) (string, string) {
				if pid != 511 || !start.Equal(time.Date(2026, 9, 6, 7, 31, 35, 0, time.Local)) {
					t.Fatalf("unexpected identity %d %s", pid, start)
				}
				return tc.loader, tc.image
			}
			got, err := relativeGames(t.Context(), tc.cmd, root, []Bottle{b}, nil, lookup)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.want {
				if len(got) > 0 {
					t.Fatalf("unexpected game: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].PID != 511 || got[0].Path != child || got[0].WinPath != "T:\\Space Journey\\bin\\Real.exe" {
				t.Fatalf("game: %+v", got)
			}
		})
	}
}

func TestRelativeGameHonoursSharedDrivesAndCancellation(t *testing.T) {
	const root = "/Applications/CrossOver.app"
	const cmd = "68 Sun Sep  6 07:31:35 2026 .\\Play.exe"
	shared := driveMap{"c": "/system", "y": "/Users/demo", "u": "/Users/demo/Owned"}
	image := "/Users/demo/Owned/Game/Play.exe"
	lookup := func(int, time.Time) (string, string) {
		return root + "/Contents/SharedSupport/CrossOver/lib/wine/x86_64-unix/wine", image
	}
	got, err := relativeGames(t.Context(), cmd, root, nil, shared, lookup)
	if err != nil || len(got) != 1 || got[0].WinPath != "U:\\Game\\Play.exe" || got[0].Path != image {
		t.Fatalf("shared %+v %v", got, err)
	}
	for _, outside := range []string{"/system/Play.exe", "/unmapped/Play.exe"} {
		image = outside
		got, err = relativeGames(t.Context(), cmd, root, nil, shared, lookup)
		if err != nil || len(got) != 0 {
			t.Fatalf("wrong drive %+v %v", got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = relativeGames(ctx, cmd, root, nil, shared, lookup); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled enumeration: %v", err)
	}
}

func TestRelativeImageRejectsRecycledProcess(t *testing.T) {
	if loader, image := wineImage(os.Getpid(), time.Unix(1, 0)); loader != "" || image != "" {
		t.Fatalf("reused PID returned %q %q", loader, image)
	}
}
