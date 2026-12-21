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

	"typhon/internal/crashlog"
	"typhon/internal/emulators"
	"typhon/internal/handoffgate"
	"typhon/internal/platform"
	"typhon/internal/procs"
	"typhon/internal/redact"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"
)

const (
	EventGameStarted = "game:started"
	EventGameStopped = "game:stopped"
	EventGameCrash   = "game:crash"
)

type SessionEvent struct {
	GameID          string `json:"gameId"`
	SessionSeconds  int64  `json:"sessionSeconds"`
	PlaytimeSeconds int64  `json:"playtimeSeconds"`
	ExitCode        int    `json:"exitCode"`
	ExitKnown       bool   `json:"exitKnown"`
	Crashed         bool   `json:"crashed"`
	ReasonCode      string `json:"reasonCode"`
	// EmulatorQuickExit says an emulator closed by itself right after launch,
	// which usually means a missing BIOS. Emulator names it for the message.
	EmulatorQuickExit bool   `json:"emulatorQuickExit"`
	Emulator          string `json:"emulator"`
}

const (
	crashSessionSeconds      = 20
	emulatorQuickExitSeconds = 5
)

var emitStopped = func(ev SessionEvent) { platform.Emit(EventGameStopped, ev) }

type CrashEvent struct {
	GameID         string `json:"gameId"`
	ExitCode       int    `json:"exitCode"`
	ExitKnown      bool   `json:"exitKnown"`
	ReasonCode     string `json:"reasonCode"`
	FaultModule    string `json:"faultModule"`
	ExceptionCode  string `json:"exceptionCode"`
	Hint           string `json:"hint"`
	MissingFile    string `json:"missingFile"`
	SessionSeconds int64  `json:"sessionSeconds"`
	DumpFound      bool   `json:"dumpFound"`
	JournalUnknown bool   `json:"journalUnknown"`
}

const (
	crashWindowSlack = 30 * time.Second
	crashClockSkew   = 2 * time.Second
	crashDumpDepth   = 2
)

type crashHooks struct {
	await func(ctx context.Context, q crashlog.Query, opt crashlog.Options) (crashlog.Fault, bool, error)
	dumps func(ctx context.Context, dirs []crashlog.DumpDir, exe string, from, to time.Time) (bool, error)
	dir   func() (string, error)
	emit  func(CrashEvent)
}

func defaultCrashHooks() crashHooks {
	return crashHooks{
		await: crashlog.Lookup,
		dumps: crashlog.FindDump,
		dir:   crashlog.CrashDumpsDir,
		emit:  func(ev CrashEvent) { platform.Emit(EventGameCrash, ev) },
	}
}

type crashInput struct {
	gameID     string
	exePath    string
	pid        uint32
	installDir string
	exit       *exitInfo
	seconds    int64
	startedAt  time.Time
	endedAt    time.Time
}

