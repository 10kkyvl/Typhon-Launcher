package library

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"typhon/internal/procs"
)

type detectFixture struct {
	s     *Service
	game  Game
	dir   string
	exe   string
	clock *regClock
	base  time.Time
}

func newDetectFixture(t *testing.T) *detectFixture {
	t.Helper()
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))
	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Detected"})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 10, 2, 20, 0, 0, 0, time.UTC)
	clock := newRegClock(base)
	s.now = clock.now
	s.watchInterval = time.Second
	return &detectFixture{s: s, game: game, dir: dir, exe: exe, clock: clock, base: base}
}

func (f *detectFixture) scanReturns(list []procs.Process, complete bool) {
	f.s.scan = func(context.Context) ([]procs.Process, bool, error) { return list, complete, nil }
}

func (f *detectFixture) session(t *testing.T) *session {
	t.Helper()
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	return f.s.running[f.game.ID]
}

func TestDetectedSessionRecordsExactPlaytime(t *testing.T) {
	f := newDetectFixture(t)
	created := f.base.Add(-60 * time.Second)
	f.scanReturns([]procs.Process{{PID: 4001, Path: f.exe, CreatedAt: created}}, true)

	var mu sync.Mutex
	type play struct {
		id         string
		start, end time.Time
	}
	var plays []play
	var seconds []int64
	f.s.SetPlayRecorder(func(id string, startedAt, endedAt time.Time) {
		mu.Lock()
		defer mu.Unlock()
		plays = append(plays, play{id, startedAt, endedAt})
	})
	f.s.SetOnSessionEnded(func(_ string, sec int64) {
		mu.Lock()
		defer mu.Unlock()
		seconds = append(seconds, sec)
	})
	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	f.s.AddSessionWatcher(watcher)

	f.s.detectTick(context.Background())
	if !f.s.IsRunning(f.game.ID) {
		t.Fatal("session not opened for the running game")
	}
	select {
	case <-watcher.started:
	default:
		t.Fatal("watcher did not see the detected start")
	}

	f.clock.set(f.base.Add(30 * time.Second))
	f.scanReturns(nil, true)
	f.s.detectTick(context.Background())
	waitSessionEnd(t, f.s, watcher)

	got, err := f.s.Find(f.game.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlaytimeSeconds != 90 {
		t.Fatalf("PlaytimeSeconds = %d, want 90 (60s before detection + 30s after)", got.PlaytimeSeconds)
	}
	if got.LastPlayed == nil || !got.LastPlayed.Equal(f.base.Add(30*time.Second)) {
		t.Fatalf("LastPlayed = %v, want %v", got.LastPlayed, f.base.Add(30*time.Second))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(plays) != 1 || plays[0].id != f.game.ID || !plays[0].start.Equal(created) || !plays[0].end.Equal(f.base.Add(30*time.Second)) {
		t.Fatalf("play log = %+v, want one record from the process start to the close", plays)
	}
	if len(seconds) != 1 || seconds[0] != 90 {
		t.Fatalf("session-ended callback seconds = %v, want [90]", seconds)
	}
}

func TestDetectIgnoresGamesItCannotLocate(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))
	stranger := filepath.Join(root, "Elsewhere", "other.exe")

	tests := []struct {
		name        string
		game        Game
		procPath    string
		wantSession bool
	}{
		{"installed game is matched", Game{ID: "g", Title: "G", Executable: exe, InstallDir: dir}, exe, true},
		{"uninstalled game is skipped", Game{ID: "g", Title: "G", Executable: exe, InstallDir: dir, Uninstalled: true}, exe, false},
		{"game without a location is skipped", Game{ID: "g", Title: "G"}, stranger, false},
		{"game without a location is not everything", Game{ID: "g", Title: "G"}, exe, false},
		{"directory-only game is matched by directory", Game{ID: "g", Title: "G", InstallDir: dir}, filepath.Join(dir, "bin", "run.exe"), true},
		{"executable-only game is matched by executable", Game{ID: "g", Title: "G", Executable: exe}, exe, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := seedGames(t, filepath.Join(t.TempDir(), "library.json"), []Game{tc.game})
			s.scan = func(context.Context) ([]procs.Process, bool, error) {
				return []procs.Process{{PID: 55, Path: tc.procPath, CreatedAt: time.Now().Add(-time.Minute)}}, true, nil
			}
			watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
			s.AddSessionWatcher(watcher)

			s.detectTick(context.Background())

			s.mu.Lock()
			opened := len(s.running)
			s.mu.Unlock()
			if (opened == 1) != tc.wantSession {
				t.Fatalf("sessions opened = %d, want session = %v", opened, tc.wantSession)
			}
			select {
			case <-watcher.started:
				if !tc.wantSession {
					t.Fatal("SessionStarted fired for a game that must not match")
				}
			default:
				if tc.wantSession {
					t.Fatal("SessionStarted did not fire for a matching game")
				}
			}
		})
	}
}

