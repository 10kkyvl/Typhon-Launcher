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

type launchPlan struct {
	game    Game
	req     launch
	env     emulatorEnv
	openURI func(string) error
	prepare func(context.Context, launch) error
	start   gameStarter
}

func (s *Service) play(id, profileID string, explicit bool) error {
	// Recovery may write back to the card.
	s.mu.Lock()
	pending := s.recoveryPending
	s.mu.Unlock()
	if pending != nil && pending(id) {
		return errLaunchUpdating
	}

	s.mu.Lock()
	plan, err := s.planLaunchLocked(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if s.ctx == nil {
		s.mu.Unlock()
		return plan.beforeStartup(profileID, explicit)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	if s.starting == nil {
		s.starting = map[string]context.CancelFunc{}
	}
	s.starting[id] = cancel
	select {
	case s.watchWake <- struct{}{}:
	default:
	}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()

	proc, err := s.runLaunch(ctx, &plan, profileID, explicit)
	s.mu.Lock()
	// A stop during UAC must survive a late approval. A launcher shutdown
	// lets a child that already started keep running.
	if proc != nil && ctx.Err() != nil && !s.closed {
		s.mu.Unlock()
		if stopErr := stopLaunched(proc); stopErr == nil {
			err = uierr.Wrap("library.launch_cancelled", ctx.Err())
			proc = nil
		} else {
			slog.Error("stop game started after cancellation", "id", id, "error", stopErr)
		}
		s.mu.Lock()
	}
	delete(s.starting, id)
	if proc != nil {
		s.commitSessionLocked(plan.game, plan.req, proc, cancel)
	} else {
		cancel()
	}
	s.unlockAndNotify()
	return err
}

func (s *Service) planLaunchLocked(id string) (launchPlan, error) {
	if s.closed {
		return launchPlan{}, errSessionNotRunning
	}
	if err := s.reservedLocked(id); err != nil {
		return launchPlan{}, err
	}
	if s.updating[id] > 0 {
		return launchPlan{}, errLaunchUpdating
	}
	if _, ok := s.running[id]; ok || s.starting[id] != nil {
		return launchPlan{}, uierr.New("library.already_running", "игра уже запущена")
	}
	game := s.findLocked(id)
	if game == nil {
		return launchPlan{}, uierr.New("library.game_not_found", "игра не найдена")
	}
	if game.Uninstalled {
		return launchPlan{}, uierr.New("library.not_installed", "игра не установлена")
	}
	return launchPlan{
		game:    sessionGame(*game),
		env:     emulatorEnv{s.emulator, s.emulatorHome, s.biosEnv, s.emulatorCopies, s.installPackage},
		openURI: s.openURI,
		prepare: s.prepare,
		start:   s.start,
	}, nil
}

// During handoff a shortcut can arrive before startup. Report an invalid
// target after the recovery check, without saving a profile or launching.
func (p *launchPlan) beforeStartup(profileID string, explicit bool) error {
	if p.game.External != nil && p.game.External.LaunchURI != "" {
		return errSessionCannotConfirm
	}
	chosen, err := chooseProfile(&p.game, profileID, explicit)
	if err != nil {
		if explicit {
			return err
		}
		chosen = chosenProfile{executable: p.game.Executable}
	}
	if _, err := launchDirectory(chosen); err != nil {
		return err
	}
	return errSessionCannotConfirm
}

func (s *Service) runLaunch(ctx context.Context, p *launchPlan, profileID string, explicit bool) (gameProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, uierr.Wrap("library.launch_cancelled", err)
	}
	if p.game.External != nil && p.game.External.LaunchURI != "" {
		return nil, s.playExternal(p.game, p.openURI)
	}

	chosen, err := s.selectLaunch(ctx, p, profileID, explicit)
	if err != nil {
		return nil, err
	}
	game := p.game
	id := game.ID
	if game.Emulation != nil {
		if err := emulatedLaunch(ctx, p.env, game, chosen, &p.req); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, uierr.Wrap("library.launch_cancelled", err)
	}
	if err := p.prepare(ctx, p.req); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, uierr.Wrap("library.launch_cancelled", context.Canceled)
		}
		slog.Error("prepare game runtime", "id", id, "installDir", game.InstallDir, "error", err)
		s.noteLaunchFailure(id, "library.runtime_failed", err.Error())
		return nil, uierr.Wrap("library.runtime_failed", fmt.Errorf("не удалось подготовить окружение запуска: %w", err))
	}

	s.mu.Lock()
	hooks := slices.Clone(s.launchHooks)
	s.mu.Unlock()
	for _, h := range hooks {
		if ctx.Err() != nil {
			break
		}
		hookErr := h.SessionStarting(ctx, sessionGame(game))
		if hookErr == nil || ctx.Err() != nil {
			continue
		}
		var blocked *LaunchBlockedError
		if errors.As(hookErr, &blocked) {
			slog.Warn("pre-launch hook stopped the launch", "id", id, "error", redact.Error(hookErr))
			return nil, blocked.Err
		}
		slog.Warn("pre-launch hook failed, launching anyway", "id", id, "error", redact.Error(hookErr))
	}
	if err := ctx.Err(); err != nil {
		return nil, uierr.Wrap("library.launch_cancelled", err)
	}

	proc, err := p.start(ctx, p.req)
	if err == nil {
		return proc, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return nil, uierr.Wrap("library.launch_cancelled", context.Canceled)
	}
	if errors.Is(err, errElevationDeclined) {
		return nil, err
	}
	slog.Error("launch game", "id", id, "executable", game.Executable, "error", err)
	s.noteLaunchFailure(id, "library.launch_failed", err.Error())
	return nil, uierr.Wrap("library.launch_failed", fmt.Errorf("не удалось запустить игру: %w", err))
}

