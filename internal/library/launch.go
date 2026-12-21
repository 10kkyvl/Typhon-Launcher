package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"typhon/internal/platform"
	"typhon/internal/redact"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

func (s *Service) PlayGame(id string) error {
	return s.play(id, "", false)
}

func (s *Service) PlayGameProfile(id, profileID string) error {
	return s.play(id, profileID, true)
}

func (s *Service) play(id, profileID string, explicit bool) error {
	// Startup recovery can change the profile and files before launch hooks
	// run. Ask outside the library lock: recovery writes back to the card.
	s.mu.Lock()
	pending := s.recoveryPending
	s.mu.Unlock()
	if pending != nil && pending(id) {
		return errLaunchUpdating
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return errSessionNotRunning
	}
	if err := s.reservedLocked(id); err != nil {
		return err
	}
	if s.updating[id] > 0 {
		return errLaunchUpdating
	}
	if _, ok := s.running[id]; ok || s.starting[id] != nil {
		return uierr.New("library.already_running", "игра уже запущена")
	}
	game := s.findLocked(id)
	if game == nil {
		return uierr.New("library.game_not_found", "игра не найдена")
	}
	if game.Uninstalled {
		return uierr.New("library.not_installed", "игра не установлена")
	}
	if game.External != nil && game.External.LaunchURI != "" {
		return s.playExternalLocked(game)
	}
	chosen, err := chooseProfile(game, profileID, explicit)
	if err != nil && !explicit && game.LastProfile != "" {
		chosen, err = s.fallbackProfileLocked(game, err)
	}
	if err != nil {
		return err
	}
	if chosen.executable == "" {
		return errExecutableMissing
	}
	if _, err := os.Stat(chosen.executable); err != nil {
		return errExecutableMissing
	}

	workDir, err := filepath.Abs(filepath.Dir(chosen.executable))
	if err != nil {
		return fmt.Errorf("рабочая папка игры: %w", err)
	}
	if err := s.rememberProfileLocked(game, chosen.id); err != nil {
		return err
	}
	copyGame := *game
	game = &copyGame
	game.Executable = chosen.executable
	req := launch{
		installDir: game.InstallDir,
		executable: chosen.executable,
		args:       chosen.args,
		workDir:    workDir,
		shared:     game.UsesSharedBottle(),
		elevated:   chosen.admin,
	}
	resolveEmulator, emulatorHome, biosEnv, copies, installPackage := s.emulator, s.emulatorHome, s.biosEnv, s.emulatorCopies, s.installPackage
	ctx := s.ctx
	// Constructors are also used without startup by synchronous callers.
	// A missing context must not start platform work.
	if ctx == nil {
		return errSessionCannotConfirm
	}
	ctx, cancel := context.WithCancel(ctx)
	if s.starting == nil {
		s.starting = map[string]context.CancelFunc{}
	}
	s.starting[id] = cancel
	s.wg.Add(1)
	defer s.wg.Done()
	started := false
	defer func() {
		delete(s.starting, id)
		if !started {
			cancel()
		}
	}()
	s.mu.Unlock()
	if game.Emulation != nil {
		if err := emulatedLaunch(ctx, emulatorEnv{resolveEmulator, emulatorHome, biosEnv, copies, installPackage}, *game, chosen, &req); err != nil {
			s.mu.Lock()
			return err
		}
	}
	err = s.prepare(ctx, req)
	s.mu.Lock()
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return uierr.Wrap("library.launch_cancelled", context.Canceled)
		}
		slog.Error("prepare game runtime", "id", id, "installDir", game.InstallDir, "error", err)
		// Не поднявшееся окружение — такой же несостоявшийся запуск, как и не
		// стартовавший процесс. На macOS это вообще самая частая причина, по
		// которой игра не идёт, и журнал, молчащий о ней, оставляет
		// пользователя без единственной подсказки, которая у него была.
		s.noteLaunchFailureLocked(id, "library.runtime_failed", err.Error())
		return uierr.Wrap("library.runtime_failed", fmt.Errorf("не удалось подготовить окружение запуска: %w", err))
	}

	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return uierr.Wrap("library.launch_cancelled", err)
		}
		return err
	}
	hooks := slices.Clone(s.launchHooks)
	s.mu.Unlock()
	for _, h := range hooks {
		hookErr := h.SessionStarting(ctx, *game)
		if hookErr == nil || ctx.Err() != nil {
			continue
		}
		var blocked *LaunchBlockedError
		if errors.As(hookErr, &blocked) {
			slog.Warn("pre-launch hook stopped the launch", "id", id, "error", redact.Error(hookErr))
			s.mu.Lock()
			return blocked.Err
		}
		slog.Warn("pre-launch hook failed, launching anyway", "id", id, "error", redact.Error(hookErr))
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		s.mu.Lock()
		return uierr.Wrap("library.launch_cancelled", ctxErr)
	}
	proc, err := s.start(ctx, req)
	s.mu.Lock()
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return uierr.Wrap("library.launch_cancelled", context.Canceled)
		}
		if errors.Is(err, errElevationDeclined) {
			return err
		}
		slog.Error("launch game", "id", id, "executable", game.Executable, "error", err)
		s.noteLaunchFailureLocked(id, "library.launch_failed", err.Error())
		return uierr.Wrap("library.launch_failed", fmt.Errorf("не удалось запустить игру: %w", err))
	}
	// Запрос UAC держит запуск, пока пользователь не ответит, и «Остановить»,
	// нажатое за это время, иначе проигрывало бы позднему «Да».
	if ctxErr := ctx.Err(); ctxErr != nil && !s.closed {
		s.mu.Unlock()
		stopErr := stopLaunched(proc)
		s.mu.Lock()
		if stopErr == nil {
			return uierr.Wrap("library.launch_cancelled", ctxErr)
		}
		slog.Error("stop game started after cancellation", "id", id, "error", stopErr)
	}

	started = true
	s.commitSessionLocked(*game, req, proc, cancel)
	return nil
}

func (s *Service) commitSessionLocked(game Game, req launch, proc gameProcess, cancel context.CancelFunc) {
	id := game.ID
	//nolint:gosec // G115: PID из os/exec укладывается в uint32 на Windows
	pid := uint32(proc.pid())
	startedAt := s.now()
	program := req.executable
	s.running[id] = &session{process: proc, pid: pid, exePath: program, gamePID: pid, startedAt: startedAt, lastSeen: startedAt, emulator: req.emulator}
	slog.Info("game started", "id", id, "title", game.Title, "pid", proc.pid(),
		"executable", program, "workDir", req.workDir)
	for _, w := range s.watchers {
		w.SessionStarted(game)
	}
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeGameStarted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID: game.CanonicalGameID,
		},
	})
	platform.Emit(EventGameStarted, SessionEvent{GameID: id})

	s.sessionWG.Add(1)
	go func() {
		defer s.sessionWG.Done()
		defer cancel()
		waitErr := proc.wait()
		logExit(id, program, s.now().Sub(startedAt), waitErr)
		code, known := exitCode(waitErr)
		info := &exitInfo{code: code, known: known, ended: s.now()}
		// Детект по ОС переживает лаунчер и сам решает, когда сессия
		// закончилась (см. detectTick); закрывать её здесь при активном
		// детекте — значит закрывать по смерти лаунчер-обёртки, а не игры.
		s.mu.Lock()
		if cur, ok := s.running[id]; ok && cur.process == proc {
			cur.exit = info
		}
		closed := s.closed
		watching := s.watching
		s.mu.Unlock()
		if closed || watching {
			return
		}
		s.finishSession(s.ctx, id, startedAt)
	}()
}
