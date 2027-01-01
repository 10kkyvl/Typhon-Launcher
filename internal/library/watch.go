package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"typhon/internal/handoffgate"
	"typhon/internal/platform"
	"typhon/internal/procs"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Active games and launches need one-second checks. Between games, a scan
// every three seconds is enough to discover externally started processes.
const defaultWatchInterval = time.Second

// ServiceStartup starts the OS process detector that keeps a game's session
// alive as long as its process runs, independently of who launched it or
// whether the launcher was restarted in the meantime. On a platform where
// procs.List is not supported (invariant: no OS default on failure — here
// the honest answer is "detection unavailable", not "nobody is playing"),
// the detector simply never runs and watching stays false.
// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
//
// A successor built this service, and read its files, while the old launcher
// still ran and could still write them (a session ending, an install
// finishing). They are read again before anything can save over that write:
// by ReloadBeforeGateOpens, which runs before any held-back start, or, when
// nothing ran it, by this service's own held-back start. An ordinary start
// read them moments ago and does not.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	deferred := handoffgate.Armed()
	return handoffgate.Startup(ctx, "library", func() error {
		s.mu.Lock()
		reread := s.rereadBeforeGate
		s.mu.Unlock()
		if deferred && !reread {
			if err := s.reload(ctx, 1); err != nil {
				return err
			}
		}
		return s.startService(ctx, opts)
	})
}

// ReloadBeforeGateOpens reads the library's files again in a successor whose
// old launcher has exited, before the gate lets the held-back starts run: one
// of them (a move's recovery, an install finalized after a crash) may save
// the library the moment it is released, and must save what the old launcher
// left, not what this launcher read while the old one still ran. The
// service's own held-back start then does not read them a second time,
// whatever this returned. An error leaves every later save refused; the
// files are not touched.
//
// A failed read is tried again, up to reloadAttempts reads: on Windows another
// program may hold the file for a moment as the old launcher exits, and one
// refusal would cost the whole session its saves. Nothing is held back while
// it waits, so the retry races no save; the end of ctx stops the wait.
//
//wails:ignore
func (s *Service) ReloadBeforeGateOpens(ctx context.Context) error {
	s.mu.Lock()
	s.rereadBeforeGate = true
	s.mu.Unlock()
	return s.reload(ctx, reloadAttempts)
}

const (
	reloadAttempts   = 3
	reloadRetryDelay = 250 * time.Millisecond
)

