package library

import (
	"context"
	"os/exec"
	"time"

	"typhon/internal/emulators"
)

type gameProcess interface {
	pid() int
	wait() error
	kill() error
}

// A detached process has no child handle or exit code to collect. Its
// initial creation time lets the detector distinguish a reused PID.
type detachedProcess interface {
	gameProcess
	detectedStart() time.Time
}

// launch — всё, что платформенному слою нужно знать о запуске игры.
// Структура, а не список аргументов: набор нужного у платформ разный, и
// каждое новое поле иначе расходилось бы сразу по четырём сигнатурам.
type launch struct {
	installDir string
	executable string
	args       []string
	workDir    string

	// shared — игре разрешено ехать в общий бутыль CrossOver, где живёт
	// windows Steam. Разрешено не значит «поедет»: если общего бутыля на
	// машине нет, игра останется в собственном.
	shared bool

	// elevated — пользователь потребовал запуск от имени администратора.
	// Учитывает только Windows-стартер; на остальных платформах флаг
	// игнорируется.
	elevated bool

	emulator emulatorRun
}

// gameStarter получает контекст жизни сервиса: запуск игры на некоторых
// платформах идёт через внешний процесс, и обрывать его надо вместе с
// лаунчером, а не оставлять висеть.
type gameStarter func(ctx context.Context, req launch) (gameProcess, error)

// nativeOnlyStarter serves a machine without the Windows runtime: a native
// program, an emulator on macOS among them, starts as usual, and only a Windows
// file gets the error about the missing runtime.
func nativeOnlyStarter(native gameStarter, missing error) gameStarter {
	return func(ctx context.Context, req launch) (gameProcess, error) {
		if emulators.IsWindowsProgram(req.executable) {
			return nil, missing
		}
		return native(ctx, req)
	}
}

type execProcess struct {
	cmd *exec.Cmd
}

func (p *execProcess) pid() int { return p.cmd.Process.Pid }

func (p *execProcess) wait() error { return p.cmd.Wait() }

func (p *execProcess) kill() error {
	return killProcessTree(p.cmd.Process.Pid, p.cmd.Process.Kill)
}

// execStarter не пользуется контекстом намеренно: игра переживает лаунчер,
// и завершение лаунчера убивать её не должно.
func execStarter(_ context.Context, req launch) (gameProcess, error) {
	//nolint:gosec // G204: путь берётся из записи библиотеки и проверен os.Stat в PlayGame (инвариант 32); запуск переменного исполняемого файла — суть лаунчера
	cmd := exec.Command(req.executable, req.args...)
	cmd.Dir = req.workDir
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &execProcess{cmd: cmd}, nil
}
