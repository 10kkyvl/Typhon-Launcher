package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"typhon/internal/procs"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func mustDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustExe(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDetectOpensSessionForProcessInsideInstallDir(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Foo"})
	if err != nil {
		t.Fatal(err)
	}

	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	s.AddSessionWatcher(watcher)

	created := time.Now().Add(-5 * time.Minute)
	procPath := filepath.Join(dir, "bin", "launcher.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 111, Path: procPath, CreatedAt: created}}, true, nil
	}

	s.detectTick(context.Background())

	if !s.IsRunning(game.ID) {
		t.Fatal("session not opened for process inside InstallDir")
	}
	select {
	case started := <-watcher.started:
		if started.ID != game.ID {
			t.Fatalf("started = %+v, want id %s", started, game.ID)
		}
	default:
		t.Fatal("watcher did not observe SessionStarted")
	}

	s.mu.Lock()
	sess := s.running[game.ID]
	s.mu.Unlock()
	if sess == nil {
		t.Fatal("session missing from running map")
	}
	if !sess.startedAt.Equal(created) {
		t.Fatalf("startedAt = %v, want process CreatedAt %v", sess.startedAt, created)
	}
	if !sess.external {
		t.Fatal("session opened by detection should be marked external")
	}
}

func TestDetectComponentWisePathMismatch(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Foo"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Foo"})
	if err != nil {
		t.Fatal(err)
	}

	procPath := filepath.Join(root, "Foo2", "game.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 222, Path: procPath, CreatedAt: time.Now()}}, true, nil
	}

	s.detectTick(context.Background())

	if s.IsRunning(game.ID) {
		t.Fatal("process in C:\\...\\Foo2 matched InstallDir C:\\...\\Foo")
	}
}

func TestDetectCaseInsensitivePathMatch(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Case"})
	if err != nil {
		t.Fatal(err)
	}

	procPath := strings.ToUpper(filepath.Join(dir, "game.exe"))
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 333, Path: procPath, CreatedAt: time.Now()}}, true, nil
	}

	s.detectTick(context.Background())

	if !s.IsRunning(game.ID) {
		t.Fatal("case-insensitive path match did not open a session")
	}
}

func TestDetectLongestInstallDirWins(t *testing.T) {
	root := t.TempDir()
	outerDir := mustDir(t, root)
	outerExe := mustExe(t, filepath.Join(root, "outer.exe"))
	innerDir := mustDir(t, filepath.Join(root, "Inner"))
	innerExe := mustExe(t, filepath.Join(innerDir, "inner.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	outer, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: outerExe, InstallDir: outerDir, Title: "Outer"})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: innerExe, InstallDir: innerDir, Title: "Inner"})
	if err != nil {
		t.Fatal(err)
	}

	procPath := filepath.Join(innerDir, "game.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 444, Path: procPath, CreatedAt: time.Now().Add(-time.Minute)}}, true, nil
	}

	s.detectTick(context.Background())

	if !s.IsRunning(inner.ID) {
		t.Fatal("longest matching InstallDir (Inner) did not win")
	}
	if s.IsRunning(outer.ID) {
		t.Fatal("shorter InstallDir (root) incorrectly matched")
	}
}

func TestDetectPathUnknownProcessIgnored(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Unknown"})
	if err != nil {
		t.Fatal(err)
	}

	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 555, PathUnknown: true, CreatedAt: time.Now()}}, true, nil
	}

	s.detectTick(context.Background())

	if s.IsRunning(game.ID) {
		t.Fatal("process with PathUnknown opened a session by filename match")
	}
}

func TestDetectUninstallerExcluded(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Uninstaller"})
	if err != nil {
		t.Fatal(err)
	}

	procPath := filepath.Join(dir, "unins000.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 666, Path: procPath, CreatedAt: time.Now()}}, true, nil
	}

	s.detectTick(context.Background())

	if s.IsRunning(game.ID) {
		t.Fatal("unins000.exe inside InstallDir opened a session")
	}
}