// File and symlink checks can wait on a disconnected drive. Recheck the
// selection under the reservation before remembering a profile or launching.
func (s *Service) selectLaunch(ctx context.Context, p *launchPlan, profileID string, explicit bool) (chosenProfile, error) {
	for {
		if err := ctx.Err(); err != nil {
			return chosenProfile{}, uierr.Wrap("library.launch_cancelled", err)
		}
		chosen, err := chooseProfile(&p.game, profileID, explicit)
		fallback := err != nil && !explicit && p.game.LastProfile != ""
		var workDir string
		if err == nil {
			workDir, err = launchDirectory(chosen)
		}

		s.mu.Lock()
		current := s.findLocked(p.game.ID)
		if stop := ctx.Err(); stop != nil {
			s.mu.Unlock()
			return chosenProfile{}, uierr.Wrap("library.launch_cancelled", stop)
		}
		if current == nil || current.Uninstalled {
			s.mu.Unlock()
			return chosenProfile{}, errNotFound
		}
		if !sameLaunchTarget(&p.game, current) {
			p.game = sessionGame(*current)
			s.mu.Unlock()
			continue
		}
		if fallback {
			err = s.fallbackProfileLocked(current, err)
		} else if err == nil {
			err = s.rememberProfileLocked(current, chosen.id)
		}
		p.game = sessionGame(*current)
		s.mu.Unlock()
		if err != nil {
			return chosenProfile{}, err
		}
		if fallback {
			continue
		}
		p.game.Executable = chosen.executable
		p.req = launch{
			installDir: p.game.InstallDir,
			executable: chosen.executable,
			args:       chosen.args,
			workDir:    workDir,
			shared:     p.game.UsesSharedBottle(),
			elevated:   chosen.admin,
		}
		return chosen, nil
	}
}

