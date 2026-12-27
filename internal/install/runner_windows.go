//go:build windows

package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"typhon/internal/installguard"
)

const backgroundSchedulingClass = 3

type processRunner struct {
	guard func(context.Context, int, installguard.Options) func()
}

func (r processRunner) startGuard(ctx context.Context, pid int, opts installguard.Options) func() {
	if r.guard != nil {
		return r.guard(ctx, pid, opts)
	}
	return installguard.Start(ctx, pid, opts)
}

func newRunner(func() string) runner { return processRunner{} }

// run сначала пытается разведать компоненты Inno (если движок и опции того
// требуют) под своими текущими правами — так GOG-репаки, которым UAC не
// нужен, тоже получают /COMPONENTS, а не только установки, ушедшие в
// elevatedRunner. Требование повышения на разведке значит, что и основной
// установщик его потребует: тогда всей установкой целиком занимается воркер.
func (r processRunner) run(ctx context.Context, spec runSpec) (int, error) {
	outcome, err := r.discover(ctx, spec.discovery())
	if err != nil {
		return 0, err
	}
	if outcome.elevate {
		return defaultElevatedRunner().run(ctx, spec)
	}
	if outcome.reason != "" {
		slog.Warn("component discovery skipped", "path", spec.Path, "reason", outcome.reason)
	}

	execSpec, err := applyDiscoveredComponents(spec, outcome.components)
	if err != nil {
		return 0, err
	}

	//nolint:gosec // G204: путь и аргументы установщика проверены в Inspect/Start (инвариант 32); переменный путь — сама суть install-сервиса
	cmd := exec.Command(execSpec.Path, execSpec.Args...)
	cmd.Dir = execSpec.Dir
	cmd.SysProcAttr = startupAttr(execSpec)
	if err := cmd.Start(); err != nil {
		if needsElevation(err) {
			return defaultElevatedRunner().run(ctx, spec)
		}
		return 0, err
	}

	stopGuard := r.startGuard(ctx, cmd.Process.Pid, installguard.Options{HideProgress: execSpec.Hidden, VerifyRepack: execSpec.Options.VerifyRepack})
	defer stopGuard()

	// Установщик распаковывает себя во временный каталог и работает уже оттуда:
	// без job-объекта отмена убила бы только загрузчик, а установка продолжилась бы.
	group, groupErr := groupProcess(cmd.Process.Pid, execSpec.Background, !execSpec.Outlive)
	if groupErr != nil {
		slog.Warn("installer job object", "path", execSpec.Path, "error", groupErr)
	}
	defer closeGroup(group, execSpec.Path)

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		if execSpec.Background && !execSpec.Outlive {
			releaseJob(group, execSpec.Path)
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), nil
		}
		if err != nil {
			return 0, err
		}
		return 0, nil
	case <-ctx.Done():
		terminateGroup(group, cmd, execSpec.Path)
		<-done
		return 0, ctx.Err()
	}
}

func startupAttr(spec runSpec) *syscall.SysProcAttr {
	attr := &syscall.SysProcAttr{}
	// NSIS разбирает хвост командной строки сам: /D=<путь> обязан идти последним
	// и без кавычек, поэтому строку собираем вручную вместо экранирования Args.
	if spec.CmdLine != "" {
		attr.CmdLine = spec.CmdLine
	}
	// Право забрать передний план установщик наследует от лаунчера, который его
	// запустил: скрытое стартовое окно лишает его возможности выдернуть фокус из
	// полноэкранной игры. Скрывать можно только то, что заведомо ничего не
	// спрашивает: собственный MsgBox из скрипта установщика ключами тишины не
	// подавляется, и у скрытого процесса такое окно легко потерять.
	if spec.Hidden {
		attr.HideWindow = true
	}
	// Пониженный класс приоритета наследуют и порождённые процессы, где и идёт
	// распаковка.
	if spec.Background {
		attr.CreationFlags |= windows.BELOW_NORMAL_PRIORITY_CLASS
	}
	return attr
}

func groupProcess(pid int, background, killOnClose bool) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	if background {
		if err := limitJob(job, killOnClose); err != nil {
			closeGroup(job, "")
			return 0, err
		}
	}
	//nolint:gosec // G115: pid, выданный ядром, в uint32 помещается всегда
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		closeGroup(job, "")
		return 0, fmt.Errorf("open process %d: %w", pid, err)
	}
	defer func() {
		if err := windows.CloseHandle(proc); err != nil {
			slog.Warn("close process handle", "pid", pid, "error", err)
		}
	}()
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		closeGroup(job, "")
		return 0, fmt.Errorf("assign process %d to job: %w", pid, err)
	}
	return job, nil
}