func TestDetectScanErrorLeavesRunningUntouched(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	running, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Running"})
	if err != nil {
		t.Fatal(err)
	}
	otherDir := mustDir(t, filepath.Join(root, "Other"))
	otherExe := mustExe(t, filepath.Join(otherDir, "other.exe"))
	notRunning, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: otherExe, InstallDir: otherDir, Title: "NotRunning"})
	if err != nil {
		t.Fatal(err)
	}

	procPath := filepath.Join(dir, "game.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 777, Path: procPath, CreatedAt: time.Now()}}, true, nil
	}
	s.detectTick(context.Background())
	if !s.IsRunning(running.ID) {
		t.Fatal("setup: session was not opened before the error scan")
	}

	scanErr := errors.New("enumerate failed")
	s.scan = func(context.Context) ([]procs.Process, bool, error) { return nil, false, scanErr }

	s.detectTick(context.Background())

	if !s.IsRunning(running.ID) {
		t.Fatal("scan error closed an already-open session")
	}
	if s.IsRunning(notRunning.ID) {
		t.Fatal("scan error opened a session that was never observed")
	}
}

// TestDetectSessionClosesImmediatelyOnReliableScan replaces what used to be
// TestDetectSessionClosesAfterGracePeriodNotBefore. That test locked in a
// 2*watchInterval grace period even for a scan that came back clean (no
// error, pid genuinely absent) — but the stronger check right above the
// grace period in detectTick already proves the pid is alive whenever it is
// merely unverifiable by path (permission failure, anti-cheat), so the
// grace period only ever needed to cover the case where the scan itself
// could not be trusted. A scan that completed normally and simply does not
// list the pid anymore is a reliable "the process exited": closing must not
// wait for a second grace-period check that adds nothing here.
func TestDetectSessionClosesImmediatelyOnReliableScan(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Grace"})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := base
	s.now = func() time.Time { return clock }
	s.watchInterval = time.Second

	procPath := filepath.Join(dir, "game.exe")
	created := base.Add(-time.Minute)
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 888, Path: procPath, CreatedAt: created}}, true, nil
	}
	s.detectTick(context.Background())
	if !s.IsRunning(game.ID) {
		t.Fatal("setup: session did not open")
	}

	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	s.AddSessionWatcher(watcher)

	// The process is gone and the scan is a reliable (complete) answer:
	// a single tick, barely past the previous one, must close the session.
	s.scan = func(context.Context) ([]procs.Process, bool, error) { return nil, true, nil }
	clock = base.Add(100 * time.Millisecond)
	s.detectTick(context.Background())
	if s.IsRunning(game.ID) {
		t.Fatal("session still running one tick after a reliable scan stopped reporting its pid")
	}
	select {
	case stopped := <-watcher.stopped:
		if stopped != game.ID {
			t.Fatalf("stopped id = %q, want %q", stopped, game.ID)
		}
	default:
		t.Fatal("watcher did not observe SessionStopped")
	}

	reloaded, err := NewServiceAt(filepath.Join(root, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	games := reloaded.GetInstalledGames()
	if len(games) != 1 || games[0].PlaytimeSeconds <= 0 {
		t.Fatalf("detected session close did not persist playtime: %+v", games)
	}
	if err := reloaded.ServiceShutdown(); err != nil {
		t.Fatalf("reloaded ServiceShutdown: %v", err)
	}
}

// TestDetectSessionCloseDelayedWhenScanIncomplete covers the case the grace
// period actually protects: the enumeration itself did not produce a
// trustworthy full answer (interrupted mid-walk, say), so the pid's absence
// from what it did return is not proof the process exited.
func TestDetectSessionCloseDelayedWhenScanIncomplete(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Incomplete"})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := base
	s.now = func() time.Time { return clock }
	s.watchInterval = time.Second

	procPath := filepath.Join(dir, "game.exe")
	created := base.Add(-time.Minute)
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 890, Path: procPath, CreatedAt: created}}, true, nil
	}
	s.detectTick(context.Background())
	if !s.IsRunning(game.ID) {
		t.Fatal("setup: session did not open")
	}

	// The pid stops appearing, but the scan reports itself as incomplete:
	// this must not be read as proof the process exited.
	s.scan = func(context.Context) ([]procs.Process, bool, error) { return nil, false, nil }

	clock = base.Add(1500 * time.Millisecond)
	s.detectTick(context.Background())
	if !s.IsRunning(game.ID) {
		t.Fatal("session closed before 2*watchInterval elapsed on an incomplete scan")
	}

	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	s.AddSessionWatcher(watcher)

	clock = base.Add(2500 * time.Millisecond)
	s.detectTick(context.Background())
	if s.IsRunning(game.ID) {
		t.Fatal("session still running past the 2*watchInterval grace period on an incomplete scan")
	}
	select {
	case stopped := <-watcher.stopped:
		if stopped != game.ID {
			t.Fatalf("stopped id = %q, want %q", stopped, game.ID)
		}
	default:
		t.Fatal("watcher did not observe SessionStopped")
	}
}

