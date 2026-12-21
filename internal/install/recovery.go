package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"syscall"
	"time"

	"typhon/internal/library"
	"typhon/internal/platform"
)

// crashFinalizable отличает "commit() успел переименовать .partial в
// Destination до краха" от настоящего прерывания: только у первого
// Destination существует, непуст и .partial уже нет — тогда установку не
// нужно переделывать, а нужно только дорегистрировать (finding 4).
func crashFinalizable(item Installation) bool {
	if !controlled(item.Type) || item.Destination == "" {
		return false
	}
	if pathExists(item.Destination + partialSuffix) {
		return false
	}
	empty, err := dirEmpty(item.Destination)
	if err != nil || empty {
		return false
	}
	return true
}

func pathExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// spawnFinalize учтён в s.wg и работает по ctx жизни сервиса (инвариант 19),
// как spawnResumeWatcher: pre, если задан, готовит файловую систему
// (например, докатывает частично перенесённые файлы) перед тем, как
// finalize() определит исполняемый файл и зарегистрирует игру.
func (s *Service) spawnFinalize(ctx context.Context, id string, pre func(context.Context) error) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if pre != nil {
			if err := pre(ctx); err != nil {
				s.fail(id, err)
				return
			}
		}
		if err := s.finalize(ctx, id); err != nil {
			s.fail(id, err)
		}
	}()
}

// workerLiveness is what the worker's state file and process tell about an
// elevated installer: dead (no state or an exited process), alive, done, or
// unknown when the state cannot be read or the process cannot be checked.
// Unknown is its own answer: a read error must never pass for "no worker",
// because the cost of being wrong is a second installer writing into the same
// directory (retry) or the files of a live worker being deleted (dismiss).
type workerLiveness int

const (
	workerDead workerLiveness = iota
	workerAlive
	workerDone
	workerUnknown
)

func (s *Service) workerLiveness(id string) workerLiveness {
	statePath := s.workerStatePath(id)
	state, found, err := readWorkerState(statePath)
	if errors.Is(err, syscall.ENOTDIR) {
		// A component of the path is not a directory: the state directory
		// itself is gone or replaced, so there is no state file to read.
		return workerDead
	}
	if err != nil {
		slog.Error("read worker state", "id", id, "error", err)
		return workerUnknown
	}
	if !found {
		return workerDead
	}
	if state.Done {
		return workerDone
	}
	alive, err := workerProcessAlive(state.PID, state.Started)
	if err != nil {
		slog.Error("check worker process", "id", id, "pid", state.PID, "error", err)
		return workerUnknown
	}
	if alive {
		return workerAlive
	}
	return workerDead
}

// transientWorkerStatus решает судьбу записи, пережившей перезапуск лаунчера:
// os.FindProcess на Windows всегда "успешен" вне зависимости от того, жив ли
// процесс, поэтому единственный источник правды — файл состояния воркера
// (тот же, что пишет и читает runElevated) и workerProcessAlive по
// записанному в нём PID. Done=true значит, что воркер уже дописал итог
// (успех/провал/отмену) в файл до того, как лаунчер успел его прочитать —
// такую запись нельзя считать "мёртвой без результата" и подменять
// StatusInterrupted: итог должен дойти до записи так же, как если бы лаунчер
// был жив всё это время (finishResumed разбирает Done по существу). Ошибка
// чтения или проверки не превращается в "жив" по умолчанию — только
// подтверждённая жизнь или подтверждённый Done оставляют запись в работе.
//
// transientWorkerStatus keeps the two-flag view for the startup sweep, where an
// unknown state ends as an interrupted install without touching the files.
func (s *Service) transientWorkerStatus(id string) (alive, done bool) {
	l := s.workerLiveness(id)
	return l == workerAlive, l == workerDone
}

// var, не const: тесты укорачивают интервал, чтобы не ждать боевые тайминги.
var resumeWatchPollInterval = 2 * time.Second

// readWorkerStateForResume — шов для тестов: подделать транзиентный сбой
// чтения state.json другого способа нет, а переживание такого сбоя и есть
// проверяемое поведение watchResumedInstall.
var readWorkerStateForResume = readWorkerState

// spawnResumeWatcher принимает ctx от жизни сервиса: s.cancel() при
// ServiceShutdown останавливает и наблюдателя, без чего s.wg.Wait() ждал бы
// его вечно (инвариант 19).
func (s *Service) spawnResumeWatcher(ctx context.Context, id string) {
	statePath := s.workerStatePath(id)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.watchResumedInstall(ctx, id, statePath)
	}()
}