// analyzeCrash decides whether a finished session was a crash and explains
// it. The journal is the only source for a crash in the middle of a long
// session or for a session found by the OS (no exit code); a failed journal
// read marks the event unknown instead of pretending nothing happened.
func (h crashHooks) analyze(ctx context.Context, in crashInput) (CrashEvent, bool) {
	ev := CrashEvent{GameID: in.gameID, SessionSeconds: in.seconds}
	exitKnown := in.exit != nil && in.exit.known
	if exitKnown {
		ev.ExitCode = in.exit.code
		ev.ExitKnown = true
		ev.ReasonCode = crashReasonCode(in.exit.code)
	}
	short := exitFields(SessionEvent{}, in.exit, false, in.seconds).Crashed
	exe := ""
	if in.exePath != "" {
		exe = filepath.Base(in.exePath)
	}

	var fault crashlog.Fault
	found := false
	if exe != "" {
		opt := crashlog.DefaultOptions
		if exitKnown && in.exit.code == 0 {
			opt.MaxWait = 0
		}
		q := crashlog.Query{
			Exe: exe, From: in.startedAt.Add(-crashClockSkew), To: in.endedAt.Add(crashWindowSlack),
			PID: in.pid, RequirePID: exitKnown && in.exit.code == 0,
		}
		f, ok, err := h.await(ctx, q, opt)
		switch {
		case err == nil:
			fault, found = f, ok
		case errors.Is(err, crashlog.ErrUnsupported):
		case ctx.Err() != nil:
			return ev, false
		default:
			ev.JournalUnknown = true
			slog.Warn("read application crash journal", "id", in.gameID, "error", redact.Error(err))
		}
	}
	if !short && !found {
		return ev, false
	}

	if found {
		ev.FaultModule = fault.Module
		if fault.HasException {
			ev.ExceptionCode = fmt.Sprintf("0x%08X", fault.ExceptionCode)
			if ev.ReasonCode == "" {
				ev.ReasonCode = crashReasonCodes[fault.ExceptionCode]
			}
		}
	}
	gameDir := in.installDir
	if gameDir == "" && in.exePath != "" {
		gameDir = filepath.Dir(in.exePath)
	}
	diag, err := crashlog.Diagnose(crashlog.DiagnoseInput{
		ExePath: in.exePath, GameDir: gameDir, Module: fault.Module, ModulePath: fault.ModulePath, ReasonCode: ev.ReasonCode,
	})
	if err != nil {
		slog.Warn("collect crash evidence", "id", in.gameID, "error", redact.Error(err))
	}
	ev.Hint, ev.MissingFile = diag.Hint, diag.MissingFile
	ev.DumpFound = h.findDump(ctx, in, exe, gameDir)

	slog.Warn("game crash analyzed", "id", in.gameID, "exe", redact.Text(exe), "module", redact.Text(ev.FaultModule),
		"moduleVersion", fault.ModuleVersion, "exception", ev.ExceptionCode, "exit", ev.ExitCode,
		"exitKnown", ev.ExitKnown, "hint", ev.Hint, "missing", redact.Text(ev.MissingFile),
		"dump", ev.DumpFound, "journalUnknown", ev.JournalUnknown, "sessionSeconds", in.seconds)
	return ev, true
}

func (h crashHooks) findDump(ctx context.Context, in crashInput, exe, gameDir string) bool {
	var dirs []crashlog.DumpDir
	if dir, err := h.dir(); err == nil {
		dirs = append(dirs, crashlog.DumpDir{Path: dir, MatchExe: true, MaxDepth: 1})
	} else if !errors.Is(err, crashlog.ErrUnsupported) {
		slog.Warn("locate crash dumps folder", "id", in.gameID, "error", redact.Error(err))
	}
	dirs = append(dirs, crashlog.DumpDir{Path: gameDir, MaxDepth: crashDumpDepth})
	found, err := h.dumps(ctx, dirs, exe, in.startedAt, in.endedAt.Add(crashWindowSlack))
	if err != nil {
		slog.Warn("search crash dumps", "id", in.gameID, "error", redact.Error(err))
	}
	return found
}

type exitInfo struct {
	code  int
	known bool
	// ended is when the process really exited. With the detector on, the session
	// closes on a later tick, so the session's own end says nothing about this.
	ended time.Time
}

var crashReasonCodes = map[uint32]string{
	0xC0000135: "dll_not_found",
	0xC0000142: "dll_init_failed",
	0xC000007B: "bad_image",
	0xC0000005: "access_violation",
	0xC00000FD: "stack_overflow",
	0xE0434352: "dotnet_exception",
}

func crashReasonCode(code int) string {
	return crashReasonCodes[uint32(int64(code)&0xFFFFFFFF)]
}

