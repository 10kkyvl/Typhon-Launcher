package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"
)

type workerProcess struct {
	cancelPoll time.Duration
	discover   func(context.Context, discoverySpec) (discoveryOutcome, error)
	install    func(context.Context, workerSpec, []string) (int, error)
}

func newWorkerProcess() workerProcess {
	// The parent has already resolved the destination. The worker never
	// chooses a location under the launcher's default games directory.
	return workerWithRunner(newRunner(func() string { return "" }), attemptDiscovery)
}

func workerWithRunner(r runner, discover func(context.Context, discoverySpec) (discoveryOutcome, error)) workerProcess {
	return workerProcess{
		cancelPoll: 250 * time.Millisecond,
		discover:   discover,
		install: func(ctx context.Context, spec workerSpec, components []string) (int, error) {
			rs, err := mainRunSpec(spec, components)
			if err != nil {
				return 0, err
			}
			return r.run(ctx, rs)
		},
	}
}

// RunWorker — точка входа отдельного процесса с правами администратора: сам
// лаунчер поднимает его один раз через startElevated и дальше общается с ним
// только через файлы spec/state/cancel, потому что процесс с высоким уровнем
// целостности лаунчеру не принадлежит и других каналов связи для него нет.
func RunWorker(specPath, specSHA256 string) error {
	return newWorkerProcess().run(specPath, specSHA256)
}

func (w workerProcess) run(specPath, specSHA256 string) error {
	spec, specErr := readVerifiedWorkerSpec(specPath, specSHA256)
	if specErr != nil {
		if spec.StatePath != "" {
			if err := writeWorkerState(spec.StatePath, workerState{Run: spec.Run, Done: true, Error: specErr.Error()}); err != nil {
				return fmt.Errorf("%w (не удалось записать состояние воркера: %w)", specErr, err)
			}
		}
		return specErr
	}

	return w.runWorkerSpec(spec)
}

// runWorkerSpec отделён от чтения файла ради брокера (broker.go): тот
// проверяет спеку против согласованных границ, и перечитывание файла после
// проверки вернуло бы окно для подмены задания непривилегированным процессом.
//
//nolint:forbidigo // продолжение точки входа воркера: вызывающего ctx нет (инвариант 20 разрешает Background только в main)
func (w workerProcess) runWorkerSpec(spec workerSpec) error {
	ctx, cancel := context.WithCancel(context.Background())

	var wg sync.WaitGroup
	wg.Add(1)
	go func(path string) {
		defer wg.Done()
		w.watchWorkerCancel(ctx, path, cancel)
	}(spec.CancelPath)
	defer func() {
		cancel()
		wg.Wait()
	}()

	state := workerState{PID: os.Getpid(), Run: spec.Run, Phase: string(workerPhaseDiscovering)}
	if started, err := ownStartTime(); err != nil {
		// Without it the launcher checks the pid alone, as for an older worker.
		slog.Warn("worker start time unknown", "error", err)
	} else {
		state.Started = started
	}
	if err := writeWorkerState(spec.StatePath, state); err != nil {
		return err
	}

	f, pinned, err := pinInstaller(ctx, spec)
	if err != nil {
		return finishWorkerState(spec.StatePath, state, err)
	}
	defer closePinnedInstaller(f)
	spec = pinned

	components, reason, err := w.discoverComponents(ctx, spec.discovery())
	if err != nil {
		return finishWorkerState(spec.StatePath, state, err)
	}
	state.DiscoveryFailure = reason
	state.Components = components
	state.Phase = string(workerPhaseInstalling)
	if err := writeWorkerState(spec.StatePath, state); err != nil {
		return err
	}

	code, runErr := w.install(ctx, spec, components)
	state.Code = code
	state.Done = true
	if runErr != nil {
		state.Error = runErr.Error()
		state.Cancelled = errors.Is(runErr, context.Canceled)
	} else if spec.Shell != nil {
		// Done пишется одной записью вместе с итогом уборки: лаунчер мог
		// перезапуститься, и тогда итог можно прочитать только из этого файла.
		report := workerShellCleanup(ctx, spec, code)
		state.Shell = &report
	}
	if err := writeWorkerState(spec.StatePath, state); err != nil {
		if runErr != nil {
			return fmt.Errorf("%w (не удалось записать состояние воркера: %w)", runErr, err)
		}
		return err
	}
	return runErr
}

