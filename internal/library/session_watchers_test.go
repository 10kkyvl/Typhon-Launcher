package library

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"typhon/internal/history"
	"typhon/internal/procs"
	"typhon/internal/usagestats"
)

type onlyStops chan string

func (w onlyStops) SessionStopped(id string) { w <- id }

func TestWatcherCanSubscribeToStopsOnly(t *testing.T) {
	s, g, _ := profileGame(t)
	captureLaunches(s)
	w := make(onlyStops, 2)
	s.AddSessionWatcher(w)
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	if len(w) != 0 {
		t.Fatal("stop before process exit")
	}
	stopAndWait(t, s, g.ID)
	if len(w) != 1 || <-w != g.ID {
		t.Fatal("missing or duplicate stop")
	}
}

type watchFuncs struct {
	start  func(Game)
	change func(Game, time.Time)
	stop   func(string)
}

func (w watchFuncs) SessionStarted(g Game) {
	if w.start != nil {
		w.start(g)
	}
}
func (w watchFuncs) SessionChanged(g Game, at time.Time) {
	if w.change != nil {
		w.change(g, at)
	}
}
func (w watchFuncs) SessionStopped(id string) {
	if w.stop != nil {
		w.stop(id)
	}
}

func TestSessionSubscribersCanReadAndChangeTheLibraryInOrder(t *testing.T) {
	s, g, _ := profileGame(t)
	if _, err := s.SetLaunchArgs(g.ID, []string{"-safe"}); err != nil {
		t.Fatal(err)
	}
	seen := captureLaunches(s)
	var calls []string
	report := func(name string) bool {
		calls = append(calls, name)
		if !s.mu.TryLock() {
			t.Errorf("library locked in %s", name)
			return false
		}
		s.mu.Unlock()
		s.GetGames()
		return true
	}
	s.SetUsageRecorder(func(ev usagestats.Event) {
		switch ev.Type {
		case usagestats.TypeGameStarted:
			report("usage-start")
		case usagestats.TypeGameStopped:
			report("usage-stop")
		}
	})
	s.SetHistoryRecorder(func(r history.Record) error {
		report(string(r.Kind))
		return nil
	})
	s.AddSessionWatcher(watchFuncs{
		start: func(game Game) {
			game.LaunchArgs[0] = "modified by listener"
			if report("start-1") {
				if _, err := s.SetHidePresence(game.ID, true); err != nil {
					t.Error(err)
				}
			}
		},
		change: func(game Game, at time.Time) {
			report("changed")
			if !game.HidePresence || at.IsZero() {
				t.Errorf("incorrect presence snapshot: %v at %v", game.HidePresence, at)
			}
		},
		stop: func(string) { report("stop") },
	})
	s.AddSessionWatcher(watchFuncs{start: func(game Game) {
		report("start-2")
		if game.LaunchArgs[0] != "-safe" || game.HidePresence {
			t.Error("start snapshot changed before the second subscriber")
		}
	}})
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	stopAndWait(t, s, g.ID)
	if (*seen)[0].args[0] != "-safe" || mustFind(t, s, g.ID).LaunchArgs[0] != "-safe" {
		t.Error("session callback changed the game")
	}
	if err := s.MarkUninstalled(g.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveGame(g.ID); err != nil {
		t.Fatal(err)
	}
	want := []string{"start-1", "start-2", "usage-start", "changed", "stop", "usage-stop", string(history.KindUninstalled), string(history.KindRemoved)}
	if !slices.Equal(calls, want) {
		t.Fatalf("callback order %v, want %v", calls, want)
	}
}

func TestDetectedSessionDeliversAConcurrentRemovalAfterStart(t *testing.T) {
	s, external := syncFixture(t)
	g := s.GetGames()[0]
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 312, Path: filepath.Join(external.InstallDir, "game.exe"), CreatedAt: time.Now().Add(-time.Minute)}}, true, nil
	}
	synctest.Test(t, func(t *testing.T) {
		entered, release, detected := make(chan struct{}), make(chan struct{}), make(chan struct{})
		events := make(chan string, 4)
		s.AddSessionWatcher(watchFuncs{
			start: func(Game) { close(entered); <-release; events <- "started" },
			stop:  func(id string) { events <- "stopped " + id },
		})
		s.SetHistoryRecorder(func(r history.Record) error { events <- string(r.Kind); return nil })
		go func() { s.detectTick(t.Context()); close(detected) }()
		select {
		case <-entered:
		case <-detected:
			t.Fatal("did not detect external game")
		}
		if !s.mu.TryLock() {
			close(release)
			<-detected
			t.Fatal("slow subscriber blocked library access")
		}
		s.mu.Unlock()
		if n, err := s.RemoveExternal([]ExternalRef{{Provider: external.Provider, AppID: external.AppID}}); err != nil || n != 1 {
			t.Errorf("remove external: %d %v", n, err)
		}
		if s.IsRunning(g.ID) || len(s.GetGames()) != 0 {
			t.Error("removal did not commit")
		}
		if len(events) != 0 {
			t.Error("removal overtook a delayed start")
		}
		closed := make(chan error, 1)
		go func() { closed <- s.ServiceShutdown() }()
		synctest.Wait()
		if len(closed) > 0 {
			t.Error("shutdown skipped pending notifications")
		}
		close(release)
		<-detected
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		close(events)
		var received []string
		for e := range events {
			received = append(received, e)
		}
		want := []string{"started", string(history.KindRemoved), "stopped " + g.ID}
		if !slices.Equal(received, want) {
			t.Fatalf("callback order %v, want %v", received, want)
		}
	})
}