func sameLaunchTarget(a, b *Game) bool {
	return a.InstallDir == b.InstallDir && a.Executable == b.Executable && a.LastProfile == b.LastProfile &&
		a.RunAsAdmin == b.RunAsAdmin && slices.Equal(a.LaunchArgs, b.LaunchArgs) &&
		slices.EqualFunc(a.Profiles, b.Profiles, func(x, y LaunchProfile) bool {
			return x.ID == y.ID && x.Executable == y.Executable && x.RunAsAdmin == y.RunAsAdmin && slices.Equal(x.Args, y.Args)
		})
}

func launchDirectory(chosen chosenProfile) (string, error) {
	// Named profiles were checked, including their resolved target, by chooseProfile.
	if chosen.id == "" {
		info, err := os.Stat(chosen.executable)
		if err != nil || !info.Mode().IsRegular() {
			return "", errExecutableMissing
		}
	}
	dir, err := filepath.Abs(filepath.Dir(chosen.executable))
	if err != nil {
		return "", fmt.Errorf("рабочая папка игры: %w", err)
	}
	return dir, nil
}

// Each consumer owns its argument and profile slices, even if a later
// callback edits the same card or a new installation replaces it.
func sessionGame(game Game) Game {
	game.LaunchArgs = slices.Clone(game.LaunchArgs)
	game.Tags = slices.Clone(game.Tags)
	game.Profiles = cloneProfiles(game.Profiles)
	game.RequiresSteam = cloneBool(game.RequiresSteam)
	game.LastPlayed = copySessionField(game.LastPlayed)
	game.ReleaseUploadedAt = copySessionField(game.ReleaseUploadedAt)
	game.FavoriteAt = copySessionField(game.FavoriteAt)
	game.StatusAt = copySessionField(game.StatusAt)
	game.CompletedAt = copySessionField(game.CompletedAt)
	game.HiddenAt = copySessionField(game.HiddenAt)
	game.External = copySessionField(game.External)
	game.Emulation = copySessionField(game.Emulation)
	if game.Emulation != nil {
		game.Emulation.Files = slices.Clone(game.Emulation.Files)
	}
	if game.GameMode != nil {
		mode := game.GameMode.clone()
		game.GameMode = &mode
	}
	return game
}

func copySessionField[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *Service) commitSessionLocked(game Game, req launch, proc gameProcess, cancel context.CancelFunc) {
	id := game.ID
	//nolint:gosec // G115: PID из os/exec укладывается в uint32 на Windows
	pid := uint32(proc.pid())
	startedAt := s.now()
	program := req.executable
	sess := &session{process: proc, pid: pid, exePath: program, gamePID: pid, startedAt: startedAt, lastSeen: startedAt, emulator: req.emulator}
	s.running[id] = sess
	slog.Info("game started", "id", id, "title", game.Title, "pid", proc.pid(),
		"executable", program, "workDir", req.workDir)
	s.queueStartedLocked(game)
	s.queueUsageLocked(usagestats.Event{
		Type:      usagestats.TypeGameStarted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID: game.CanonicalGameID,
		},
	})
	platform.Emit(EventGameStarted, SessionEvent{GameID: id})

	if detached, ok := proc.(detachedProcess); ok && s.watching {
		sess.createdAt = detached.detectedStart()
		sess.releaseScan = cancel
		return
	}
	s.sessionWG.Add(1)
	go func() {
		defer s.sessionWG.Done()
		defer cancel()
		waitErr := proc.wait()
		logExit(id, program, s.now().Sub(startedAt), waitErr)
		code, known := exitCode(waitErr)
		info := &exitInfo{code: code, known: known, ended: s.now()}
		s.mu.Lock()
		if s.closed || s.running[id] != sess {
			s.mu.Unlock()
			return
		}
		sess.exit = info
		if s.watching {
			// A game may hand off to a child. An emulated session follows
			// only the launched emulator, even if process scans are failing.
			if game.Emulation != nil && known {
				s.finishSessionLocked(s.ctx, id, startedAt)
			}
			s.unlockAndNotify()
			return
		}
		s.mu.Unlock()
		s.finishSession(s.ctx, id, startedAt)
	}()
}