func TestServiceStartupRunsImmediateScanBeforeFirstTick(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Immediate"})
	if err != nil {
		t.Fatal(err)
	}

	s.watchInterval = time.Hour
	procPath := filepath.Join(dir, "game.exe")
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 999, Path: procPath, CreatedAt: time.Now()}}, true, nil
	}
	// SessionStarted fires only after detectTick has already inserted the
	// session into s.running, so waiting on it (rather than on scan being
	// merely invoked) is race-free synchronization with the loop goroutine.
	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	s.AddSessionWatcher(watcher)

	if !procs.Supported() {
		t.Skip("procs enumeration unsupported on this platform, ServiceStartup does not start the loop")
	}

	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown: %v", err)
		}
	})

	select {
	case started := <-watcher.started:
		if started.ID != game.ID {
			t.Fatalf("started = %+v, want id %s", started, game.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ServiceStartup did not run an immediate scan before the first tick")
	}
	if !s.IsRunning(game.ID) {
		t.Fatal("immediate scan on startup did not open the already-running session")
	}
}

func TestDetectKeepsLaunchedSessionAliveWhilePathUnverifiable(t *testing.T) {
	root := t.TempDir()
	s := mustServiceAt(t, filepath.Join(root, "library.json"))

	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := base
	s.now = func() time.Time { return clock }
	s.watchInterval = time.Second

	exe, exitArgs := testExecutable(t)
	game, err := s.AddGame(t.Context(), exe, "Elevated")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.findLocked(game.ID).LaunchArgs = exitArgs
	// Simulate an active detector without running the real loop: this is
	// what makes the PlayGame goroutine defer closing to detectTick instead
	// of closing the session itself the instant the child process exits.
	s.watching = true
	s.mu.Unlock()

	if err := s.PlayGame(game.ID); err != nil {
		t.Fatal(err)
	}
	s.sessionWG.Wait()

	if !s.IsRunning(game.ID) {
		t.Fatal("session launched by PlayGame closed itself despite an active detector")
	}

	s.mu.Lock()
	pid := s.running[game.ID].pid
	s.mu.Unlock()
	if pid == 0 {
		t.Fatal("setup: launched session has no recorded pid")
	}

	// The OS can enumerate the pid but not its path or start time: this is
	// exactly what happens for an anti-cheat protected or elevated process
	// when the launcher itself is not elevated (procs_windows.go
	// inspectProcess sets both PathUnknown and CreatedAtUnknown when
	// OpenProcess fails). Path-based matching can never succeed for this
	// process, yet the game genuinely never stopped.
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: pid, PathUnknown: true, CreatedAtUnknown: true}}, true, nil
	}

	for i := 0; i < 5; i++ {
		clock = clock.Add(3 * time.Second) // well past 2*watchInterval each tick
		s.detectTick(context.Background())
		if !s.IsRunning(game.ID) {
			t.Fatalf("session closed on tick %d despite its pid still being present in the process table", i)
		}
	}

	// Once the OS genuinely stops reporting the pid, the session must still
	// close via the grace-period path.
	s.scan = func(context.Context) ([]procs.Process, bool, error) { return nil, true, nil }
	watcher := recordingWatcher{started: make(chan Game, 1), stopped: make(chan string, 1)}
	s.AddSessionWatcher(watcher)

	clock = clock.Add(3 * time.Second)
	s.detectTick(context.Background())
	if s.IsRunning(game.ID) {
		t.Fatal("session stayed running after its pid genuinely disappeared and the grace period elapsed")
	}
	select {
	case stopped := <-watcher.stopped:
		if stopped != game.ID {
			t.Fatalf("stopped id = %q, want %q", stopped, game.ID)
		}
	default:
		t.Fatal("watcher did not observe SessionStopped once the pid disappeared")
	}
}

