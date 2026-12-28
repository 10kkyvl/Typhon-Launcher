package wine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWineGamePrefix(t *testing.T) {
	m, dir, _ := newTestManager(t)
	m.rt.Wine = "/Applications/Wine Stable.app/Contents/Resources/wine/bin/wine"
	b := Bottle{Name: "Game", Path: filepath.Join(dir, "Game"), Key: "/Games/Some Game", Games: "/Games", Drive: "t"}
	if err := os.Mkdir(b.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeMarker(b.Path, b); err != nil {
		t.Fatal(err)
	}
	const row = " Sun Sep  6 07:33:38 2026 "
	const game = `T:\Some Game\game.exe --windowed`
	m.psOutput = func() (string, error) {
		return strings.Join([]string{
			"51" + row + game, "52" + row + game, "53" + row + m.rt.Wine + "64 " + game,
			"54" + row + game, "0" + row + game, "55" + row + "/bin/sh -c " + m.rt.Wine + " " + game,
		}, "\n"), nil
	}
	m.processEnv = func(pid int) (string, error) {
		switch pid {
		case 52:
			return "WINEPREFIX=" + b.Path + ".other", nil
		case 54:
			return "CX_BOTTLE=Game", nil
		}
		return "WINEPREFIX=" + b.Path + " OTHER=123", nil
	}
	check := func(got []Process, err error) {
		t.Helper()
		if err != nil || len(got) != 2 || got[0].PID != 51 || got[1].PID != 53 || got[1].Path != "/Games/Some Game/game.exe" || got[1].CreatedAt.IsZero() {
			t.Fatalf("processes = %+v, err = %v", got, err)
		}
	}
	check(m.Processes(t.Context(), b))
	check(m.AllProcesses(t.Context()))
}

func TestWineSteamPrefix(t *testing.T) {
	m, dir, _ := newTestManager(t)
	m.rt.Wine = "/opt/wine/bin/wine"
	b := Bottle{Name: "Some Steam", Path: filepath.Join(dir, "Some Steam"), Shared: true}
	m.psOutput = func() (string, error) {
		return `87451 Sun Sep  6 07:31:35 2026 C:\Program Files (x86)\Steam\steam.exe`, nil
	}
	for _, tc := range []struct {
		env  string
		want bool
	}{
		{"WINEPREFIX=" + b.Path + " TEST=1", true},
		{"CX_BOTTLE=" + b.Name + " WINEPREFIX=" + b.Path + ".other", false},
		{"CX_BOTTLE=" + b.Name, false},
	} {
		m.processEnv = func(int) (string, error) { return tc.env, nil }
		if got, err := m.SteamRunning(t.Context(), b); err != nil || got != tc.want {
			t.Fatalf("SteamRunning(%q)=%v, %v", tc.env, got, err)
		}
	}
}

func TestWineServerOnlyStopsPrivatePrefix(t *testing.T) {
	m, dir, log := newTestManager(t)
	m.rt.Wine = filepath.Join(m.rt.Root, "wine")
	b := Bottle{Name: "Game", Path: filepath.Join(dir, "Game")}
	if err := os.Mkdir(b.Path, 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho \"$*|$WINEPREFIX|$CX_BOTTLE\" >> \"" + log + "\"\n"
	if err := os.WriteFile(m.rt.WineServer, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WINEPREFIX", "/wrong")
	t.Setenv("CX_BOTTLE", "Wrong")
	link := Bottle{Name: "Link", Path: filepath.Join(dir, "Link")}
	if err := os.Symlink(b.Path, link.Path); err != nil {
		t.Fatal(err)
	}
	for _, stop := range []func(Bottle) error{m.Kill, func(b Bottle) error { return m.KillContext(t.Context(), b) }} {
		if err := stop(b); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []Bottle{link, {Name: b.Name, Path: b.Path, Shared: true}, {Name: b.Name}, {Name: b.Name, Path: dir + ".other"}} {
			if err := stop(bad); err == nil {
				t.Errorf("wineserver accepted %+v", bad)
			}
		}
	}
	got, err := os.ReadFile(log)
	if err != nil || string(got) != strings.Repeat("-k|"+b.Path+"|\n", 2) {
		t.Fatalf("wineserver calls %q, %v", got, err)
	}
}

func TestWineSharedStopChecksPrefixAndStart(t *testing.T) {
	if os.Getenv("TYPHON_TEST_WINE_CHILD") == "1" {
		if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
			t.Fatal(err)
		}
		return
	}
	m, dir, _ := newTestManager(t)
	m.rt.Wine = "/opt/wine/bin/wine"
	home := t.TempDir()
	t.Setenv(SharedBottleEnv, "Steam")
	fakeSharedBottle(t, dir, "Steam", home)
	b, err := m.SharedBottle(filepath.Join(home, "Demo"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// An argument resembling an environment assignment must not change ownership.
	other := b
	other.Path = fakeSharedBottle(t, dir, "Other", home)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // G204: the current test binary with a fixed test selection.
	child := exec.CommandContext(ctx, self, "-test.run=^TestWineSharedStopChecksPrefixAndStart$", "--", "WINEPREFIX="+other.Path)
	child.Args[0] = `Y:\Demo\game.exe`
	child.Env = []string{"TYPHON_TEST_WINE_CHILD=1", "WINEPREFIX=" + b.Path}
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			cancel()
			if err := child.Wait(); err == nil {
				t.Error("child exited unexpectedly")
			}
		}
	}()
	pid := child.Process.Pid
	snapshot, err := psOutput(ctx, "-ww", "-p", strconv.Itoa(pid), "-o", "pid,lstart,command")
	if err != nil {
		t.Fatal(err)
	}
	m.psOutput = func() (string, error) { return snapshot, nil }
	current, err := m.Processes(ctx, b)
	if err != nil || len(current) != 1 || current[0].PID != pid || current[0].Path != filepath.Join(home, "Demo", "game.exe") {
		t.Fatalf("fake game not detected: %+v, %v, %q", current, err, snapshot)
	}
	all, err := m.AllProcesses(ctx)
	if err != nil || len(all) != 1 || all[0] != current[0] {
		t.Fatalf("shared process not tracked: %+v, %v", all, err)
	}
	checkSpared := func(target Bottle) {
		t.Helper()
		if err := m.KillProcesses(ctx, target); err != nil {
			t.Fatal(err)
		}
		if _, err := input.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		reply := make([]byte, 1)
		if _, err := io.ReadFull(output, reply); err != nil || string(reply) != "x" {
			t.Fatalf("killed an unrelated process: %q, %v", reply, err)
		}
	}
	checkSpared(other)
	m.psOutput = func() (string, error) { return fmt.Sprintf(`%d Sun Sep  6 07:33:38 2020 Y:\Demo\game.exe`, pid), nil }
	checkSpared(b)
	m.psOutput = func() (string, error) { return snapshot, nil }
	if err := m.KillProcesses(ctx, b); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := child.Wait(); !errors.As(err, &exit) || ctx.Err() != nil {
		t.Fatalf("stop failed: %v, %v", err, ctx.Err())
	}
}