// watchResumedInstall доводит до конца установку, чей воркер пережил
// перезапуск лаунчера: снимков before/beforeEntries/shell, взятых до старта
// установщика, восстановить неоткуда, поэтому этот путь не пытается их
// подделать — только ждёт Done и передаёт результат в finishResumed.
func (s *Service) watchResumedInstall(ctx context.Context, id, statePath string) {
	ticker := time.NewTicker(resumeWatchPollInterval)
	defer ticker.Stop()
	stateReadFailures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			state, found, err := readWorkerStateForResume(statePath)
			if err != nil {
				// Воркер подменяет state.json переименованием, и на Windows
				// чтение ровно в этот момент транзиентно падает — то же, что
				// runElevated уже переживает через workerStateReadRetries.
				// Здесь цена одной такой ошибки выше: единственное чтение
				// решало судьбу установки, которую воркер на самом деле довёл
				// до конца, и пользователь видел «прервана» вместо готовой
				// игры. Сдаёмся только если чтение не проходит столько тиков
				// подряд, сколько уже признано не транзиентным сбоем.
				stateReadFailures++
				if stateReadFailures < workerStateReadRetries {
					slog.Warn("read worker state while resuming install, retrying",
						"id", id, "attempt", stateReadFailures, "error", err)
					continue
				}
				slog.Error("read worker state while resuming install", "id", id, "error", err)
				s.interruptResumed(id)
				return
			}
			stateReadFailures = 0
			if found && state.Done {
				s.finishResumed(ctx, id, state)
				return
			}
			if !found {
				s.interruptResumed(id)
				return
			}
			alive, err := workerProcessAlive(state.PID, state.Started)
			if err != nil {
				slog.Error("check worker process while resuming install", "id", id, "pid", state.PID, "error", err)
				s.interruptResumed(id)
				return
			}
			if !alive {
				s.interruptResumed(id)
				return
			}
		}
	}
}

func (s *Service) interruptResumed(id string) {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil || !active(item.Status) {
		s.mu.Unlock()
		return
	}
	item.Status = StatusInterrupted
	item.Error = errInterrupted.Error()
	if err := s.persistLocked(); err != nil {
		snap, wrapped := s.markPersistFailureLocked(item, err)
		s.mu.Unlock()
		slog.Error("persist interrupted installation", "id", id, "error", wrapped)
		platform.Emit(EventFailed, snap)
		platform.Emit(EventUpdated, snap)
		return
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("resumed installation interrupted", "id", id, "name", snap.Name)
	platform.Emit(EventUpdated, snap)
}

// finishResumed завершает установку по итогу воркера, обнаруженного живым на
// старте: сохранённый OwnedDestination подтверждает происхождение каталога.
// Без него оставляем Owned=false. Запись деинсталлятора без исходного снимка
// неизвестна, поэтому UninstallUnknown=true. Своих каталогов лаунчер здесь не
// чистит: baseline ярлыков снимался до старта установщика и не восстановим.
// Общие каталоги воркер убрал сам, и итог лежит в его state.Shell.
func (s *Service) finishResumed(ctx context.Context, id string, state workerState) {
	logPath := s.installerLogPath(id)
	defer dropInstallerLog(logPath)
	var unconfirmed error
	defer func() { s.releaseWorkerFiles(id, unconfirmed) }()
	if state.Cancelled {
		// Cancel записал маркер и оставил статус рабочим именно ради этого
		// момента: воркер подтвердил отмену через Cancelled, а не через
		// текст ошибки, и запись должна дойти до "отменено", а не до "провал".
		s.cancelResumed(ctx, id)
		return
	}
	if state.Error != "" {
		slog.Warn("resumed installer worker failed", "id", id, "error", state.Error)
		s.fail(id, errors.New(state.Error))
		return
	}
	if state.Shell != nil {
		logShellReports(id, []shellReport{*state.Shell})
	}
	snap, found := s.snapshot(id)
	if !found {
		slog.Warn("resumed installation is gone", "id", id)
		return
	}
	engine := snap.Engine
	done, logErr := installerFinished(engine, state.Code, logPath)
	if logErr != nil {
		slog.Warn("read installer log", "id", id, "path", logPath, "error", logErr)
	}
	if !done {
		failure := installerFailure(engine, state.Code, logPath)
		tail := installerLogTail(logPath)
		slog.Error("resumed silent installer failed", "id", id, "engine", string(engine),
			"code", state.Code, "log", tail, "error", withLogTail(failure, tail))
		s.fail(id, failure)
		return
	}
	chainCtx, endJob := s.adoptJob(ctx, id)
	chainErr := s.resumeChain(chainCtx, id, snap, logPath)
	switch {
	case chainErr == nil:
	case errors.Is(chainErr, errResumedCancelled):
		endJob()
		s.cancelResumed(ctx, id)
		return
	case errors.Is(chainErr, errUnavailable):
		endJob()
		slog.Info("resumed installation left the active states while its chain was continuing", "id", id, "error", chainErr)
		return
	default:
		slog.Error("resumed installer chain cannot be continued", "id", id, "error", chainErr)
		s.fail(id, chainErr)
		endJob()
		unconfirmed = chainErr
		return
	}
	endJob()
	slog.Warn("installation resumed after launcher restart, uninstall origin unknown", "id", id)
	if err := s.markResumedOwnership(id); err != nil {
		s.fail(id, err)
		return
	}
	if err := s.finalize(ctx, id); err != nil {
		s.fail(id, err)
	}
}

func (s *Service) cancelResumed(ctx context.Context, id string) {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return
	}
	err := s.markCancelledLocked(item)
	snap := snapshotOf(item)
	s.mu.Unlock()
	if err != nil {
		slog.Error("persist cancelled installation", "id", id, "error", err)
		s.notifyFinished(snap)
		return
	}
	s.spawnSweep(ctx, snap)
	s.notifyFinished(snap)
}

