package library

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"testing/synctest"
)

func TestLaunchChecksTheFileBeforePreparingARuntime(t *testing.T) {
	s, game, _ := profileGame(t)
	if err := os.Remove(game.Executable); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(game.Executable, 0o755); err != nil {
		t.Fatal(err)
	}
	var prepared bool
	s.prepare = func(context.Context, launch) error { prepared = true; return errors.New("unexpected runtime") }
	if err := s.PlayGame(game.ID); !errors.Is(err, errExecutableMissing) || prepared || s.IsRunning(game.ID) {
		t.Fatalf("directory in place of executable: prepared=%v, err=%v", prepared, err)
	}
}

func TestCancelledLaunchSkipsRuntimeAndProfileWrite(t *testing.T) {
	s, game, _ := profileGame(t)
	profile := addProfile(t, s, game, "Mods", "mod.exe")
	s.cancel()
	s.prepare = func(context.Context, launch) error {
		t.Error("runtime started after cancellation")
		return context.Canceled
	}
	if err := s.PlayGameProfile(game.ID, profile.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if g := mustFind(t, s, game.ID); g.LastProfile != "" || s.IsRunning(game.ID) {
		t.Errorf("cancelled selection retained: %q", g.LastProfile)
	}
}

func TestLaunchHooksCannotChangeTheCardOrProcessArguments(t *testing.T) {
	s, game, _ := profileGame(t)
	profile := addProfile(t, s, game, "Mods", "mod.exe")
	args := []string{"-safe"}
	if _, err := s.SetLaunchArgs(game.ID, args); err != nil {
		t.Fatal(err)
	}
	seen := captureLaunches(s)
	s.AddLaunchHook(hookFunc(func(_ context.Context, g Game) error {
		g.LaunchArgs[0] = "changed"
		g.Profiles[0].Args[0] = "overwritten"
		return nil
	}))
	s.AddLaunchHook(hookFunc(func(_ context.Context, g Game) error {
		if g.LaunchArgs[0] != "-safe" || g.Profiles[0].Args[0] != "-windowed" {
			t.Error("earlier hook modified the next hook input")
		}
		return nil
	}))
	if err := s.PlayGameProfile(game.ID, profile.ID); err != nil {
		t.Fatal(err)
	}
	stopAndWait(t, s, game.ID)
	g := mustFind(t, s, game.ID)
	if !slices.Equal(g.LaunchArgs, []string{"-safe"}) || g.Profiles[0].Args[0] != "-windowed" || len(*seen) != 1 || (*seen)[0].args[0] != "-windowed" {
		t.Errorf("hook changed launch arguments: %v %v %+v", g.LaunchArgs, g.Profiles, *seen)
	}
}

func TestShutdownDrainsAnOutstandingExternalDispatch(t *testing.T) {
	s, game, _ := profileGame(t)
	s.findLocked(game.ID).External = &External{Provider: "Steam", LaunchURI: "steam://rungameid/42"}
	synctest.Test(t, func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		s.openURI = func(string) error { close(entered); <-release; return nil }
		launched := make(chan error, 1)
		go func() { launched <- s.PlayGame(game.ID) }()
		<-entered
		closed := make(chan error, 1)
		go func() { closed <- s.ServiceShutdown() }()
		synctest.Wait()
		if len(closed) != 0 {
			t.Error("shutdown returned while the URI request was in flight")
		}
		close(release)
		if err := <-launched; err != nil {
			t.Fatal(err)
		}
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if s.IsRunning(game.ID) {
			t.Error("pending external launch leaked")
		}
	})
}