func TestDetectLeavesAGameThatIsStillStartingToPlayGame(t *testing.T) {
	f := newDetectFixture(t)
	f.scanReturns([]procs.Process{{PID: 4002, Path: f.exe, CreatedAt: f.base}}, true)
	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	f.s.AddSessionWatcher(watcher)

	f.s.mu.Lock()
	f.s.starting = map[string]context.CancelFunc{f.game.ID: func() {}}
	f.s.mu.Unlock()

	f.s.detectTick(context.Background())

	f.s.mu.Lock()
	opened := len(f.s.running)
	f.s.mu.Unlock()
	if opened != 0 {
		t.Fatalf("detection opened %d session(s) for a game PlayGame is still starting, giving it two owners", opened)
	}
	select {
	case g := <-watcher.started:
		t.Fatalf("SessionStarted for a game that is still starting: %+v", g)
	default:
	}
}

func TestDetectAdoptsProcessStartTimeOfALaunchedSession(t *testing.T) {
	f := newDetectFixture(t)
	proc := newRegProcess(4003)
	f.s.start = func(context.Context, launch) (gameProcess, error) { return proc, nil }
	watcher := recordingWatcher{started: make(chan Game, 2), stopped: make(chan string, 1)}
	f.s.AddSessionWatcher(watcher)

	if err := f.s.PlayGame(f.game.ID); err != nil {
		t.Fatal(err)
	}
	if sess := f.session(t); sess == nil || !sess.createdAt.IsZero() || sess.external {
		t.Fatalf("setup: launched session = %+v, want one without a known process start time", sess)
	}

	created := f.base.Add(-2 * time.Second)
	f.clock.set(f.base.Add(5 * time.Second))
	f.scanReturns([]procs.Process{{PID: 4003, Path: f.exe, CreatedAt: created}}, true)
	f.s.detectTick(context.Background())

	sess := f.session(t)
	if sess == nil {
		t.Fatal("launched session disappeared while its process is still listed")
	}
	if !sess.createdAt.Equal(created) {
		t.Fatalf("createdAt = %v, want the process start time %v, which stop uses to verify the pid", sess.createdAt, created)
	}
	if !sess.lastSeen.Equal(f.base.Add(5 * time.Second)) {
		t.Fatalf("lastSeen = %v, want the heartbeat of this tick", sess.lastSeen)
	}
	if sess.external {
		t.Fatal("detection turned a launched session into an external one")
	}
	if len(watcher.started) != 1 {
		t.Fatalf("SessionStarted fired %d times, want once: detection must not announce a launched game again", len(watcher.started))
	}

	proc.exitNow()
	f.s.sessionWG.Wait()
}