// workerShellCleanup убирает ярлыки только после установки, которую лаунчер
// тоже сочтёт успешной: код возврата и лог разбирает тот же installerFinished,
// что и runSilentChain. Отменённый или упавший установщик оставляет за собой
// ярлыки, а установка в лаунчере провалится.
func workerShellCleanup(ctx context.Context, spec workerSpec, code int) shellReport {
	done, logErr := installerFinished(spec.Engine, code, spec.LogPath)
	if !done {
		report := shellReport{Skipped: true}
		if logErr != nil {
			report.Error = logErr.Error()
		}
		return report
	}
	return cleanSharedShortcuts(ctx, *spec.Shell, spec.Destination)
}

// finishWorkerState записывает финальное состояние с причиной сбоя до того,
// как разведка компонентов провалилась настолько, что дальше продолжать
// нельзя (в отличие от неудачной разведки, которая не ошибка, а причина в
// DiscoveryFailure). Отмена помечается отдельным флагом, а не только текстом:
// Service.fail (service.go) различает отмену и провал через errors.Is, а
// errors.New(state.Error) для этого непригоден — новая ошибка не сравнивается
// с context.Canceled (инвариант 24).
func finishWorkerState(statePath string, state workerState, cause error) error {
	state.Done = true
	state.Error = cause.Error()
	state.Cancelled = errors.Is(cause, context.Canceled)
	if err := writeWorkerState(statePath, state); err != nil {
		return fmt.Errorf("%w (не удалось записать состояние воркера: %w)", cause, err)
	}
	return cause
}

func (w workerProcess) watchWorkerCancel(ctx context.Context, path string, cancel context.CancelFunc) {
	if path == "" {
		return
	}
	ticker := time.NewTicker(w.cancelPoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if workerCancelRequested(path) {
				cancel()
				return
			}
		}
	}
}

// discoverComponents — обёртка attemptDiscovery для воркера: воркер уже
// поднят с правами администратора, поэтому запрос повышения на этом пути
// невозможен в норме, а если всё же случился — это не повод останавливать
// установку, только причина неудачной разведки.
func (w workerProcess) discoverComponents(ctx context.Context, in discoverySpec) ([]string, string, error) {
	outcome, err := w.discover(ctx, in)
	if err != nil {
		return nil, "", err
	}
	if outcome.elevate {
		return nil, "запуск установщика для разведки потребовал повышения прав", nil
	}
	return outcome.components, outcome.reason, nil
}

type discoveryOutcome struct {
	components []string
	reason     string
	// elevate означает, что даже попытку разведки нельзя стартовать без
	// прав администратора: вызывающий на неэлевированном пути обязан
	// целиком передать установку воркеру через runElevated, а не только
	// разведку.
	elevate bool
}

func shouldDiscoverComponents(in discoverySpec) bool {
	return !in.Interactive && in.Engine == EngineInno && (in.Options.SkipExtras || in.Options.SkipShortcuts)
}

func mainRunSpec(spec workerSpec, components []string) (runSpec, error) {
	if spec.Interactive {
		rs, err := interactiveRunSpec(spec.Engine, spec.InstallerPath, spec.WorkingDir)
		if err != nil {
			return runSpec{}, err
		}
		rs.InstallerPath = spec.InstallerPath
		rs.Destination = spec.Destination
		return rs, nil
	}
	plan, err := silentArgs(spec.Engine, spec.InstallerPath, spec.Destination, spec.LogPath, spec.Options)
	if err != nil {
		return runSpec{}, err
	}
	if len(components) > 0 {
		plan = planWithComponents(plan, components)
	}
	path := spec.InstallerPath
	if spec.Engine == EngineMsi {
		msiexec, err := systemExecutable("msiexec.exe")
		if err != nil {
			return runSpec{}, err
		}
		path = msiexec
	}
	return runSpec{
		Path: path, Args: plan.Args, Dir: spec.WorkingDir, CmdLine: plan.CmdLine, Tail: plan.Tail,
		Background: spec.Background, Hidden: spec.Hidden, Options: installOptions{VerifyRepack: spec.Options.VerifyRepack},
		InstallerPath: spec.InstallerPath, Destination: spec.Destination, LogPath: spec.LogPath,
	}, nil
}

// applyDiscoveredComponents дописывает /COMPONENTS в уже готовый план
// основного прогона: spec.Args строился в silentSpec (flow.go) до того, как
// стал известен список компонентов, поэтому план приходится пересобирать
// через silentArgs заново, а не патчить готовую строку.
func applyDiscoveredComponents(spec runSpec, components []string) (runSpec, error) {
	if len(components) == 0 {
		return spec, nil
	}
	plan, err := silentArgs(spec.Engine, spec.InstallerPath, spec.Destination, spec.LogPath, spec.Options)
	if err != nil {
		return runSpec{}, err
	}
	plan = planWithComponents(plan, components)
	spec.Args = plan.Args
	spec.CmdLine = plan.CmdLine
	spec.Tail = plan.Tail
	return spec, nil
}