func TestDetectionDoesNotStopARemovedSessionTwice(t *testing.T) {
	s, ext := syncFixture(t)
	g := s.GetGames()[0]
	s.running[g.ID] = &session{external: true, startedAt: time.Now().Add(-time.Minute)}
	other, err := s.AddGame(t.Context(), tempGameExe(t), "Other")
	if err != nil {
		t.Fatal(err)
	}
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 408, Path: other.Executable, CreatedAt: time.Now()}}, true, nil
	}
	var stopped []string
	s.AddSessionWatcher(watchFuncs{
		start: func(Game) {
			n, err := s.RemoveExternal([]ExternalRef{{Provider: ext.Provider, AppID: ext.AppID}})
			if err != nil || n != 1 {
				t.Fatalf("removal=%d err=%v", n, err)
			}
		},
		stop: func(id string) { stopped = append(stopped, id) },
	})
	s.detectTick(t.Context())
	if !slices.Equal(stopped, []string{g.ID}) {
		t.Fatalf("stop notifications=%v", stopped)
	}
}

func TestDetectionSkipsResultsAfterShutdown(t *testing.T) {
	s, g, _ := profileGame(t)
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		if err := s.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		return []procs.Process{{PID: 308, Path: g.Executable, CreatedAt: time.Now()}}, true, nil
	}
	s.AddSessionWatcher(watchFuncs{start: func(Game) { t.Error("notified a session start after shutdown") }})
	s.detectTick(t.Context())
	if s.IsRunning(g.ID) {
		t.Error("recorded a session after shutdown")
	}
}

func TestProfileSwitchWaitsForPlayRecorder(t *testing.T) {
	s, game, _ := profileGame(t)
	captureLaunches(s)
	target := filepath.Join(t.TempDir(), "library.json")
	trySwitch := func() error { return s.UseProfile(target, func() error { return nil }) }
	recorded := make(chan error, 1)
	s.SetPlayRecorder(func(string, time.Time, time.Time) { recorded <- trySwitch() })
	if err := s.PlayGame(game.ID); err != nil {
		t.Fatal(err)
	}
	if err := trySwitch(); err == nil {
		t.Fatal("switched profiles during a game")
	}
	stopAndWait(t, s, game.ID)
	select {
	case err := <-recorded:
		if err == nil {
			t.Fatal("switched profiles before the final play record was saved")
		}
	default:
		t.Fatal("play record was lost")
	}
	if err := trySwitch(); err != nil {
		t.Fatal(err)
	}
}

func TestRunningVisibilityFollowsLocalAndSyncedChanges(t *testing.T) {
	s, g, _ := profileGame(t)
	SetCanonicalID(s, g.ID, "game")
	captureLaunches(s)
	var changes []bool
	var first time.Time
	s.AddSessionWatcher(watchFuncs{change: func(game Game, at time.Time) {
		if first.IsZero() {
			first = at
		}
		if game.ID != g.ID || at.IsZero() || !at.Equal(first) {
			t.Errorf("wrong session %q at %v", game.ID, at)
		}
		current, err := s.Find(g.ID)
		if err != nil || current.Hidden != game.Hidden {
			t.Errorf("uncommitted change: hidden=%v, err=%v", current.Hidden, err)
		}
		changes = append(changes, game.Hidden)
	}})
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	hidden, err := s.SetHidden(g.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	apply := func(hiddenFlag bool, offset time.Duration) error {
		at := hidden.HiddenAt.Add(offset)
		return s.ApplySync([]SyncGame{{CanonicalGameID: "game", Hidden: hiddenFlag, HiddenAt: &at}})
	}
	for _, d := range []time.Duration{time.Minute, 2 * time.Minute} {
		if err := apply(false, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := apply(true, 3*time.Minute); err != nil {
		t.Fatal(err)
	}
	stopAndWait(t, s, g.ID)
	if _, err := s.SetHidden(g.ID, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(changes, []bool{true, false, true}) {
		t.Fatalf("running visibility changes = %v, want hidden, visible, hidden", changes)
	}
}

func TestFailedVisibilitySaveDoesNotNotifySession(t *testing.T) {
	s, g, _ := profileGame(t)
	SetCanonicalID(s, g.ID, "game")
	captureLaunches(s)
	s.AddSessionWatcher(watchFuncs{change: func(Game, time.Time) { t.Error("notified on failed save") }})
	if err := s.PlayGame(g.ID); err != nil {
		t.Fatal(err)
	}
	blockPersist(t, s)
	if _, err := s.SetHidden(g.ID, true); err == nil {
		t.Error("local save succeeded")
	}
	at := time.Now()
	if err := s.ApplySync([]SyncGame{{CanonicalGameID: "game", Hidden: true, HiddenAt: &at}}); err == nil {
		t.Error("sync save succeeded")
	}
	stopAndWait(t, s, g.ID)
}