func exitFields(ev SessionEvent, exit *exitInfo, stoppedByUser bool, seconds int64) SessionEvent {
	if exit == nil || !exit.known {
		return ev
	}
	ev.ExitCode = exit.code
	ev.ExitKnown = true
	if exit.code != 0 && !stoppedByUser && !ev.EmulatorQuickExit && seconds < crashSessionSeconds {
		ev.Crashed = true
		ev.ReasonCode = crashReasonCode(exit.code)
	}
	return ev
}

var (
	errSessionNotRunning       = uierr.New("library.not_running", "игра не запущена")
	errSessionCannotConfirm    = uierr.New("library.cannot_confirm_process", "не удалось подтвердить процесс игры")
	errSessionProcessGone      = uierr.New("library.process_gone", "процесс игры больше не найден")
	errSessionIdentityMismatch = uierr.New("library.process_identity_mismatch", "процесс с этим pid принадлежит другой программе")
	errSessionIdentityUnknown  = uierr.New("library.process_identity_unknown", "время запуска процесса неизвестно, подтверждение невозможно")
	errElevationDeclined       = uierr.New("library.elevation_declined", "игре нужны права администратора: запрос Windows отклонён")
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
	//nolint:gosec // G115: PID из os/exec укладывается в uint32 на Windows
	pid := uint32(proc.pid())
	startedAt := s.now()
	program := req.executable
	s.running[id] = &session{process: proc, pid: pid, exePath: program, gamePID: pid, startedAt: startedAt, lastSeen: startedAt, emulator: req.emulator}
	slog.Info("game started", "id", id, "title", game.Title, "pid", proc.pid(),
		"executable", program, "workDir", req.workDir)
	for _, w := range s.watchers {
		w.SessionStarted(*game)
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
	return nil
}

// ServiceShutdown отменяет цикл детекта процессов и ждёт его завершения, а
// также короткие пост-сессионные горутины в wg. sessionWG — горутины
// ожидания cmd.Wait() дочерних процессов игр — сюда намеренно не входят:
// игра должна пережить закрытие лаунчера, а не быть убитой вместе с ним.
func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("library") {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	cancel := s.cancel
	for _, stop := range s.starting {
		stop()
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *Service) StopGame(id string) error {
	s.mu.Lock()
	if cancel := s.starting[id]; cancel != nil {
		cancel()
		s.mu.Unlock()
		return nil
	}
	current, ok := s.running[id]
	ctx := s.ctx
	if !ok {
		s.mu.Unlock()
		return errSessionNotRunning
	}
	// Ставим до убийства: сессию закроет чужая горутина, и к тому
	// моменту отличить закрытие пользователем от падения будет нечем.
	current.stoppedByUser = true
	// Поля сессии копируются под локом: detectTick обновляет их из своей
	// горутины, а дальше мы работаем без мьютекса.
	process, pid, createdAt := current.process, current.pid, current.createdAt
	s.mu.Unlock()

	// Если убить игру не вышло, закрыл её не пользователь: флаг снимается,
	// иначе последующее падение запишется как остановка по его воле.
	err := s.stopSession(ctx, process, pid, createdAt)
	if err != nil {
		s.mu.Lock()
		if live, still := s.running[id]; still && live == current {
			live.stoppedByUser = false
		}
		s.mu.Unlock()
	}
	return err
}

// stopSession убивает процесс сессии. Запущенную нами игру останавливает её
// дескриптор; сессию, обнаруженную по ОС, сначала опознаёт свежим сканом:
// pid могла переиспользовать другая программа с момента детекта.
func (s *Service) stopSession(ctx context.Context, process gameProcess, pid uint32, createdAt time.Time) error {
	if process != nil {
		if err := process.kill(); err != nil {
			return fmt.Errorf("остановить игру: %w", err)
		}
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("%w: сервис ещё не запущен", errSessionCannotConfirm)
	}
	list, _, err := s.scan(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errSessionCannotConfirm, err)
	}
	var found *procs.Process
	for i := range list {
		if list[i].PID == pid {
			found = &list[i]
			break
		}
	}
	if found == nil {
		return errSessionProcessGone
	}
	if found.CreatedAtUnknown || createdAt.IsZero() {
		return errSessionIdentityUnknown
	}
	if !found.CreatedAt.Equal(createdAt) {
		return errSessionIdentityMismatch
	}

	proc, err := os.FindProcess(int(pid))
	if err != nil {
		return fmt.Errorf("найти процесс: %w", err)
	}
	if err := killProcessTree(int(pid), proc.Kill); err != nil {
		return fmt.Errorf("остановить игру: %w", err)
	}
	return nil
}

// logExit — единственное место, где ОС говорит, почему игра закрылась. Без
// кода выхода журнал сообщает только «сессия длилась 2 секунды», и отличить
// не найденную библиотеку (0xC0000135) от вылета или от лаунчер-обёртки,
// которая отдала работу другому процессу и вышла сама, нечем.
func logExit(id, executable string, played time.Duration, err error) {
	code, known := exitCode(err)
	after := played.Round(time.Second)
	switch {
	case !known:
		slog.Warn("game process wait failed", "id", id, "executable", executable, "after", after, "error", err)
	case code != 0:
		slog.Warn("game process exited with an error", "id", id, "executable", executable,
			"after", after, "code", code, "codeHex", fmt.Sprintf("0x%08X", int64(code)&0xFFFFFFFF))
	default:
		slog.Info("game process exited", "id", id, "executable", executable, "after", after, "code", code)
	}
}

func stopLaunched(proc gameProcess) error {
	if err := proc.kill(); err != nil {
		return fmt.Errorf("остановить игру: %w", err)
	}
	if err := proc.wait(); err != nil {
		if _, exited := exitCode(err); !exited {
			return fmt.Errorf("дождаться остановки игры: %w", err)
		}
	}
	return nil
}

type exitCoder interface{ ExitCode() int }

func exitCode(err error) (int, bool) {
	if err == nil {
		return 0, true
	}
	var coder exitCoder
	if errors.As(err, &coder) {
		return coder.ExitCode(), true
	}
	return 0, false
}

func (s *Service) finishSession(ctx context.Context, id string, startedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Проверка closed у вызывающего снимается до захвата мьютекса, поэтому
	// Shutdown может успеть пройти между ней и этим местом: после него
	// persist писать уже некуда.
	if s.closed {
		return
	}

	stoppedByUser := false
	var exit *exitInfo
	exePath := ""
	var gamePID uint32
	var run emulatorRun
	if current, ok := s.running[id]; ok {
		stoppedByUser = current.stoppedByUser
		exit = current.exit
		exePath = current.exePath
		gamePID = current.gamePID
		run = current.emulator
	}
	delete(s.running, id)
	for _, w := range s.watchers {
		w.SessionStopped(id)
	}
	endedAt := s.now()
	seconds := int64(endedAt.Sub(startedAt).Seconds())
	game := s.findLocked(id)
	emulated := s.emulatedLocked(id)
	stopped := SessionEvent{GameID: id, SessionSeconds: seconds}
	exitedAt := endedAt
	if exit != nil && !exit.ended.IsZero() {
		exitedAt = exit.ended
	}
	quick := int64(exitedAt.Sub(startedAt).Seconds()) < emulatorQuickExitSeconds
	if emulated && !stoppedByUser && quick {
		stopped.EmulatorQuickExit = true
		stopped.Emulator = emulatorName(game.Emulation.Platform)
	}
	if s.onOutcome != nil && !emulated {
		note := s.onOutcome
		played := endedAt.Sub(startedAt)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			note(id, played, stoppedByUser)
		}()
	}
	if s.onSession != nil {
		notify := s.onSession
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			notify(id, seconds)
		}()
	}
	if s.playRecord != nil {
		record := s.playRecord
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			record(id, startedAt, endedAt)
		}()
	}
	usageGameID := ""
	if game != nil {
		usageGameID = game.CanonicalGameID
	}
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeGameStopped,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:          usageGameID,
			DurationSeconds: seconds,
		},
	})
	if game == nil {
		for i := range s.archived {
			if s.archived[i].ID == id {
				game = &s.archived[i]
				break
			}
		}
	}
	if hooks := s.crash; !stoppedByUser && !stopped.EmulatorQuickExit && ctx != nil && hooks.await != nil {
		in := crashInput{gameID: id, exePath: exePath, pid: gamePID, exit: exit, seconds: seconds, startedAt: startedAt, endedAt: endedAt}
		if game != nil {
			if game.Emulation == nil {
				in.installDir = game.InstallDir
			}
			if in.exePath == "" {
				in.exePath = game.Executable
			}
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if ev, ok := hooks.analyze(ctx, in); ok && ctx.Err() == nil {
				hooks.emit(ev)
			}
		}()
	}
	if game == nil {
		emitStopped(exitFields(stopped, exit, stoppedByUser, seconds))
		return
	}
	previousLastPlayed := game.LastPlayed
	previousPlaytime := game.PlaytimeSeconds
	previousEmulation := game.Emulation
	now := s.now()
	game.LastPlayed = &now
	game.PlaytimeSeconds += seconds
	if emulated {
		game.Emulation = settleInstalledTitle(*game, run, quick, cleanExit(exit, stoppedByUser), emulatorLostGame(game.Emulation.Platform, exit, stoppedByUser))
	}
	if err := s.persist(); err != nil {
		game.LastPlayed = previousLastPlayed
		game.PlaytimeSeconds = previousPlaytime
		game.Emulation = previousEmulation
		// Вызывающие — cmd.Wait()-горутина и detect-цикл watch.go, вернуть
		// ошибку им наверх некому: это единственное место в пакете, где
		// логирование, а не return err, оправдано. Сессия из s.running уже
		// удалена, поэтому остановка уходит наружу и без записи на диск:
		// иначе UI и трей остаются в «Играет».
		slog.Error("persist session", "id", id, "error", err)
		stopped.PlaytimeSeconds = game.PlaytimeSeconds
		emitStopped(exitFields(stopped, exit, stoppedByUser, seconds))
		s.emitUpdated()
		return
	}
	slog.Info("game stopped", "id", id, "title", game.Title, "sessionSeconds", seconds)
	stopped.PlaytimeSeconds = game.PlaytimeSeconds
	emitStopped(exitFields(stopped, exit, stoppedByUser, seconds))
	s.emitUpdated()
}

