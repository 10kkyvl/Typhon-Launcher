//go:build darwin && !devmock

package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"typhon/internal/wine"
)

var (
	discoveryPollInterval = 200 * time.Millisecond
	discoveryTimeout      = 60 * time.Second
)

// attemptDiscovery повторяет windows-логику: гоняем установщик с /SAVEINF и
// обрываем, как только файл разведки появился. Отличий два — запуск идёт
// через бутыль, и повышения прав на macOS не бывает, поэтому elevate здесь
// не выставляется никогда.
func attemptDiscovery(ctx context.Context, in discoverySpec) (discoveryOutcome, error) {
	if !shouldDiscoverComponents(in) {
		return discoveryOutcome{}, nil
	}
	rt, err := wine.Detect()
	if errors.Is(err, wine.ErrNotInstalled) {
		return discoveryOutcome{reason: "CrossOver и Wine не найдены"}, nil
	}
	if err != nil {
		return discoveryOutcome{}, err
	}
	manager := wine.NewManager(rt)

	// Тот же порядок, что при установке (wineRunner.bottle, runner_darwin.go):
	// сначала общий бутыль. Lookup его никогда не найдёт — у общего бутыля
	// нет нашей метки typhon-bottle.json, — и без этой ветки разведка для
	// игр в общем бутыле молча отключалась бы навсегда.
	sharedBottle, sharedErr := manager.SharedBottle(in.Destination)
	if sharedErr == nil {
		slog.Info("discovery using shared bottle", "bottle", sharedBottle.Name, "destination", in.Destination)
		return discoverWithBottle(ctx, in, sharedBottle, wineRunner{detect: wine.Detect}.doRun)
	}
	if !wine.SharedBottleUnavailable(sharedErr) {
		return discoveryOutcome{}, sharedErr
	}
	slog.Debug("shared bottle unavailable for discovery, falling back to lookup", "destination", in.Destination, "error", sharedErr)

	bottle, ok := manager.Lookup(in.Destination)
	if !ok {
		return discoveryOutcome{reason: "бутыль установки ещё не заведён"}, nil
	}
	return discoverWithBottle(ctx, in, bottle, wineRunner{detect: wine.Detect}.doRun)
}

// discoverWithBottle делает ту же работу, что и attemptDiscovery, но берёт
// бутыль параметром вместо собственного wine.Detect()+Lookup: раннер
// (wineRunner.run, runner_darwin.go) к этому моменту уже завёл бутыль через
// Ensure, и повторный Lookup — это ещё один полный os.ReadDir по каталогу
// бутылей CrossOver на каждую установку без всякой пользы. attemptDiscovery
// выше остаётся отдельной функцией ради worker_run.go (повышенный воркер на
// Windows и в devmock), у которого своей бутыли нет и взять её неоткуда,
// кроме как сканированием.
func discoverWithBottle(ctx context.Context, in discoverySpec, bottle wine.Bottle, run func(context.Context, wine.Bottle, wine.Cmd) (int, error)) (discoveryOutcome, error) {
	if !shouldDiscoverComponents(in) {
		return discoveryOutcome{}, nil
	}
	plan, ok, err := discoverPlan(in.Engine, in.InstallerPath, in.Destination, in.InfPath)
	if err != nil {
		return discoveryOutcome{}, fmt.Errorf("построение плана разведки: %w", err)
	}
	if !ok {
		return discoveryOutcome{reason: "движок не поддерживает разведку компонентов"}, nil
	}
	if err := os.Remove(in.InfPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return discoveryOutcome{}, fmt.Errorf("удаление старого файла разведки: %w", err)
	}

	winInstaller, err := bottle.ToWindows(in.InstallerPath)
	if err != nil {
		return discoveryOutcome{reason: fmt.Sprintf("путь установщика: %v", err)}, nil
	}

	workDir := ""
	if in.WorkingDir != "" {
		workDir, err = bottle.ToWindows(in.WorkingDir)
		if err != nil {
			return discoveryOutcome{}, fmt.Errorf("рабочая папка разведки: %w", err)
		}
	}
	args, err := winePathArgs(bottle, plan.Args)
	if err != nil {
		return discoveryOutcome{}, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		// Код возврата разведки не важен: прогон обрывается намеренно, как
		// только появится INF. А вот ошибка запуска — важна: без неё падение
		// разведки выглядело бы как «установщик просто не создал файл».
		_, runErr = run(runCtx, bottle, wine.Cmd{
			Path: winInstaller, Args: args, WorkDir: workDir, WaitChildren: true, InstallerGuard: true, HideProgress: true, Limit32BitAddressSpace: isFitGirlInstaller(in.Engine, in.InstallerPath), DLLOverrides: wineInstallerDLLOverrides(in.Engine, in.InstallerPath),
		})
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			slog.Debug("discovery run", "installer", winInstaller, "error", runErr)
		}
	}()

	reason := awaitDiscoveryFile(ctx, in.InfPath, done)
	cancel()
	<-done
	if errors.Is(runErr, wine.ErrTreeNotStopped) {
		return discoveryOutcome{}, classifyRunErr(runErr)
	}
	if ctx.Err() != nil {
		return discoveryOutcome{}, ctx.Err()
	}
	if reason != "" {
		return discoveryOutcome{reason: reason}, nil
	}

	components, readReason, err := readDiscoveredComponents(in.InfPath, in.Options)
	if err != nil {
		return discoveryOutcome{}, err
	}
	return discoveryOutcome{components: components, reason: readReason}, nil
}

// awaitDiscoveryFile ждёт появления INF, а не завершения установщика:
// разведка — не установка, доводить прогон до конца нельзя.
func awaitDiscoveryFile(ctx context.Context, infPath string, done <-chan struct{}) string {
	ticker := time.NewTicker(discoveryPollInterval)
	defer ticker.Stop()
	deadline := time.After(discoveryTimeout)
	for {
		if _, err := os.Stat(infPath); err == nil {
			return ""
		}
		select {
		case <-ctx.Done():
			return "разведка прервана"
		case <-done:
			if _, err := os.Stat(infPath); err == nil {
				return ""
			}
			return "установщик завершился, не создав файл разведки"
		case <-deadline:
			return "разведка не уложилась в отведённое время"
		case <-ticker.C:
		}
	}
}