func TestDetectRejectsHeartbeatWhenCreatedAtMismatches(t *testing.T) {
	root := t.TempDir()
	dir := mustDir(t, filepath.Join(root, "Game"))
	exe := mustExe(t, filepath.Join(dir, "game.exe"))

	s := mustServiceAt(t, filepath.Join(root, "library.json"))
	game, err := s.RegisterInstalled(t.Context(), InstalledGame{Executable: exe, InstallDir: dir, Title: "Reused"})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := base
	s.now = func() time.Time { return clock }
	s.watchInterval = time.Second

	procPath := filepath.Join(dir, "game.exe")
	created := base.Add(-time.Minute)
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 1010, Path: procPath, CreatedAt: created}}, true, nil
	}
	s.detectTick(context.Background())
	if !s.IsRunning(game.ID) {
		t.Fatal("setup: session did not open")
	}

	// Same pid reappears with an unmatchable path (so it cannot heartbeat via
	// matches) and a different CreatedAt: the OS reused the pid for an
	// unrelated process, so the recorded session must not be kept alive by
	// raw pid presence alone. A confirmed mismatch on a reliable scan is
	// stronger proof the original process is gone than a mere absent pid —
	// there is nothing to wait for, so this closes on the very next tick,
	// not after a grace period.
	s.scan = func(context.Context) ([]procs.Process, bool, error) {
		return []procs.Process{{PID: 1010, PathUnknown: true, CreatedAt: created.Add(time.Hour)}}, true, nil
	}
	clock = clock.Add(100 * time.Millisecond)
	s.detectTick(context.Background())
	if s.IsRunning(game.ID) {
		t.Fatal("session kept alive by a pid whose recorded CreatedAt no longer matches (recycled pid)")
	}
}

func TestDetectRaceWithPlayGameAndGetRunningGames(t *testing.T) {
	root := t.TempDir()
	s := mustServiceAt(t, filepath.Join(root, "library.json"))

	s.scan = func(context.Context) ([]procs.Process, bool, error) { return nil, true, nil }
	s.watchInterval = 10 * time.Millisecond

	exe, exitArgs := testExecutable(t)
	game, err := s.AddGame(t.Context(), exe, "Race")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.findLocked(game.ID).LaunchArgs = exitArgs
	s.mu.Unlock()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				s.detectTick(context.Background())
			}
		}
	}()

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.GetRunningGames()
		}()
	}

	if err := s.PlayGame(game.ID); err != nil {
		t.Fatal(err)
	}
	s.sessionWG.Wait()

	close(stop)
	wg.Wait()
}

func TestMatchProcessesByCleanComponentAndCaseFold(t *testing.T) {
	targets := []matchTarget{
		{id: "outer", installDir: "Apps"},
		{id: "inner", installDir: "Apps/Bin/../KING/Σ"},
		{id: "duplicate", installDir: "Apps/KING/σ"},
		{id: "exact", executable: "Apps/king/σ/Sub/Play.exe"},
		{id: "later", executable: "apps/king/σ/sub/Play.exe"},
		{id: "local", installDir: "I"},
	}
	for _, c := range []struct{ path, want string }{
		{"apps/king/ς/sub/tmp/../play.exe", "exact"},
		{"apps/king/ς/sub/other.exe", "inner"},
		{"apps/King/Σ/sub/other.exe", "inner"},
		{"apps/King/Σ2/other.exe", "outer"},
		{"apps2/King/Σ/other.exe", ""},
		{"apps/king/ς/sub/UNINS042.exe", ""},
		{"ı/other.exe", ""},
		{"İ/other.exe", ""},
	} {
		t.Run(c.path, func(t *testing.T) {
			process := procs.Process{PID: 2, Path: filepath.FromSlash(c.path)}
			got := matchProcesses([]procs.Process{{PID: 1, Path: process.Path, PathUnknown: true}, process, {PID: 3, Path: process.Path}}, targets)
			if c.want == "" {
				if len(got) > 0 {
					t.Errorf("unexpected matches: %v", got)
				}
			} else if len(got) != 1 || got[c.want].PID != 2 {
				t.Errorf("matches = %v, want %s at pid 2", got, c.want)
			}
		})
	}
}