// emulatedLocked keeps emulated games out of the compatibility journal: its
// verdict would rate the emulator and its settings, not the game.
func (s *Service) emulatedLocked(id string) bool {
	game := s.findLocked(id)
	return game != nil && game.Emulation != nil
}

func emulatorName(platformID string) string {
	if target, ok := emulators.Lookup(platformID); ok {
		return target.Emulator
	}
	return platformID
}

func cleanExit(exit *exitInfo, stoppedByUser bool) bool {
	return exit != nil && exit.known && exit.code == 0 && !stoppedByUser
}

func emulatorLostGame(platformID string, exit *exitInfo, stoppedByUser bool) bool {
	if exit == nil || !exit.known || stoppedByUser {
		return false
	}
	target, ok := emulators.Lookup(platformID)
	return ok && target.InstallGone(exit.code)
}

func (s *Service) findLocked(id string) *Game {
	for i := range s.games {
		if s.games[i].ID == id {
			return &s.games[i]
		}
	}
	return nil
}

// noteLaunchFailureLocked зовётся под мьютексом сервиса: PlayGame держит его
// на всё время запуска, а журнал совместимости пишется в своей горутине.
func (s *Service) noteLaunchFailureLocked(gameID, code, reason string) {
	if s.onLaunchFail == nil || s.emulatedLocked(gameID) {
		return
	}
	note := s.onLaunchFail
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		note(gameID, code, reason)
	}()
}