func TestDetectUnknownProcessStartCountsFromDetection(t *testing.T) {
	f := newDetectFixture(t)
	f.clock.set(f.base.Add(10 * time.Second))
	f.scanReturns([]procs.Process{{PID: 4004, Path: f.exe, CreatedAtUnknown: true}}, true)

	f.s.detectTick(context.Background())

	sess := f.session(t)
	if sess == nil {
		t.Fatal("session not opened")
	}
	if !sess.startedAt.Equal(f.base.Add(10 * time.Second)) {
		t.Fatalf("startedAt = %v, want the moment of detection %v", sess.startedAt, f.base.Add(10*time.Second))
	}
}

func TestDetectShortFolderHelperDoesNotRecordPlay(t *testing.T) {
	f := newDetectFixture(t)
	w := recordingWatcher{started: make(chan Game, 2), stopped: make(chan string, 2)}
	f.s.AddSessionWatcher(w)
	helper := procs.Process{PID: 4101, Path: filepath.Join(f.dir, "support.exe"), CreatedAt: f.base}
	f.scanReturns([]procs.Process{helper}, true)
	f.s.detectTick(t.Context())
	f.clock.set(f.base.Add(1900 * time.Millisecond))
	f.s.detectTick(t.Context())
	if f.s.IsRunning(f.game.ID) {
		t.Error("a brief directory match advertised the game")
	}
	f.scanReturns(nil, true)
	f.clock.set(f.base.Add(2 * time.Second))
	f.s.detectTick(t.Context())
	got := f.s.GetGames()[0]
	if len(w.started) != 0 || len(w.stopped) != 0 || got.LastPlayed != nil || got.PlaytimeSeconds != 0 {
		t.Fatalf("helper changed play history: starts=%d stops=%d last=%v seconds=%d", len(w.started), len(w.stopped), got.LastPlayed, got.PlaytimeSeconds)
	}
}

func TestDetectUsesEstablishedGameEvenWhenANewHelperIsListedFirst(t *testing.T) {
	f := newDetectFixture(t)
	born := f.base.Add(-12 * time.Second)
	f.scanReturns([]procs.Process{
		{PID: 4201, Path: filepath.Join(f.dir, "helper.exe"), CreatedAt: f.base},
		{PID: 4202, Path: filepath.Join(f.dir, "bin", "play.exe"), CreatedAt: born},
	}, true)
	f.s.detectTick(t.Context())
	if got := f.session(t); got == nil || got.pid != 4202 || !got.startedAt.Equal(born) {
		t.Fatalf("running game obscured by new helper: %+v", got)
	}
}

func TestDetectDoesNotConfirmAReusedPIDDuringASlowScan(t *testing.T) {
	f := newDetectFixture(t)
	p := procs.Process{PID: 4203, Path: filepath.Join(f.dir, "child.exe"), CreatedAt: f.base}
	f.s.scan = func(context.Context) ([]procs.Process, bool, error) {
		f.clock.set(f.clock.now().Add(4 * time.Second))
		return []procs.Process{p}, true, nil
	}
	f.s.detectTick(t.Context())
	if f.s.IsRunning(f.game.ID) {
		t.Fatal("the scan duration counted as process age")
	}
	f.clock.set(f.clock.now().Add(3 * time.Second))
	p.CreatedAt = f.clock.now()
	f.s.detectTick(t.Context())
	if f.s.IsRunning(f.game.ID) {
		t.Fatal("recycled PID inherited the previous process start")
	}
}

func TestDetectFolderRequiresTheSameProcessAndPreservesStart(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		f := newDetectFixture(t)
		path := filepath.Join(f.dir, "bin", "play.exe")
		tick := func(seconds int, pid uint32, path string, created int) {
			t.Helper()
			f.clock.set(f.base.Add(time.Duration(seconds) * time.Second))
			p := procs.Process{PID: pid, Path: path, CreatedAtUnknown: unknown}
			if !unknown {
				p.CreatedAt = f.base.Add(time.Duration(created) * time.Second)
			}
			f.scanReturns([]procs.Process{p}, true)
			f.s.detectTick(t.Context())
		}
		tick(0, 4102, path, 0)
		tick(1, 4103, path, 1)
		tick(2, 4103, filepath.Join(f.dir, "setup.exe"), 2)
		f.scanReturns(nil, true)
		f.s.detectTick(t.Context())
		tick(3, 4103, path, 3)
		tick(4, 4103, path, 3)
		if f.s.IsRunning(f.game.ID) {
			t.Fatalf("borrowed another process's age, unknown=%t", unknown)
		}
		tick(5, 4103, path, 3)
		sess := f.session(t)
		if sess == nil || !sess.startedAt.Equal(f.base.Add(3*time.Second)) || sess.pid != 4103 || sess.createdAt.IsZero() != unknown {
			t.Fatalf("confirmed start, unknown=%t, got %+v", unknown, sess)
		}
	}
}