// limitJob понижает приоритет дерева установщика и ставит KILL_ON_JOB_CLOSE:
// смерть владельца job-объекта (лаунчера или воркера) закрывает его хэндл и
// гасит установщик, вместо того чтобы оставлять его сиротой, пишущим в каталог
// игры (инвариант 22). Флаг принимает только расширенная структура лимитов:
// с JobObjectBasicLimitInformation Windows отвечает ERROR_INVALID_PARAMETER.
// Если флаг всё же отвергнут, job-объект остаётся без него: через него идёт
// TerminateJobObject при отмене, а без job-объекта отмена убила бы только
// загрузчик, перезапустивший установщик из %TEMP%.
func limitJob(job windows.Handle, killOnClose bool) error {
	if !killOnClose {
		return setJobLimits(job, priorityLimitFlags)
	}
	err := setJobLimits(job, priorityLimitFlags|windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	if err == nil {
		return nil
	}
	slog.Warn("job object kill-on-close refused, keeping the job without it", "error", err)
	return setJobLimits(job, priorityLimitFlags)
}

const priorityLimitFlags = windows.JOB_OBJECT_LIMIT_PRIORITY_CLASS | windows.JOB_OBJECT_LIMIT_SCHEDULING_CLASS

// releaseJob снимает KILL_ON_JOB_CLOSE перед закрытием хэндла после штатного
// выхода главного процесса: вспомогательный процесс, ещё дописывающий файлы,
// не должен гаснуть из-за уборки лаунчера, как не гас до появления флага.
func releaseJob(job windows.Handle, path string) {
	if job == 0 {
		return
	}
	if err := setJobLimits(job, priorityLimitFlags); err != nil {
		slog.Warn("release installer job object", "path", path, "error", err)
	}
}

func setJobLimits(job windows.Handle, flags uint32) error {
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = flags
	info.BasicLimitInformation.PriorityClass = windows.BELOW_NORMAL_PRIORITY_CLASS
	info.BasicLimitInformation.SchedulingClass = backgroundSchedulingClass
	//nolint:gosec // G103: SetInformationJobObject принимает структуру только по указателю; инвариант 22 требует управлять деревом процессов установщика
	ptr := uintptr(unsafe.Pointer(&info))
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, ptr, uint32(unsafe.Sizeof(info))); err != nil {
		return fmt.Errorf("limit job object: %w", err)
	}
	return nil
}

func terminateGroup(job windows.Handle, cmd *exec.Cmd, path string) {
	if job != 0 {
		if err := windows.TerminateJobObject(job, 1); err != nil {
			slog.Warn("terminate installer group", "path", path, "error", err)
		}
		return
	}
	if err := cmd.Process.Kill(); err != nil {
		slog.Warn("kill installer", "path", path, "error", err)
	}
}

const stillActive = 259

// workerProcessAlive отвечает на вопрос "жив ли этот воркер" для восстановления
// после перезапуска лаунчера (ServiceStartup) и для отказа Retry поверх
// живого воркера: os.FindProcess на Windows всегда успешен вне зависимости
// от того, жив ли процесс, поэтому единственный надёжный способ —
// OpenProcess + GetExitCodeProcess. PROCESS_QUERY_LIMITED_INFORMATION
// специально рассчитан на то, чтобы процесс без прав администратора мог
// опросить процесс с более высоким уровнем целостности (воркер элевирован),
// в отличие от PROCESS_QUERY_INFORMATION.
//
// started is the creation time the worker recorded for itself. Windows hands
// the pid of an exited process to the next one, so a live process under that
// pid with another creation time is a stranger and the worker is gone. Zero is
// a state written before the worker recorded it: only the pid can be checked.
func workerProcessAlive(pid int, started int64) (bool, error) {
	if pid <= 0 {
		return false, nil
	}
	//nolint:gosec // G115: pid прочитан из собственного файла состояния воркера, в uint32 помещается всегда
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return false, nil
		}
		return false, fmt.Errorf("open worker process %d: %w", pid, err)
	}
	defer func() {
		if cerr := windows.CloseHandle(handle); cerr != nil {
			slog.Warn("close worker process handle", "pid", pid, "error", cerr)
		}
	}()
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false, fmt.Errorf("worker process %d exit code: %w", pid, err)
	}
	if code != stillActive || started == 0 {
		return code == stillActive, nil
	}
	created, err := processCreation(handle)
	if err != nil {
		return false, fmt.Errorf("worker process %d start time: %w", pid, err)
	}
	if created != started {
		slog.Info("worker pid now belongs to another process", "pid", pid, "recorded", started, "found", created)
		return false, nil
	}
	return true, nil
}

// ownStartTime is the creation time of this process, which the worker records
// next to its pid.
func ownStartTime() (int64, error) {
	return processCreation(windows.CurrentProcess())
}

func processCreation(handle windows.Handle) (int64, error) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return 0, fmt.Errorf("get process times: %w", err)
	}
	return creation.Nanoseconds(), nil
}

func closeGroup(job windows.Handle, path string) {
	if job == 0 {
		return
	}
	if err := windows.CloseHandle(job); err != nil {
		slog.Warn("close job object", "path", path, "error", err)
	}
}