func BenchmarkMatchProcesses(b *testing.B) {
	for _, n := range []int{500, 2000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			games := make([]matchTarget, n)
			for i := range games {
				id := fmt.Sprintf("Game-%d", i)
				dir := filepath.Join("Apps", id)
				games[i] = matchTarget{id: id, installDir: dir, executable: filepath.Join(dir, "play.exe")}
			}
			processes := make([]procs.Process, 400)
			for i := range processes {
				processes[i] = procs.Process{PID: uint32(i + 1), Path: filepath.Join("Tools", fmt.Sprint(i), "run.exe")}
			}
			processes[0].Path = games[n-1].executable
			processes[1].Path = filepath.Join(games[n-2].installDir, "bin", "child.exe")
			b.ReportAllocs()
			for b.Loop() {
				if got := matchProcesses(processes, games); len(got) != 2 {
					b.Fatalf("got %d games", len(got))
				}
			}
		})
	}
}

func TestDetectorSlowsDownWhileIdleAndWakesForLaunch(t *testing.T) {
	if !procs.Supported() {
		t.Skip("platform has no process detector")
	}
	synctest.Test(t, func(t *testing.T) {
		s, item := syncFixture(t)
		item.Executable = mustExe(t, filepath.Join(item.InstallDir, "game.exe"))
		if _, err := s.ApplyExternal(t.Context(), []ExternalGame{item}); err != nil {
			t.Fatal(err)
		}
		game := s.GetGames()[0]
		var scans atomic.Int32
		var visible atomic.Bool
		s.scan = func(context.Context) ([]procs.Process, bool, error) {
			scans.Add(1)
			if !visible.Load() {
				return nil, true, nil
			}
			return []procs.Process{{PID: 12, Path: item.Executable, CreatedAt: time.Now()}}, true, nil
		}
		entered, release := make(chan struct{}), make(chan struct{})
		s.openURI = func(string) error {
			close(entered)
			<-release
			return nil
		}
		if err := s.startService(t.Context(), application.ServiceOptions{}); err != nil {
			t.Fatal(err)
		}
		check := func(after time.Duration, want int) {
			t.Helper()
			<-time.After(after)
			synctest.Wait()
			if got := int(scans.Load()); got != want {
				t.Errorf("after %s: %d scans, want %d", after, got, want)
			}
		}
		check(0, 1)
		check(2*time.Second, 1)
		check(time.Second, 2)
		done := make(chan error, 1)
		go func() { done <- s.PlayGame(game.ID) }()
		<-entered
		check(time.Second, 3)
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		visible.Store(true)
		check(time.Second, 4)
		if !s.IsRunning(game.ID) {
			t.Error("external launch went unnoticed")
		}
		visible.Store(false)
		check(time.Second, 5)
		if s.IsRunning(game.ID) {
			t.Error("external exit went unnoticed")
		}
		check(2*time.Second, 5)
		if err := s.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		check(4*time.Second, 5)
	})
}

func TestDetectorChecksUnconfirmedStoreProcessEverySecond(t *testing.T) {
	if !procs.Supported() {
		t.Skip("platform has no process detector")
	}
	synctest.Test(t, func(t *testing.T) {
		s, item := syncFixture(t)
		game := s.GetGames()[0]
		var visible atomic.Bool
		var scans atomic.Int32
		s.scan = func(context.Context) ([]procs.Process, bool, error) {
			scans.Add(1)
			if !visible.Load() {
				return nil, true, nil
			}
			return []procs.Process{{PID: 13, Path: filepath.Join(item.InstallDir, "game.exe"), CreatedAtUnknown: true}}, true, nil
		}
		s.openURI = func(string) error { visible.Store(true); return nil }
		if err := s.startService(t.Context(), application.ServiceOptions{}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := s.PlayGame(game.ID); err != nil {
			t.Fatal(err)
		}
		for tick := 1; tick <= 3; tick++ {
			<-time.After(time.Second)
			synctest.Wait()
			if got := s.IsRunning(game.ID); got != (tick == 3) || int(scans.Load()) != tick+1 {
				t.Errorf("tick %d scans=%d running=%t", tick, scans.Load(), got)
			}
		}
		visible.Store(false)
		<-time.After(time.Second)
		synctest.Wait()
		if s.IsRunning(game.ID) || s.GetGames()[0].PlaytimeSeconds != 3 {
			t.Error("time should count from first sight until disappearance")
		}
		if err := s.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
	})
}