func TestDetectPrefersExactExeToFolderAndKeepsHandoff(t *testing.T) {
	f := newDetectFixture(t)
	w := recordingWatcher{started: make(chan Game, 3), stopped: make(chan string, 3)}
	f.s.AddSessionWatcher(w)
	other := procs.Process{PID: 4104, Path: filepath.Join(f.dir, "helper.exe"), CreatedAt: f.base.Add(-time.Minute)}
	selected := procs.Process{PID: 4105, Path: f.exe, CreatedAt: f.base}
	f.scanReturns([]procs.Process{other, selected}, true)
	f.s.detectTick(t.Context())
	first := f.session(t)
	if first == nil || first.pid != selected.PID || !first.startedAt.Equal(f.base) {
		t.Fatalf("wanted immediate exact match, got %+v", first)
	}
	f.clock.set(f.base.Add(time.Second))
	child := procs.Process{PID: 4106, Path: filepath.Join(f.dir, "bin", "actual.exe"), CreatedAt: f.clock.now()}
	f.scanReturns([]procs.Process{child}, true)
	f.s.detectTick(t.Context())
	if live := f.session(t); live != first || live.gamePID != child.PID || len(w.started) != 1 || len(w.stopped) != 0 {
		t.Fatalf("handoff split the session: %+v", live)
	}
	f.clock.set(f.base.Add(5 * time.Second))
	f.scanReturns(nil, true)
	f.s.detectTick(t.Context())
	if len(w.stopped) != 1 || f.s.GetGames()[0].PlaytimeSeconds != 5 {
		t.Fatal("handoff counted more than the game")
	}
}

func TestDetectDirectLaunchDuringFolderCheckKeepsCrashAndRetry(t *testing.T) {
	f := newDetectFixture(t)
	f.s.watching = true
	f.scanReturns([]procs.Process{{PID: 4107, Path: filepath.Join(f.dir, "helper.exe"), CreatedAt: f.base}}, true)
	f.s.detectTick(t.Context())
	crashed := make(chan CrashEvent, 2)
	f.s.crash.emit = func(ev CrashEvent) { crashed <- ev }
	f.scanReturns(nil, true)
	for attempt := range 2 {
		p := &exitProcess{id: 4110 + attempt, exit: make(chan struct{})}
		if attempt == 0 {
			p.err = codeError(0xC0000135)
		}
		f.s.start = func(context.Context, launch) (gameProcess, error) { return p, nil }
		if err := f.s.PlayGame(f.game.ID); err != nil {
			t.Fatal(err)
		}
		if !f.s.IsRunning(f.game.ID) {
			t.Error("direct launch delayed")
		}
		f.clock.set(f.clock.now().Add(time.Second))
		close(p.exit)
		f.s.sessionWG.Wait()
		f.s.detectTick(t.Context())
		f.s.wg.Wait()
		if f.s.IsRunning(f.game.ID) {
			t.Fatal("session did not close")
		}
	}
	if len(crashed) != 1 {
		t.Fatalf("crash events = %d", len(crashed))
	}
	if ev := <-crashed; ev.ReasonCode != "dll_not_found" || !ev.ExitKnown || ev.GameID != f.game.ID {
		t.Fatalf("reason = %+v", ev)
	}
}