func (s *Service) markResumedOwnership(id string) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return nil
	}
	prevOwned, prevUninstall, prevUnknown := item.Owned, item.Uninstall, item.UninstallUnknown
	item.Owned = item.Destination != "" && samePath(item.OwnedDestination, item.Destination)
	item.UninstallUnknown = true
	item.Uninstall = library.Uninstall{}
	if err := s.persistLocked(); err != nil {
		item.Owned = prevOwned
		item.Uninstall = prevUninstall
		item.UninstallUnknown = prevUnknown
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) sweepPartial(ctx context.Context, items []Installation) {
	for _, item := range items {
		s.sweepPartialItem(ctx, item)
	}
}

// spawnSweep чистит .partial в фоне, но горутина принадлежит сервису: она учтена
// в s.wg, поэтому ServiceShutdown дожидается её, и не стартует, если сервис уже
// закрывается или ctx отменён (инвариант 19).
func (s *Service) spawnSweep(ctx context.Context, item Installation) {
	s.spawnCleanup(ctx, item, nil)
}

// spawnCleanup — spawnSweep плюс уборка Destination, если release не nil:
// резерв из holdDiscardLocked снимается на любом выходе, в том числе когда
// горутина не стартует.
func (s *Service) spawnCleanup(ctx context.Context, item Installation, release func()) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		slog.Info("skip partial sweep, service is closing", "id", item.ID)
		if release != nil {
			release()
		}
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		if ctx.Err() != nil {
			if release != nil {
				release()
			}
			return
		}
		s.sweepPartialItem(ctx, item)
		s.discardAfter(item, release)
	}()
}

// sweepPartialItem решает, можно ли стереть .partial записи, или он —
// единственная копия данных пользователя (инвариант 9). Прежние версии в
// ModeMove первым же MoveDir консумировали ContentRoot в .partial: если он уже
// пропал, а .partial ещё жив, значит крах случился между этим MoveDir и вторым,
// внутри commit() — стирать в этом случае можно только Destination (недописанный
// второй перенос), а .partial обязан быть докатан, а не стёрт. Нынешний перенос
// .partial не создаёт: на одном томе это одно переименование без него, на
// разных — копия, источник которой цел до регистрации.
func (s *Service) sweepPartialItem(ctx context.Context, item Installation) {
	partial := partialPath(&item)
	if partial == "" {
		return
	}
	release, err := s.holdWork(item)
	if err != nil {
		slog.Warn("partial cleanup deferred", "id", item.ID, "error", err)
		return
	}
	defer release()
	if _, err := os.Stat(partial); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("stat partial install", "path", partial, "error", err)
		}
		return
	}
	if item.Mode == ModeMove && !pathExists(item.ContentRoot) {
		s.recoverMovePartial(ctx, item, partial)
		return
	}
	if err := removePartialDir(partial); err != nil {
		slog.Warn("remove partial install", "path", partial, "error", err)
		return
	}
	slog.Info("removed partial install", "path", partial)
}

// recoverMovePartial докатывает Move-режим портативной установки, начатой
// прежней версией и прерванной между MoveDir(ContentRoot -> partial) и
// commit(partial -> Destination): ContentRoot уже убран, поэтому partial —
// единственная копия данных. Destination либо недописан кросс-девайсным commit() (меньше
// записей верхнего уровня — стираем и переносим заново), либо уже полная
// копия, после которой процесс умер до RemoveAll(partial) — это проверяется
// по хешу (инвариант 10), и тогда partial удаляется как дубликат. Любая
// неясность оставляет оба каталога на месте: commitExtracted откажется
// писать поверх занятого Destination, и ошибка дойдёт до UI.
func (s *Service) recoverMovePartial(ctx context.Context, item Installation, partial string) {
	slog.Info("recovering move-mode install after crash", "id", item.ID, "partial", partial)
	s.spawnFinalize(ctx, item.ID, func(ctx context.Context) error {
		if item.Destination != "" && pathExists(item.Destination) {
			full, err := sameTopLevelCount(partial, item.Destination)
			if err != nil {
				return err
			}
			if !full {
				if err := os.RemoveAll(item.Destination); err != nil {
					return fmt.Errorf("remove half-written destination: %w", err)
				}
			} else if verifyErr := verifyCopy(ctx, partial, item.Destination); verifyErr == nil {
				if err := os.RemoveAll(partial); err != nil {
					return fmt.Errorf("remove duplicate partial: %w", err)
				}
				return nil
			}
		}
		return s.commitExtracted(ctx, partial, item.Destination)
	})
}

func sameTopLevelCount(a, b string) (bool, error) {
	ea, err := os.ReadDir(a)
	if err != nil {
		return false, err
	}
	eb, err := os.ReadDir(b)
	if err != nil {
		return false, err
	}
	return len(ea) == len(eb), nil
}