// reload replaces what the constructor read with what the files hold now, by
// the constructor's own reading, in at most attempts reads. Files it cannot
// read leave the constructor's snapshot in place and every later save
// refused: the file on disk stays the only copy of the player's library, as
// when the constructor's read fails.
func (s *Service) reload(ctx context.Context, attempts int) error {
	fresh, err := NewServiceAt(s.path)
	first := err
	for read := 1; err != nil && read < attempts; read++ {
		if werr := waitBeforeReread(ctx); werr != nil {
			err = errors.Join(err, werr)
			break
		}
		fresh, err = NewServiceAt(s.path)
		if err == nil {
			slog.Warn("library: the files were read again after a failed read", "attempts", read+1, "error", first)
		}
	}
	if err != nil {
		s.mu.Lock()
		s.loadErr = err
		s.mu.Unlock()
		return fmt.Errorf("library: read the library again after the hand-over: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.games, s.archived = fresh.games, fresh.archived
	s.excluded, s.collections = fresh.excluded, fresh.collections
	s.savedNative, s.savedEmulated = fresh.savedNative, fresh.savedEmulated
	s.emitUpdated()
	platform.Emit(EventCollections, s.collectionsCopyLocked())
	return nil
}

func waitBeforeReread(ctx context.Context) error {
	timer := time.NewTimer(reloadRetryDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	if !procs.Supported() {
		s.mu.Lock()
		s.ctx = ctx
		s.mu.Unlock()
		s.startSteamSync(ctx)
		s.startShortcutRefresh(ctx)
		return nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.ctx = runCtx
	s.cancel = cancel
	s.watching = true
	s.wg.Add(1)
	s.mu.Unlock()

	go s.loop(runCtx)
	s.startSteamSync(runCtx)
	s.startShortcutRefresh(runCtx)
	return nil
}

func (s *Service) loop(ctx context.Context) {
	defer s.wg.Done()
	timer := time.NewTimer(0)
	defer timer.Stop()
	idle := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.watchWake:
			if idle {
				idle = false
				timer.Reset(s.watchInterval)
			}
		case <-timer.C:
			if ctx.Err() != nil {
				return
			}
			s.detectTick(ctx)
			s.mu.Lock()
			idle = len(s.running) == 0 && len(s.starting) == 0 && len(s.confirming) == 0
			s.mu.Unlock()
			delay := s.watchInterval
			if idle {
				delay *= 3
			}
			timer.Reset(delay)
		}
	}
}

// A folder alone also matches installers and helpers. Require two seconds
// of observation or three seconds of process age (Wine rounds down to whole
// seconds). An already running game can hand off to a child immediately.
const folderConfirmation = 2 * time.Second

type folderCandidate struct {
	proc      procs.Process
	firstSeen time.Time
}

type processMatch struct {
	procs.Process
	exact bool
}

func (p processMatch) hasStart() bool {
	return !p.CreatedAtUnknown && !p.CreatedAt.IsZero()
}

// A helper can be listed before the selected program. For two directory
// matches, keep a mature process ahead of one that just appeared.
func (p processMatch) preferredTo(old processMatch) bool {
	if old.exact || p.exact {
		return p.exact && !old.exact
	}
	return p.hasStart() && (!old.hasStart() || p.CreatedAt.Before(old.CreatedAt))
}

func (p processMatch) confirm(prev folderCandidate, scanAt, now time.Time) (time.Time, bool) {
	start := now
	known := p.hasStart() && !p.CreatedAt.After(now)
	if known {
		start = p.CreatedAt
	}
	if p.exact || known && scanAt.Sub(start) >= folderConfirmation+time.Second {
		return start, true
	}

	// Do not count a slow enumeration as time observed. For an unknown
	// creation time, credit play from first sight without inventing the
	// start time used to verify the PID before stopping a game.
	first := now
	old := prev.proc
	if old.PID == p.PID && old.Path == p.Path && old.CreatedAtUnknown == p.CreatedAtUnknown &&
		old.CreatedAt.Equal(p.CreatedAt) && !prev.firstSeen.IsZero() {
		first = prev.firstSeen
	}
	if scanAt.Sub(first) < folderConfirmation {
		return first, false
	}
	if !known {
		start = first
	}
	return start, true
}

type matchTarget struct {
	id         string
	installDir string
	executable string
}

// detectTick reconciles s.running against a fresh process snapshot. A scan
// error leaves s.running untouched: a failed enumeration is not evidence
// that nobody is playing, and treating it as an empty list would open or
// close sessions on bad information.
func (s *Service) detectTick(ctx context.Context) {
	// A game can launch during enumeration. Only a scan that started
	// after its registration can confirm that the process has gone.
	s.mu.Lock()
	active := maps.Clone(s.running)
	s.mu.Unlock()
	scanAt := s.now()
	list, complete, err := s.scan(ctx)
	if err != nil {
		slog.Warn("scan running processes", "error", err)
		return
	}

	s.mu.Lock()
	targets := make([]matchTarget, 0, len(s.games))
	for i := range s.games {
		g := &s.games[i]
		// An image is not a process and its folder is not the game's: a session
		// of an emulated game follows the pid of the emulator the launcher started.
		if g.Uninstalled || g.Emulation != nil {
			continue
		}
		if g.InstallDir == "" && g.Executable == "" {
			continue
		}
		targets = append(targets, matchTarget{id: g.ID, installDir: g.InstallDir, executable: g.Executable})
	}
	s.mu.Unlock()

	matches := matchProcesses(list, targets)
	byPID := make(map[uint32]procs.Process, len(list))
	for _, p := range list {
		byPID[p.PID] = p
	}
	now := s.now()

	type opened struct {
		id        string
		proc      procs.Process
		startedAt time.Time
	}
	var toOpen []opened
	var toClose []string

	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	var confirming map[string]folderCandidate
	for id, proc := range matches {
		if s.starting[id] != nil {
			continue
		}
		if sess, ok := s.running[id]; ok {
			if active[id] != sess {
				continue
			}
			sess.lastSeen = now
			if !proc.PathUnknown && proc.Path != "" {
				sess.exePath = proc.Path
				sess.gamePID = proc.PID
			}
			// Сессия, запущенная лаунчером, своего createdAt не знает:
			// без него сверка личности при переиспользовании pid
			// работать не может, поэтому он забирается с первого же
			// снимка, где этот pid виден.
			if sess.createdAt.IsZero() && sess.pid != 0 {
				if own, ok := byPID[sess.pid]; ok && !own.CreatedAtUnknown {
					sess.createdAt = own.CreatedAt
				}
			}
			continue
		}
		startedAt, confirmed := proc.confirm(s.confirming[id], scanAt, now)
		if !confirmed {
			if confirming == nil {
				confirming = make(map[string]folderCandidate)
			}
			confirming[id] = folderCandidate{proc: proc.Process, firstSeen: startedAt}
			continue
		}
		toOpen = append(toOpen, opened{id: id, proc: proc.Process, startedAt: startedAt})
	}
	s.confirming = confirming
	for id, sess := range active {
		if _, ok := matches[id]; ok || s.running[id] != sess {
			continue
		}
		// A session's own pid still being in the process table is evidence
		// the game is running even when its path can no longer be matched
		// this tick (permission failure, anti-cheat, elevation): PathUnknown
		// is not proof the game exited, only that we cannot re-verify it by
		// path right now. Without this, a session whose process never
		// becomes path-matchable would be closed by the grace period below
		// on every tick, discarding the exact cmd.Wait() signal that a
		// launcher-started session would otherwise still be waiting on.
		if proc, ok := byPID[sess.pid]; sess.pid != 0 && ok && sameProcessIdentity(sess, proc) {
			sess.lastSeen = now
			if sess.createdAt.IsZero() && !proc.CreatedAtUnknown {
				sess.createdAt = proc.CreatedAt
			}
			continue
		}
		// A complete scan is an authoritative answer: the session's pid is
		// definitely gone (absent, or confirmed replaced by a different
		// process above), so there is nothing to wait for. The grace period
		// exists only for the case the scan itself did not produce a
		// trustworthy full answer — an interrupted enumeration whose
		// silence about this pid proves nothing.
		if complete {
			toClose = append(toClose, id)
			continue
		}
		if now.Sub(sess.lastSeen) > 2*s.watchInterval {
			toClose = append(toClose, id)
		}
	}

	var startedGames []Game
	for _, o := range toOpen {
		game := s.findLocked(o.id)
		if game == nil {
			continue
		}
		exePath := ""
		if !o.proc.PathUnknown {
			exePath = o.proc.Path
		}
		s.running[o.id] = &session{
			exePath:   exePath,
			gamePID:   o.proc.PID,
			pid:       o.proc.PID,
			createdAt: o.proc.CreatedAt,
			startedAt: o.startedAt,
			lastSeen:  now,
			external:  true,
		}
		startedGames = append(startedGames, *game)
	}
	deferred := toClose[:0]
	for _, id := range toClose {
		// Лаунчер сам запускал процесс: код выхода придёт из wait() через
		// миллисекунды после его смерти, и закрытие без него потеряло бы вылет.
		if sess := s.running[id]; sess.process != nil && sess.releaseScan == nil && sess.exit == nil && !sess.closeDeferred {
			sess.closeDeferred = true
			continue
		}
		deferred = append(deferred, id)
	}
	toClose = deferred
	closing := make(map[string]*session, len(toClose))
	for _, id := range toClose {
		closing[id] = s.running[id]
	}
	for _, game := range startedGames {
		s.queueStartedLocked(game)
		platform.Emit(EventGameStarted, SessionEvent{GameID: game.ID})
	}
	s.unlockAndNotify()
	for _, game := range startedGames {
		slog.Info("game session detected", "id", game.ID, "title", game.Title)
	}
	for _, id := range toClose {
		// A start subscriber may have removed or replaced another session.
		s.mu.Lock()
		if expected := closing[id]; s.running[id] == expected {
			s.finishSessionLocked(ctx, id, expected.startedAt)
		}
		s.unlockAndNotify()
	}
}

// sameProcessIdentity reports whether proc is plausibly still the process a
// session recorded. A known creation time on both sides must agree, guarding
// against a recycled pid being mistaken for the original process; when
// either side's creation time is unknown (freshly launched session that
// hasn't observed its own createdAt yet, or a proc whose CreatedAtUnknown is
// set), the pid's mere presence is the only signal available and is treated
// as identity holding.
func sameProcessIdentity(sess *session, proc procs.Process) bool {
	if sess.createdAt.IsZero() || proc.CreatedAtUnknown {
		return true
	}
	return proc.CreatedAt.Equal(sess.createdAt)
}

func matchProcesses(list []procs.Process, targets []matchTarget) map[string]processMatch {
	matches := make(map[string]processMatch)
	var index matchIndex
	for _, p := range list {
		// По имени файла сопоставлять нельзя (Game.exe есть у сотни игр);
		// процесс с неизвестным путём просто не открывает сессию, но это
		// не значит, что игра не запущена — см. порог закрытия в detectTick.
		if p.PathUnknown {
			continue
		}
		if isUninstallerPath(p.Path) {
			continue
		}
		if index.executables == nil {
			index = indexTargets(targets)
		}
		id, exact := index.best(p.Path)
		if id == "" {
			continue
		}
		next := processMatch{Process: p, exact: exact}
		if old, ok := matches[id]; !ok || next.preferredTo(old) {
			matches[id] = next
		}
	}
	return matches
}

type matchIndex struct {
	executables map[string]string
	directories map[string]string
}

func indexTargets(targets []matchTarget) matchIndex {
	index := matchIndex{
		executables: make(map[string]string, len(targets)),
		directories: make(map[string]string, len(targets)),
	}
	// First game wins when two cards share a target.
	add := func(m map[string]string, path, id string) {
		if path != "" {
			key := matchPathKey(path)
			if _, present := m[key]; !present {
				m[key] = id
			}
		}
	}
	for _, target := range targets {
		add(index.executables, target.executable, target.id)
		add(index.directories, target.installDir, target.id)
	}
	return index
}

func (index matchIndex) best(path string) (string, bool) {
	key := matchPathKey(path)
	if id, found := index.executables[key]; found {
		return id, true
	}
	// Look up complete path components, from deepest directory to shallowest.
	for {
		if id, found := index.directories[key]; found {
			return id, false
		}
		sep := strings.LastIndexByte(key, filepath.Separator)
		if sep <= 0 {
			return "", false
		}
		key = key[:sep]
	}
}

// Use the smallest rune in each EqualFold class. Lowercasing alone loses
// final sigma and conflates dotted I. Fold before slicing at separators since
// equal names can have different byte lengths (e.g. K and K).
func matchPathKey(path string) string {
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII {
			if r >= 'a' && r <= 'z' {
				return r - 'a' + 'A'
			}
			return r
		}
		key := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			key = min(key, next)
		}
		return key
	}, filepath.Clean(path))
}

// isUninstallerPath excludes Inno Setup's unins*.exe and msiexec.exe: both
// run from inside a game's own install directory while the game is being
// removed, and without this exclusion an uninstall in progress would look
// exactly like the game itself running.
func isUninstallerPath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if base == "msiexec.exe" {
		return true
	}
	return strings.HasPrefix(base, "unins") && strings.HasSuffix(base, ".exe")
}
