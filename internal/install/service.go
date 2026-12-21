package install

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"typhon/internal/download"
	"typhon/internal/handoffgate"
	"typhon/internal/history"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/titles"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventStarted   = "install:started"
	eventUpdated   = "install:updated"
	eventCompleted = "install:completed"
	eventFailed    = "install:failed"
	eventCancelled = "install:cancelled"
	eventRemoved   = "install:removed"

	partialSuffix    = ".partial"
	progressEpsilon  = 0.002
	rebootExitCode   = 3010
	maxSuffixAttempt = 50

	installerLogTailLimit = 8 << 10
	installerLogScanLimit = 256 << 10

	innoSuccessMarker       = "Installation process succeeded."
	innoWizardRefusedMarker = "Failed to proceed to next wizard page"
)

var installPollInterval = 2 * time.Second

var removePartialDir = os.RemoveAll

var (
	errNotFound         = uierr.New("install.not_found", "установка не найдена")
	errNoDownloads      = uierr.New("install.no_downloads", "менеджер загрузок недоступен")
	errNotCompleted     = uierr.New("install.not_completed", "загрузка ещё не завершена")
	errBusy             = uierr.New("install.busy", "установка этой загрузки уже выполняется")
	errNoDestination    = uierr.New("install.no_destination", "укажите папку установки")
	errDownloadDeleting = uierr.New("install.download_deleting", "данные этой загрузки сейчас удаляются")
	errPartialReserved  = uierr.New("install.partial_reserved", "временную папку этой установки сейчас удаляют")
	errDestNotEmpty     = uierr.New("install.dest_not_empty", "") // the only detail it takes is a suggested folder: destNotEmptyAt
	errDestUnreadable   = uierr.New("install.dest_unreadable", "не удалось проверить папку установки")
	errDestNotFolder    = uierr.New("install.dest_not_folder", "по этому пути лежит файл, а не папка")
	errDestInsideGame   = uierr.New("install.dest_inside_game", "папка внутри другой установленной игры")
	errNoFreeFolder     = uierr.New("install.no_free_folder", "не нашлось свободного имени подпапки")
	errUnknownType      = uierr.New("install.unknown_type", "тип пакета не распознан")
	errUnavailable      = uierr.New("install.unavailable", "недоступно для этой установки")
	errExternalRuns     = uierr.New("install.external_runs", "установщик запущен отдельно, дождитесь его завершения")
	errInstallerFail    = uierr.New("install.installer_failed", "установщик завершился с ошибкой")
	errInterrupted      = uierr.New("install.interrupted", "установка была прервана")
	errNoExecutable     = uierr.New("install.no_executable", "исполняемый файл не найден")
	errOutsideInstall   = uierr.New("install.outside_install", "файл находится вне папки установки")
	errEmptyInstall     = uierr.New("install.empty_install", "папка установки пуста")
	errNoLibrary        = uierr.New("install.no_library", "библиотека недоступна")
	errEmptyDestination = uierr.New("install.empty_destination", "каталог установки не задан")
	errNeedsUser        = uierr.New("install.needs_user", "этот пакет требует участия пользователя")

	// errNotStarted — вызов до ServiceStartup: контекста жизни сервиса ещё
	// нет, начинать операцию нельзя (инвариант 20). Отдельная причина, а не
	// errUnavailable: это не «недоступно для этой установки».
	errNotStarted = errors.New("install service is not started")

	// errStoreNotLoaded значит, что installations.json не удалось прочитать:
	// пустой список в памяти не отражает файл, и любая запись затёрла бы его
	// (инвариант 3).
	errStoreNotLoaded = errors.New("installations were not loaded, refusing to overwrite them")

	errInstallerNoOutput = uierr.New("install.installer_no_output", "установщик не создал файлов в папке установки")

	errInstallerNeedsInteractive = uierr.New("install.installer_needs_interactive", "установщик не поддерживает тихую установку")

	// Без кода uierr: коды — контракт с таблицей фронтенда, а текст ошибки
	// продолжения цепочки пользователь и так видит целиком.
	errChainStepUnknown      = errors.New("после перезапуска не удалось определить, какой установщик цепочки отработал")
	errChainInstallerMissing = errors.New("файл установщика цепочки не найден")

	// errInstallerNotConfirmedStopped значит, что процесс всё ещё может писать
	// в Destination: удалять каталог в этом случае нельзя (инвариант 9).
	errInstallerNotConfirmedStopped = uierr.New("install.installer_not_confirmed_stopped", "установщик не подтвердил остановку")
	errInstallerStillRunning        = uierr.New("install.installer_still_running", "установка ещё идёт в фоне: установщик с правами администратора не завершился")
	errWorkerStateUnknown           = uierr.New("install.worker_state_unknown", "не удалось проверить, завершился ли установщик с правами администратора")

	errFreeSpaceUnknown = uierr.New("install.free_space_unknown", "не удалось определить свободное место на диске")
	errNotEnoughSpace   = uierr.New("install.not_enough_space", "недостаточно места на диске")
)

type downloadSource interface {
	Get(id string) (download.Download, error)
	List() []download.Download
	DeleteData(id string) error
	StopSeeding(id string) error
	MarkImageAttempted(id string) error
}

type registrar interface {
	RegisterInstalled(ctx context.Context, g library.InstalledGame) (library.Game, error)
	RegisterEmulated(ctx context.Context, g library.InstalledImage) (library.Game, error)
	Find(id string) (library.Game, error)
	GetGames() []library.Game
	IsRunning(id string) bool
	RemoveGame(id string) error
	MarkUninstalled(id string) error
	CreateShortcut(id string) error
	BeginRemoval(id, dir string) (func(), error)
	FolderNeighbours(id string) ([]library.FolderNeighbour, error)
}

type job struct {
	cancel    context.CancelFunc
	cancelled bool
	external  bool
}

type Service struct {
	mu sync.Mutex
	// reservedPartials holds the .partial folders that are being deleted from
	// outside; no job may be registered on top of one of them.
	reservedPartials map[string]int
	movePaths        map[string]int
	fileWork         map[*Installation]struct{}
	downloadGuards   []func(download.Download) error
	settings         *settings.Service
	downloads        downloadSource
	library          registrar
	store            *store
	removals         *removalStore
	runner           runner
	// prepareRuntime готовит окружение запуска установленной игры. Поле, а
	// не прямой вызов: на macOS настоящая реализация заводит бутыль
	// CrossOver, и тесты обязаны иметь возможность её подменить — иначе
	// прогон тестов создаёт настоящие бутыли на машине разработчика.
	prepareRuntime func(ctx context.Context, installDir, executable string) error
	// releaseRuntime сносит окружение запуска вместе с файлами игры. Тоже
	// поле: настоящая реализация на macOS удаляет бутыль CrossOver.
	releaseRuntime func(installDir string) error
	// readEntries читает записи удаления. Поле, а не прямой вызов: на
	// Windows это реестр машины, и тесту нужно подставить, какие записи
	// «появились» во время установки.
	readEntries func() (map[string]uninstallEntry, error)

	items      []*Installation
	loadErr    error
	jobs       map[string]*job
	brokers    map[string]*broker
	removing   int // removals between their reservation and its release
	onFinished func(Installation)
	busy       func(gameID string) bool
	title      func(origin download.Origin) string
	release    func(releaseID string) (ReleaseIdentity, bool)
	sameGame   func(a, b string) bool
	repacker   func(releaseID string) string
	usage      func(usagestats.Event)

	historyRecorder func(history.Record) error

	roots     []string
	freeSpace func(string) (platform.StorageInfo, error)
	// sameVolume — поле, чтобы тест мог выдать две папки временного каталога
	// за разные тома: настоящих двух томов на машине разработчика нет.
	sameVolume func(a, b string) bool
	// checkDest — поле, чтобы тест мог выдать ошибку прав: на Windows папку без
	// доступа из теста не сделать.
	checkDest func(string) (destStatus, error)

	ctx     context.Context
	cancel  context.CancelFunc
	closing bool
	wg      sync.WaitGroup
}

func NewService(settingsService *settings.Service, downloads *download.Manager, lib *library.Service) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	s, err := newServiceAt(dir, settingsService)
	if err != nil {
		return nil, err
	}
	if downloads != nil {
		s.downloads = downloads
		downloads.SetOriginCheck(s.checkDownloadOrigin)
	}
	if lib != nil {
		s.library = lib
	}
	return s, nil
}

func newServiceAt(dir string, settingsService *settings.Service) (*Service, error) {
	if dir == "" {
		return nil, errors.New("installations path unavailable")
	}
	s := &Service{
		settings:  settingsService,
		store:     newStore(dir),
		removals:  newRemovalStore(dir),
		jobs:      map[string]*job{},
		brokers:   map[string]*broker{},
		freeSpace: platform.GetStorageInfo,

		sameVolume: SameVolume,
		checkDest:  destState,
	}
	s.runner = newRunner(func() string { return s.config().GamesPath })
	s.prepareRuntime = prepareRuntime
	s.releaseRuntime = releaseRuntime
	s.readEntries = readUninstallEntries
	return s, nil
}

//wails:ignore
func (s *Service) SetBusyCheck(fn func(gameID string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = fn
}

//wails:ignore
func (s *Service) SetTitleResolver(fn func(origin download.Origin) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.title = fn
}

// SetRepackerResolver сообщает установке, чьей сборкой поставлена игра. Держать
// это в библиотеке, а не смотреть в источники позже, приходится потому, что
// релиз из фида пропадает при чистке, а игра остаётся.
//
//wails:ignore
func (s *Service) SetRepackerResolver(fn func(releaseID string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repacker = fn
}

//wails:ignore
func (s *Service) SetUsageRecorder(rec func(usagestats.Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usage = rec
}

func (s *Service) recordUsage(ev usagestats.Event) {
	s.mu.Lock()
	rec := s.usage
	s.mu.Unlock()
	if rec == nil {
		return
	}
	rec(ev)
}

// installerType переводит внутренний Type в строку, ожидаемую usagestats:
// будущий Type, добавленный в model.go, обязан свестись к "unknown", а не
// молча провалить валидацию всего события в usagestats.
func installerType(t Type) string {
	switch t {
	case TypePortable, TypeArchiveZip, TypeArchive7z, TypeArchiveRar, TypeExeInstaller, TypeMsiInstaller:
		return string(t)
	default:
		return "unknown"
	}
}

func usageDurationSeconds(d time.Duration) int64 {
	if d < 0 {
		return 0
	}
	return int64(d.Seconds())
}

func (s *Service) titleOf(origin download.Origin) string {
	s.mu.Lock()
	resolve := s.title
	s.mu.Unlock()
	if resolve == nil {
		return ""
	}
	return strings.TrimSpace(resolve(origin))
}

func (s *Service) repackerOf(releaseID string) string {
	if releaseID == "" {
		return ""
	}
	s.mu.Lock()
	resolve := s.repacker
	s.mu.Unlock()
	if resolve == nil {
		return ""
	}
	return strings.TrimSpace(resolve(releaseID))
}

func (s *Service) nameFor(d download.Download) string {
	if title := s.titleOf(d.Origin); title != "" {
		return title
	}
	return gameTitle(d.Name)
}

func (s *Service) config() settings.Settings {
	if s.settings == nil {
		return settings.Defaults()
	}
	return s.settings.GetSettings()
}

func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

// ServiceStartup runs the startup at once, or after the old launcher has
// exited when this one is the successor of a seamless update.
func (s *Service) ServiceStartup(ctx context.Context, opts application.ServiceOptions) error {
	return handoffgate.Startup(ctx, "install", func() error { return s.startService(ctx, opts) })
}

func (s *Service) startService(ctx context.Context, _ application.ServiceOptions) error {
	s.mu.Lock()
	s.ctx, s.cancel = context.WithCancel(ctx)
	staleItems := make([]Installation, 0, 4)
	stored, err := s.store.load()
	if err != nil {
		s.loadErr = err
		cancel := s.cancel
		s.cancel = nil
		s.mu.Unlock()
		cancel()
		return err
	}
	s.loadErr = nil
	// The journal is read before any removal can add to it; an unreadable one
	// stays on disk untouched and every removal that deletes files refuses
	// with install.removals_unreadable until it can be read.
	pendingRemovals, err := s.removals.load()
	if err != nil {
		slog.Error("pending removals unreadable", "error", err)
	}
	resume := make([]string, 0, 2)
	toFinalize := make([]string, 0, 2)
	waitingDownloads := make([]string, 0, 2)
	for _, rec := range stored {
		item := rec
		wasTransient := transient(item.Status)
		if wasTransient && external(item.Type) {
			// Записи прошлых версий держат здесь размер раздачи: установленный
			// размер внешнего установщика заранее неизвестен.
			item.BytesTotal = 0
		}
		if wasTransient {
			var alive, done bool
			// Ручная установка под UAC тоже идёт через воркер, но продолжить её
			// нельзя: снимки каталогов и ярлыков «до» остались в памяти умершего
			// лаунчера, без них не найти, куда мастер положил игру. Запись
			// помечается прерванной, а живой воркер всё равно не даст повторить
			// установку поверх себя (Retry проверяет его через transientWorkerStatus).
			if runsSilently(item) || !external(item.Type) {
				alive, done = s.transientWorkerStatus(item.ID)
			}
			switch {
			case alive || done:
				resume = append(resume, item.ID)
				slog.Info("installation worker still running, resuming", "id", item.ID, "name", item.Name)
			case crashFinalizable(item):
				// .partial уже нет, Destination заполнен: commit() успел
				// переименовать каталог до аварийного завершения, и запись
				// осталась без регистрации в library, а не без файлов
				// (finding 4) — StatusInterrupted здесь означал бы, что
				// пользователь потерял уже установленную игру.
				item.Status = StatusVerifying
				toFinalize = append(toFinalize, item.ID)
				slog.Info("installation committed before crash, finalizing", "id", item.ID, "name", item.Name)
			default:
				item.Status = StatusInterrupted
				item.Error = errInterrupted.Error()
				slog.Info("installation interrupted", "id", item.ID, "name", item.Name)
			}
		}
		if wasTransient && item.Destination != "" {
			staleItems = append(staleItems, item)
		}
		if item.Status == StatusWaitingForUser && item.DownloadID != "" && item.Destination == "" {
			waitingDownloads = append(waitingDownloads, item.DownloadID)
		}
		s.items = append(s.items, &item)
	}
	if err := s.persistLocked(); err != nil {
		cancel := s.cancel
		s.cancel = nil
		s.mu.Unlock()
		cancel()
		return err
	}
	s.mu.Unlock()

	s.wg.Add(1)
	//nolint:contextcheck // ctx унаследован от s.ctx (жизненный цикл сервиса, инварианты 19-20) через baseContext(); contextcheck не видит связь через поле структуры
	go func() {
		defer s.wg.Done()
		base, err := s.baseContext()
		if err != nil {
			// Недостижимо: s.ctx выставлен несколькими строками выше в этом же
			// вызове и никогда не сбрасывается обратно в nil. Обрабатываем
			// честно на случай, если это перестанет быть так.
			slog.Error("startup sweep: service context unavailable", "error", err)
			return
		}
		s.sweepPartial(base, staleItems)
		s.sweepRemovals(pendingRemovals)
		if err := s.releaseOrphanedWaiting(base, waitingDownloads); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("release installs of downloads removed earlier", "error", err)
		}
		s.resumeImageInstalls(base)
	}()

	base, err := s.baseContext()
	if err != nil {
		return err
	}
	for _, id := range resume {
		//nolint:contextcheck // ctx унаследован от s.ctx (жизненный цикл сервиса, инварианты 19-20) через baseContext(), тот же приём, что spawnLocked уже использует для job-контекстов; contextcheck не видит связь через поле структуры
		s.spawnResumeWatcher(base, id)
	}
	for _, id := range toFinalize {
		//nolint:contextcheck // тот же приём, что и для spawnResumeWatcher выше
		s.spawnFinalize(base, id, nil)
	}
	return nil
}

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
		emit(eventFailed, snap)
		emit(eventUpdated, snap)
		return
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("resumed installation interrupted", "id", id, "name", snap.Name)
	emit(eventUpdated, snap)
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

func (s *Service) ServiceShutdown() error {
	if !handoffgate.Stopping("install") {
		return nil
	}
	s.mu.Lock()
	s.closing = true
	cancel := s.cancel
	for _, j := range s.jobs {
		j.cancel()
	}
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.loadErr != nil {
		// Без старта список не читался (startService ставит ctx до чтения), а
		// при ошибке чтения ServiceStartup уже её вернул: сохранять нечего, файл
		// на диске остаётся единственной копией данных пользователя.
		return nil
	}
	return s.persistLocked()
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

func (s *Service) findLocked(id string) *Installation {
	for _, item := range s.items {
		if item.ID == id {
			return item
		}
	}
	return nil
}

// errPersistPrefix — единый текст для пользователя поверх любой причины
// отказа persist (инвариант 28): каталог занят антивирусом, диск полон, нет
// прав — деталь остаётся в %w, но заголовок один и тот же везде.
const errPersistPrefix = "не удалось сохранить состояние установки"

func wrapPersistError(err error) error {
	return fmt.Errorf("%s: %w", errPersistPrefix, err)
}

func (s *Service) persistLocked() error {
	if err := s.persistNowLocked(); err != nil {
		slog.Error("persist installations", "error", err)
		return err
	}
	return nil
}

// markPersistFailureLocked переводит запись в StatusFailed с текстом ошибки
// persist: используется там, где вызывающий код сам не возвращает ошибку
// наверх (событийные обработчики без родного "return err" — сработавший
// таймер, воркер, довершающий себя после перезапуска), и единственный канал
// до UI — сама запись и её событие (инвариант 5).
func (s *Service) markPersistFailureLocked(item *Installation, err error) (Installation, error) {
	wrapped := wrapPersistError(err)
	item.Status = StatusFailed
	item.Error = wrapped.Error()
	return snapshotOf(item), wrapped
}

func (s *Service) persistNowLocked() error {
	if s.ctx == nil {
		// Сервис не стартовал (старт преемника отложен): список не читался, и
		// то, что в памяти, — не список пользователя.
		return fmt.Errorf("%w: %w", errStoreNotLoaded, errNotStarted)
	}
	if s.loadErr != nil {
		return fmt.Errorf("%w: %w", errStoreNotLoaded, s.loadErr)
	}
	items := make([]Installation, 0, len(s.items))
	for _, item := range s.items {
		items = append(items, snapshotOf(item))
	}
	return s.store.save(items)
}

func (s *Service) snapshot(id string) (Installation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.findLocked(id)
	if item == nil {
		return Installation{}, false
	}
	return snapshotOf(item), true
}

func (s *Service) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

func (s *Service) List() []Installation {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Installation, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, snapshotOf(item))
	}
	return out
}

func (s *Service) InspectDownload(downloadID string) (PlanInfo, error) {
	d, err := s.completedDownload(downloadID)
	if err != nil {
		return PlanInfo{}, err
	}
	base, err := s.baseContext()
	if err != nil {
		return PlanInfo{}, err
	}
	source, err := sourceDir(d)
	if err != nil {
		return PlanInfo{}, err
	}
	plan, err := Inspect(base, source)
	if err != nil {
		return PlanInfo{}, err
	}
	cfg := s.config()
	name := s.nameFor(d)
	if ownDestination(plan.Type, plan.Silent) || plan.Type == TypeUnknown {
		plan.Destination, err = s.proposeDestinationFor(cfg, name)
		if err != nil {
			return PlanInfo{}, err
		}
	}
	free, err := s.freeBytes(volumeTarget(plan.Destination, cfg.GamesPath))
	if err != nil {
		return PlanInfo{}, err
	}
	mode := ""
	if plan.Type == TypePortable {
		mode, err = resolveMode("", d, plan.ContentRoot)
		if err != nil {
			return PlanInfo{}, err
		}
	}
	same := plan.Destination != "" && s.sameVolume(plan.ContentRoot, plan.Destination)
	return PlanInfo{
		Plan:          plan,
		DownloadID:    d.ID,
		Name:          name,
		RequiredBytes: spaceNeeded(plan, mode, same),
		FreeBytes:     free,
		Seeding:       d.Seeding,
		Mode:          mode,
		SameVolume:    same,
		Roots:         cfg.GamesRoots(),
	}, nil
}

func (s *Service) Start(downloadID string, opts StartOptions) (Installation, error) {
	d, err := s.completedDownload(downloadID)
	if err != nil {
		return Installation{}, err
	}
	opts = withImageOrigin(opts, d.Origin)
	if err := checkImageOptions(opts); err != nil {
		return Installation{}, err
	}
	if err := s.checkImageInstall(d.Origin, opts.Platform); err != nil {
		return Installation{}, err
	}

	s.mu.Lock()
	for _, item := range s.items {
		if item.DownloadID == downloadID && active(item.Status) {
			s.mu.Unlock()
			return Installation{}, errBusy
		}
	}
	s.mu.Unlock()

	base, err := s.baseContext()
	if err != nil {
		return Installation{}, err
	}
	source, err := sourceDir(d)
	if err != nil {
		return Installation{}, err
	}
	plan, err := inspectSource(base, source, opts.Platform)
	if err != nil {
		return Installation{}, err
	}
	if opts.Type != "" && opts.Platform == "" {
		plan.Type = opts.Type
	}
	manual := false
	if installer := strings.TrimSpace(opts.InstallerPath); installer != "" && !samePath(installer, plan.InstallerPath) {
		info, err := os.Stat(installer)
		if err != nil || info.IsDir() {
			return Installation{}, errNoExecutable
		}
		kind := plan.Type
		if !external(kind) {
			kind = TypeExeInstaller
		}
		if err := fillInstallerPlan(&plan, kind, installer); err != nil {
			return Installation{}, err
		}
		manual = true
	}
	if plan.Type == TypeUnknown {
		return Installation{}, errUnknownType
	}
	if external(plan.Type) && plan.InstallerPath == "" {
		return Installation{}, errNoExecutable
	}

	mode := ""
	if takesSource(plan.Type, plan.ArchivePath) {
		mode, err = resolveMode(opts.Mode, d, plan.ContentRoot)
		if err != nil {
			return Installation{}, err
		}
	}

	name := strings.TrimSpace(opts.Title)
	if name == "" {
		name = s.nameFor(d)
	}
	item := &Installation{
		ID:              newID(),
		DownloadID:      d.ID,
		Name:            name,
		Type:            plan.Type,
		Status:          StatusPending,
		SourcePath:      plan.SourcePath,
		ContentRoot:     plan.ContentRoot,
		InstallerPath:   plan.InstallerPath,
		ExtraInstallers: plan.ExtraInstallers,
		ManualInstaller: manual,
		WorkingDir:      plan.WorkingDir,
		Engine:          plan.Engine,
		Silent:          plan.Silent,
		ArchivePath:     plan.ArchivePath,
		BytesTotal:      progressTotal(plan.Type, plan),
		Origin:          d.Origin,
		Unattended:      opts.Unattended,
		SkipRegister:    opts.SkipRegister,
		Platform:        opts.Platform,
		Cover:           opts.Cover,
		StartedAt:       time.Now(),
	}

	requested := opts.Destination
	if plan.Type == TypeImage {
		if err := s.checkImageNew(*item); err != nil {
			return Installation{}, err
		}
		requested, err = s.imageDestination(s.config(), opts.Destination, opts.Platform, name)
		if err != nil {
			return Installation{}, err
		}
	}
	if ownDestination(plan.Type, plan.Silent) {
		dest, err := cleanDestination(requested)
		if err != nil {
			return Installation{}, err
		}
		item.Destination = dest
		release, err := s.holdWork(*item)
		if err != nil {
			return Installation{}, err
		}
		defer release()
		if s.insideGame(dest) {
			return Installation{}, fmt.Errorf("%w: %s", errDestInsideGame, dest)
		}
		item.Owned = controlled(plan.Type)
		s.mu.Lock()
		err = s.startBlockedLocked(item, downloadID)
		s.mu.Unlock()
		if err != nil {
			return Installation{}, err
		}
		need := spaceNeeded(plan, mode, s.sameVolume(plan.ContentRoot, dest))
		if err := s.checkSpace(item.Destination, need); err != nil {
			return Installation{}, err
		}
		if err := s.prepareDestination(dest, item.Name); err != nil {
			return Installation{}, err
		}
	}
	if takesSource(plan.Type, plan.ArchivePath) {
		item.Mode = mode
	}

	s.mu.Lock()
	if err := s.startBlockedLocked(item, downloadID); err != nil {
		s.mu.Unlock()
		return Installation{}, err
	}
	s.items = append(s.items, item)
	if err := s.claimLocked(item, d.Destination); err != nil {
		s.items = s.items[:len(s.items)-1]
		s.mu.Unlock()
		return Installation{}, err
	}
	if err := s.persistLocked(); err != nil {
		s.items = s.items[:len(s.items)-1]
		s.mu.Unlock()
		return Installation{}, wrapPersistError(err)
	}
	snap := snapshotOf(item)
	if err := s.spawnLocked(item.ID); err != nil {
		// Запись уже записана как Pending: её подхватит Retry или следующий
		// ServiceStartup — то же состояние, что и после падения процесса
		// между persistLocked и стартом job.
		s.mu.Unlock()
		slog.Error("spawn install job right after starting it", "id", item.ID, "error", err)
		return Installation{}, err
	}
	s.mu.Unlock()

	s.rememberInstallRoot(snap.Destination)
	slog.Info("install started", "id", item.ID, "name", item.Name, "type", item.Type, "mode", item.Mode)
	emit(eventStarted, snap)
	s.recordUsage(usagestats.Event{
		Type:      usagestats.TypeInstallStarted,
		Timestamp: time.Now(),
		Properties: usagestats.Properties{
			GameID:        snap.Origin.GameID,
			InstallerType: installerType(snap.Type),
		},
	})
	emit(eventUpdated, snap)
	return snap, nil
}

// inspectSource keeps the two ways of reading a download apart: a console means
// the download is an image whatever it looks like.
func inspectSource(ctx context.Context, source, console string) (Plan, error) {
	if console != "" {
		return InspectImage(ctx, source, console)
	}
	return Inspect(ctx, source)
}

func (s *Service) startBlockedLocked(item *Installation, downloadID string) error {
	if s.closing {
		return errUnavailable
	}
	for _, existing := range s.items {
		if active(existing.Status) && (existing.DownloadID == downloadID || (item.Destination != "" && samePath(existing.Destination, item.Destination))) {
			return errBusy
		}
	}
	return nil
}

func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if !active(item.Status) {
		s.mu.Unlock()
		return errUnavailable
	}
	j := s.jobs[id]
	if j != nil && j.external {
		s.mu.Unlock()
		return errExternalRuns
	}
	if j != nil {
		j.cancelled = true
		j.cancel()
		s.mu.Unlock()
		return nil
	}
	// Нет job — либо запись подхвачена после перезапуска (воркер жив, но
	// s.jobs для неё никогда не заводился), либо воркер уже мёртв. Проверка и
	// решение — под тем же захватом, что статус (инвариант 17): без этого UI
	// сказал бы "отменено" над установщиком, который продолжает писать.
	if l := s.workerLiveness(id); l == workerAlive || l == workerUnknown {
		// Unknown counts as alive here: a cancel marker is harmless for a dead
		// worker, while "cancelled" over a live one would be a lie.
		err := writeWorkerCancel(s.workerCancelPath(id))
		s.mu.Unlock()
		return err
	}

	err := s.markCancelledLocked(item)
	snap := snapshotOf(item)
	var release func()
	if err == nil {
		release = s.holdDiscardLocked(item)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	// Сам Cancel уже состоялся выше: подметание .partial — это уборка после
	// него, а не его часть, поэтому недоступный контекст сервиса отменяет
	// только уборку (инвариант 20), а не результат Cancel.
	if base, err := s.baseContext(); err != nil {
		slog.Warn("skip partial sweep after cancel, service not started", "id", snap.ID, "error", err)
		if release != nil {
			release()
		}
	} else {
		s.spawnCleanup(base, snap, release)
	}
	s.notifyFinished(snap)
	return nil
}

func (s *Service) ConfirmExecutable(id, executable string) error {
	executable = strings.TrimSpace(executable)
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if item.Status != StatusWaitingForUser {
		s.mu.Unlock()
		return errUnavailable
	}
	destination := item.Destination
	kind := item.Type
	s.mu.Unlock()

	if err := validExecutable(executable, destination, kind); err != nil {
		return err
	}

	// ConfirmExecutable приходит из интерфейса и своего контекста не имеет:
	// берём контекст жизни сервиса, чтобы завершение установки обрывалось
	// вместе с ним, а не висело после закрытия лаунчера. Контекст берётся до
	// захвата записи: после него отказаться от завершения уже нельзя.
	confirmCtx, ctxErr := s.baseContext()
	if ctxErr != nil {
		return ctxErr
	}

	// Запись захватывается под тем же замком, что и повторная проверка статуса
	// (инвариант 17): StatusVerifying второй вызов уже не пропустит, поэтому
	// complete выполняет ровно один.
	s.mu.Lock()
	item = s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if item.Status != StatusWaitingForUser {
		s.mu.Unlock()
		return errUnavailable
	}
	prevStatus, prevExecutable, prevDestination := item.Status, item.Executable, item.Destination
	item.Status = StatusVerifying
	item.Executable = executable
	if item.Destination == "" {
		item.Destination = filepath.Dir(executable)
	}
	if err := s.persistLocked(); err != nil {
		item.Status = prevStatus
		item.Executable = prevExecutable
		item.Destination = prevDestination
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("install executable confirmed", "id", id, "executable", executable)
	emit(eventUpdated, snap)

	if err := s.complete(confirmCtx, id); err != nil {
		s.fail(id, err)
		return err
	}
	return nil
}

func (s *Service) Retry(id string) error {
	return s.retry(id, false)
}

// RetryInteractive повторяет упавшую установку внешним установщиком без ключей
// тишины: пользователь проходит мастер сам. Выбор запоминается в записи, и
// обычный Retry или перезапуск лаунчера его не сбрасывают.
func (s *Service) RetryInteractive(id string) error {
	return s.retry(id, true)
}

func (s *Service) retry(id string, forceInteractive bool) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if !retryable(item.Status) || s.jobs[id] != nil || s.closing {
		s.mu.Unlock()
		return errUnavailable
	}
	if s.usedByOtherLocked(item) != nil {
		s.mu.Unlock()
		return errBusy
	}
	if forceInteractive && (!external(item.Type) || item.Status == StatusCancelled) {
		s.mu.Unlock()
		return errUnavailable
	}
	interactive := item.Interactive || forceInteractive
	base, err := s.baseLocked()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	// Проверка и решение — под одним и тем же захватом (инвариант 17): статус
	// мог стать retryable по устаревшему прочтению (воркер, о котором
	// ServiceStartup не успел узнать, ещё пишет по тем же детерминированным
	// путям state/spec/cancel), и вызвать retry поверх него — поднять второго
	// воркера на то же место.
	switch s.workerLiveness(id) {
	case workerAlive:
		s.mu.Unlock()
		return errInstallerStillRunning
	case workerUnknown:
		s.mu.Unlock()
		return errWorkerStateUnknown
	}
	if s.moveBlocksLocked(item) {
		s.mu.Unlock()
		return library.ErrGameMoving
	}
	if crashFinalizable(snapshotOf(item)) {
		// Тот же случай, что и в ServiceStartup (finding 4): .partial уже
		// нет, Destination заполнен — файлы на месте, не хватает только
		// регистрации. Запускать распаковку заново означало бы упасть на
		// errDestExists поверх уже установленной игры.
		prevStatus, prevError := item.Status, item.Error
		item.Status = StatusVerifying
		item.Error = ""
		if err := s.persistLocked(); err != nil {
			item.Status = prevStatus
			item.Error = prevError
			s.mu.Unlock()
			return wrapPersistError(err)
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		s.spawnFinalize(base, id, nil)
		slog.Info("install retried, finalizing already-committed install", "id", id, "name", snap.Name)
		emit(eventUpdated, snap)
		return nil
	}
	downloadID := item.DownloadID
	kind := item.Type
	installer := item.InstallerPath
	manual := item.ManualInstaller
	destination := item.Destination
	title := item.Name
	storedMode := item.Mode
	console := item.Platform
	refused := snapshotOf(item)
	s.mu.Unlock()

	if err := s.checkImageInstall(refused.Origin, console); err != nil {
		return err
	}
	d, err := s.completedDownload(downloadID)
	if err != nil {
		return err
	}
	source, err := sourceDir(d)
	if err != nil {
		return err
	}
	plan, err := inspectSource(base, source, console)
	if err != nil {
		return err
	}
	mode := storedMode
	switch {
	case takesSource(kind, plan.ArchivePath):
		mode, err = resolveMode(storedMode, d, plan.ContentRoot)
		if err != nil {
			return err
		}
	case kind == TypeImage:
		mode = ""
	}
	placeImage := kind == TypeImage && destination == ""
	if placeImage {
		destination, err = s.placeRefusedImage(refused, plan, mode)
		if err != nil {
			return err
		}
	}

	// Установщик, выбранный пользователем вручную, переживает повтор вместе со
	// своим движком; автоматический выбор берётся из свежего плана, иначе запись
	// прошлой версии лаунчера навсегда останется с неверным файлом.
	engine := plan.Engine
	extras := plan.ExtraInstallers
	if external(kind) && manual && installer != "" && !samePath(installer, plan.InstallerPath) {
		engine, err = DetectEngine(installer)
		if err != nil {
			return err
		}
		extras = nil
	} else if external(kind) {
		installer = plan.InstallerPath
	}
	if external(kind) && installer == "" {
		return errNoExecutable
	}
	silent := supportsSilent(engine) && !interactive
	if external(kind) && silent && destination == "" {
		destination, err = s.proposeDestinationFor(s.config(), title)
		if err != nil {
			return err
		}
		if destination == "" {
			return errNoDestination
		}
	}

	// Первая проверка шла до разбора загрузки, и за это время запись мог занять
	// другой вызов: статус перечитывается и меняется под одним захватом
	// (инвариант 17), иначе каждый из параллельных повторов запустит установщик.
	s.mu.Lock()
	item = s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if !retryable(item.Status) || s.jobs[id] != nil || s.closing {
		s.mu.Unlock()
		return errUnavailable
	}
	if s.usedByOtherLocked(item) != nil {
		s.mu.Unlock()
		return errBusy
	}
	if placeImage {
		if err := s.startBlockedLocked(&Installation{Destination: destination}, downloadID); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	switch s.workerLiveness(id) {
	case workerAlive:
		s.mu.Unlock()
		return errInstallerStillRunning
	case workerUnknown:
		s.mu.Unlock()
		return errWorkerStateUnknown
	}
	// Итог прошлого прогона убирается до записи Pending: смерть лаунчера между
	// ними оставила бы запись в работе рядом с чужим Done, который
	// ServiceStartup принял бы за итог нового воркера.
	if err := removeWorkerFiles(s.workerFiles(id)...); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("не удалось убрать файлы предыдущего запуска установщика: %w", err)
	}
	prev := *item
	item.Status = StatusPending
	item.Error = ""
	item.Progress = 0
	item.BytesDone = 0
	item.CurrentFile = ""
	item.Executable = ""
	item.Candidates = nil
	item.CompletedAt = nil
	item.SourcePath = plan.SourcePath
	if controlled(item.Type) {
		item.ContentRoot = plan.ContentRoot
		item.ArchivePath = plan.ArchivePath
		item.BytesTotal = progressTotal(item.Type, plan)
		if item.Type == TypePortable || item.Type == TypeImage {
			item.Mode = mode
		}
	}
	if placeImage {
		item.Destination = destination
		item.Owned = true
	}
	if external(item.Type) {
		item.InstallerPath = installer
		item.ExtraInstallers = extras
		item.WorkingDir = filepath.Dir(installer)
		item.Engine = engine
		item.Silent = silent
		item.Interactive = interactive
		item.BytesTotal = progressTotal(item.Type, plan)
		switch {
		case item.Silent:
			item.Destination = destination
		case interactive:
			// Мастер сам выбирает папку: каталог тихой попытки не годится.
			item.Destination = ""
			item.Unattended = false
		}
	}
	if err := s.claimLocked(item, d.Destination); err != nil {
		*item = prev
		s.mu.Unlock()
		return err
	}
	if err := s.persistLocked(); err != nil {
		*item = prev
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()

	s.sweepPartialItem(base, snap)

	s.mu.Lock()
	claimed := s.findLocked(id)
	if claimed == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if claimed.Status != StatusPending || s.closing {
		// Пока шла уборка, запись отменили или сервис закрылся: запускать нечего.
		s.mu.Unlock()
		return errUnavailable
	}
	if err := s.spawnLocked(id); err != nil {
		s.mu.Unlock()
		slog.Error("spawn install job right after retrying it", "id", id, "error", err)
		return err
	}
	s.mu.Unlock()

	slog.Info("install retried", "id", id, "name", snap.Name)
	emit(eventUpdated, snap)
	return nil
}

func (s *Service) Dismiss(id string) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return errNotFound
	}
	if active(item.Status) || s.jobs[id] != nil {
		s.mu.Unlock()
		return errUnavailable
	}
	snap := snapshotOf(item)
	// Файлы убираются до записи из списка: отказ оставляет запись на месте, и
	// пользователь повторяет Dismiss, а не получает ошибку над уже исчезнувшей
	// записью. Воркер, который ещё жив, свои файлы не теряет.
	switch s.workerLiveness(id) {
	case workerAlive:
		slog.Warn("keep the files of a dismissed install, its worker is still running", "id", id)
	case workerUnknown:
		// Neither "dead" nor "alive" can be told: dropping the record would
		// hide an installer that may still be writing, so the dismiss waits.
		s.mu.Unlock()
		return errWorkerStateUnknown
	default:
		if err := removeWorkerFiles(append(s.workerFiles(id), s.installerLogPath(id))...); err != nil {
			s.mu.Unlock()
			return fmt.Errorf("не удалось убрать файлы установки: %w", err)
		}
	}
	idx := slices.Index(s.items, item)
	s.items = slices.Delete(s.items, idx, idx+1)
	if err := s.persistLocked(); err != nil {
		s.items = slices.Insert(s.items, idx, item)
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	release := s.holdDiscardLocked(item)
	s.mu.Unlock()

	// Сам Dismiss уже состоялся выше: подметание .partial — уборка после
	// него, а не его часть (та же логика, что и в Cancel).
	if base, err := s.baseContext(); err != nil {
		slog.Warn("skip partial sweep after dismiss, service not started", "id", id, "error", err)
		if release != nil {
			release()
		}
	} else {
		s.spawnCleanup(base, snap, release)
	}
	slog.Info("install dismissed", "id", id)
	emit(eventRemoved, RemovedEvent{ID: id})
	return nil
}

func (s *Service) DeleteDownloadData(downloadID string) error {
	if s.downloads == nil {
		return errNoDownloads
	}
	return s.downloads.DeleteData(downloadID)
}

//wails:ignore
func (s *Service) SetOnFinished(fn func(Installation)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onFinished = fn
}

func (s *Service) notifyFinished(item Installation) {
	s.mu.Lock()
	notify := s.onFinished
	if notify == nil || s.closing {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		notify(item)
	}()
}

//wails:ignore
func (s *Service) HandleDownloadCompleted(d download.Download) {
	if d.Origin.Purpose != download.PurposeRelease {
		return
	}
	// Всё, что не дошло до Start, обязано снять брокера здесь: установка,
	// ради которой его поднимали, уже не начнётся, а держать ради неё процесс
	// с правами администратора до выхода из лаунчера нельзя.
	started := false
	defer func() {
		if !started {
			s.DropBroker(d.ID)
		}
	}()
	if d.Origin.Platform != "" {
		s.installImageDownload(d)
		return
	}
	if !autoInstallFor(d, s.config().AutoInstall) {
		return
	}
	info, err := s.InspectDownload(d.ID)
	if err != nil {
		slog.Warn("auto install inspect", "id", d.ID, "error", err)
		return
	}
	if !info.Plan.CanAutoInstall || !ownDestination(info.Plan.Type, info.Plan.Silent) {
		slog.Info("auto install skipped", "id", d.ID, "type", info.Plan.Type)
		return
	}
	// FreeBytes == 0 не отличается от любого другого значения ниже
	// RequiredBytes: freeBytes (ниже по файлу) пробрасывает ошибку получения
	// свободного места отдельно и никогда не подменяет её нулём, поэтому
	// нулевой результат здесь всегда означает "том забит под ноль", а не
	// "неизвестно". Проверка на FreeBytes > 0 глушила именно этот случай.
	if info.RequiredBytes > 0 && info.FreeBytes < info.RequiredBytes {
		slog.Warn("auto install skipped, not enough space", "id", d.ID,
			"required", info.RequiredBytes, "free", info.FreeBytes)
		return
	}
	item, err := s.Start(d.ID, StartOptions{Destination: info.Plan.Destination, Type: info.Plan.Type})
	if err != nil {
		slog.Warn("auto install", "id", d.ID, "error", err)
		return
	}
	started = true
	slog.Info("auto install started", "id", item.ID, "download", d.ID, "name", item.Name)
}

func (s *Service) completedDownload(id string) (download.Download, error) {
	if s.downloads == nil {
		return download.Download{}, errNoDownloads
	}
	d, err := s.downloads.Get(id)
	if err != nil {
		return download.Download{}, err
	}
	if d.Status != download.StatusCompleted {
		return download.Download{}, errNotCompleted
	}
	if d.Deleting() {
		return download.Download{}, errDownloadDeleting
	}
	return d, nil
}

// claimLocked is the last step of registering a job, taken once the item is
// visible to s.items: DeleteData claims its download before it asks the guard,
// so either the guard sees this item or this check sees the claim.
func (s *Service) claimLocked(item *Installation, originalDestination string) error {
	if s.moveBlocksLocked(item) {
		return library.ErrGameMoving
	}
	if item.Destination != "" && s.partialReservedLocked(item.Destination+partialSuffix) {
		return errPartialReserved
	}
	d, err := s.downloads.Get(item.DownloadID)
	if err != nil {
		return err
	}
	if d.Deleting() {
		return errDownloadDeleting
	}
	if d.Destination != originalDestination {
		return library.ErrGameMoving
	}
	return nil
}

// baseLocked отдаёт контекст жизни сервиса. До ServiceStartup (и в тестах,
// которые его не вызывают) годного контекста нет: вызывающий обязан
// отказаться от операции или не стартовать горутину, а не подставлять
// context.Background(), который ServiceShutdown никогда не отменит
// (инвариант 20). Требует удержания s.mu вызывающим.
func (s *Service) baseLocked() (context.Context, error) {
	if s.ctx == nil {
		return nil, errNotStarted
	}
	return s.ctx, nil
}

func (s *Service) baseContext() (context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.baseLocked()
}

// spawnLocked отказывается стартовать job, если сервис ещё не запущен
// (инвариант 20): без s.ctx горутина получила бы контекст, который
// ServiceShutdown не может отменить, и s.wg.Wait() рисковал бы зависнуть
// в ожидании job'а, живущего дольше самого сервиса.
func (s *Service) spawnLocked(id string) error {
	base, err := s.baseLocked()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(base)
	s.jobs[id] = &job{cancel: cancel}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.endJob(id)
		s.run(ctx, id)
	}()
	return nil
}

func (s *Service) endJob(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.jobs[id]; j != nil {
		j.cancel()
		delete(s.jobs, id)
	}
}

func (s *Service) setExternal(id string, running bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.jobs[id]; j != nil {
		j.external = running
	}
}

func (s *Service) setStatus(id string, status Status) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil || item.Status == status {
		s.mu.Unlock()
		return nil
	}
	prev := item.Status
	item.Status = status
	if err := s.persistLocked(); err != nil {
		item.Status = prev
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	emit(eventUpdated, snap)
	return nil
}

func (s *Service) updateProgress(id string, p Progress) {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return
	}
	next := ratio(p.BytesDone, p.BytesTotal)
	// Directory size is an estimate, not confirmation that setup has exited.
	if item.Status == StatusInstalling && next > 0.99 {
		next = 0.99
	}
	moved := math.Abs(next-item.Progress) >= progressEpsilon ||
		p.CurrentFile != item.CurrentFile ||
		(p.BytesTotal <= 0 && p.BytesDone != item.BytesDone)
	if !moved {
		s.mu.Unlock()
		return
	}
	item.Progress = next
	item.BytesDone = p.BytesDone
	if p.BytesTotal > 0 {
		item.BytesTotal = p.BytesTotal
	}
	item.CurrentFile = p.CurrentFile
	snap := snapshotOf(item)
	s.mu.Unlock()
	emit(eventUpdated, snap)
}

func (s *Service) markCancelledLocked(item *Installation) error {
	item.Status = StatusCancelled
	item.Error = ""
	item.Progress = 0
	item.CurrentFile = ""
	if err := s.persistLocked(); err != nil {
		snap, wrapped := s.markPersistFailureLocked(item, err)
		slog.Error("persist cancelled installation", "id", item.ID, "error", err)
		emit(eventFailed, snap)
		emit(eventUpdated, snap)
		return wrapped
	}
	snap := snapshotOf(item)
	slog.Info("install cancelled", "id", item.ID, "name", item.Name)
	emit(eventCancelled, snap)
	emit(eventUpdated, snap)
	return nil
}

func (s *Service) fail(id string, cause error) {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return
	}
	j := s.jobs[id]
	// errInstallerNotConfirmedStopped переживает и j.cancelled, и s.closing:
	// установщик мог не остановиться именно потому, что пользователь отменил
	// или лаунчер закрывается, и в обоих случаях запись обязана остаться в
	// состоянии "каталог занят", а не превратиться в чистое "отменено, ничего
	// нет" — это и есть тот дефолт, который прячет живой процесс от UI.
	switch {
	case errors.Is(cause, errInstallerNotConfirmedStopped):
		item.Status = StatusFailed
		item.Error = cause.Error()
		if err := s.persistLocked(); err != nil {
			slog.Error("persist failed installation", "id", id, "error", err)
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		slog.Error("install failed, installer still running", "id", id, "name", snap.Name, "error", cause)
		emit(eventFailed, snap)
		s.recordUsage(usagestats.Event{
			Type:      usagestats.TypeInstallFailed,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          snap.Origin.GameID,
				InstallerType:   installerType(snap.Type),
				DurationSeconds: usageDurationSeconds(time.Since(snap.StartedAt)),
				ErrorCode:       usagestats.Classify(cause),
			},
		})
		emit(eventUpdated, snap)
		s.notifyFinished(snap)
		s.recordInstallFailure(id, snap, cause)
	case j != nil && j.cancelled:
		// пользовательская отмена — не провал, событие install_failed не шлём
		err := s.markCancelledLocked(item)
		snap := snapshotOf(item)
		var release func()
		if err == nil {
			release = s.holdDiscardLocked(item)
		}
		s.mu.Unlock()
		if err != nil {
			slog.Error("persist cancelled installation while failing job", "id", id, "error", err)
		}
		s.notifyFinished(snap)
		s.discardAfter(snap, release)
	case s.closing || errors.Is(cause, context.Canceled):
		// лаунчер закрывается — событие всё равно не успеет улететь
		if err := s.persistLocked(); err != nil {
			slog.Error("persist interrupted installation", "id", id, "error", err)
		}
		s.mu.Unlock()
		slog.Info("install interrupted", "id", id, "name", item.Name)
	default:
		item.Status = StatusFailed
		item.Error = cause.Error()
		if err := s.persistLocked(); err != nil {
			slog.Error("persist failed installation", "id", id, "error", err)
		}
		snap := snapshotOf(item)
		s.mu.Unlock()
		if expectedImageRefusal(cause) {
			slog.Warn("install failed", "id", id, "name", snap.Name, "error", cause)
		} else {
			slog.Error("install failed", "id", id, "name", snap.Name, "error", cause)
		}
		emit(eventFailed, snap)
		s.recordUsage(usagestats.Event{
			Type:      usagestats.TypeInstallFailed,
			Timestamp: time.Now(),
			Properties: usagestats.Properties{
				GameID:          snap.Origin.GameID,
				InstallerType:   installerType(snap.Type),
				DurationSeconds: usageDurationSeconds(time.Since(snap.StartedAt)),
				ErrorCode:       usagestats.Classify(cause),
			},
		})
		emit(eventUpdated, snap)
		s.notifyFinished(snap)
		s.recordInstallFailure(id, snap, cause)
	}
}

// recordInstallFailure writes the terminal install_failed entry. fail() runs
// at the end of a background job (or of ConfirmExecutable) with no caller
// left to propagate a journal error to; Record already flipped history into
// Degraded and emitted history:degraded, so the user learns about the
// journal problem from the banner instead of a failed install turning into
// a failed-twice report.
func (s *Service) recordInstallFailure(id string, snap Installation, cause error) {
	if s.historyRecorder == nil {
		return
	}
	if err := s.historyRecorder(history.Record{
		Kind:   history.KindInstallFailed,
		GameID: snap.Origin.GameID,
		Title:  snap.Name,
		Detail: cause.Error(),
		RefID:  id,
	}); err != nil {
		slog.Error("record install history", "id", id, "error", err)
	}
}

func (s *Service) waitForUser(id string, candidates []Candidate) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return nil
	}
	prevStatus, prevCandidates, prevExecutable := item.Status, item.Candidates, item.Executable
	item.Status = StatusWaitingForUser
	item.Candidates = candidates
	if len(candidates) > 0 && item.Executable == "" {
		item.Executable = candidates[0].Path
	}
	if err := s.persistLocked(); err != nil {
		item.Status = prevStatus
		item.Candidates = prevCandidates
		item.Executable = prevExecutable
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("install waiting for user", "id", id, "candidates", len(candidates),
		"offered", candidatePaths(candidates))
	emit(eventUpdated, snap)
	return nil
}

func (s *Service) freeBytes(path string) (int64, error) {
	if path == "" {
		return 0, errEmptyDestination
	}
	info, err := s.freeSpace(path)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", errFreeSpaceUnknown, path, err)
	}
	if info.FreeBytes > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(info.FreeBytes), nil
}

func (s *Service) checkSpace(destination string, need int64) error {
	if need <= 0 {
		return nil
	}
	free, err := s.freeBytes(destination)
	if err != nil {
		return err
	}
	if free >= need {
		return nil
	}
	return fmt.Errorf("%w: нужно %s, свободно %s", errNotEnoughSpace, humanSize(need), humanSize(free))
}

func (s *Service) installRoots() []string {
	if len(s.roots) > 0 {
		return append([]string(nil), s.roots...)
	}
	paths := s.config().GamesRoots()
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		paths = append(paths, os.Getenv(env))
	}
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		if path == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, filepath.Clean(path))
	}
	return out
}

// sourceDir — то, что скачала эта загрузка, а не каталог загрузок целиком:
// однофайловая раздача лежит файлом рядом с чужими загрузками, и разбор их
// общего каталога выбрал бы чужой установщик или не нашёл бы архив вовсе.
// Destination целиком берётся, только когда под именем загрузки на диске
// ничего нет: так лежат раздачи без своего каталога (flat, inPlace).
func sourceDir(d download.Download) (string, error) {
	if d.Destination == "" {
		return "", fmt.Errorf("%w: у загрузки %s нет каталога назначения", errNoSource, d.ID)
	}
	if d.Flat || d.InPlace || d.Name == "" {
		return d.Destination, nil
	}
	nested := filepath.Join(d.Destination, d.Name)
	_, err := os.Stat(nested)
	switch {
	case err == nil:
		return nested, nil
	case errors.Is(err, fs.ErrNotExist):
		return d.Destination, nil
	default:
		return "", fmt.Errorf("%w: %w", errNoSource, err)
	}
}

func partialPath(item *Installation) string {
	if item.Destination == "" || !controlled(item.Type) {
		return ""
	}
	return item.Destination + partialSuffix
}

func volumeTarget(destination, fallback string) string {
	if destination != "" {
		return destination
	}
	return fallback
}

// progressTotal — знаменатель прогресса установки. EstimatedSize внешнего
// установщика — размер раздачи (сжатого репака), а не установленной игры: им
// нельзя мерить записанное, поэтому для exe/msi знаменатель неизвестен (0), а
// EstimatedSize остаётся только для проверки места.
func progressTotal(kind Type, p Plan) int64 {
	if external(kind) {
		return 0
	}
	return p.EstimatedSize
}

func requiredBytes(p Plan) int64 {
	size := p.EstimatedSize
	if size <= 0 && p.CompressedSize > 0 {
		size = p.CompressedSize * 3
	}
	if size <= 0 {
		return 0
	}
	return size + size/20
}

func validExecutable(path, destination string, kind Type) error {
	if path == "" {
		return errNoExecutable
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return errNoExecutable
	}
	dir := filepath.Dir(path)
	if dir == filepath.VolumeName(dir)+string(filepath.Separator) {
		return errOutsideInstall
	}
	if controlled(kind) && destination != "" && !inside(destination, path) {
		return errOutsideInstall
	}
	return nil
}

func gameTitle(raw string) string {
	if base := titles.Parse(raw).Base; base != "" {
		return base
	}
	return strings.TrimSpace(raw)
}

func sanitizeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	cleaned = strings.TrimRight(cleaned, ". ")
	if cleaned == "" {
		return "Game"
	}
	return cleaned
}

func humanSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f ГБ", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f КБ", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d Б", bytes)
	}
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("i%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// The external installer monitor must not replace cancellation or EXE selection.
func (s *Service) setInstallerVerifying(id string) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil || item.Status != StatusInstalling {
		s.mu.Unlock()
		return nil
	}
	item.Status = StatusVerifying
	if err := s.persistLocked(); err != nil {
		item.Status = StatusInstalling
		s.mu.Unlock()
		return wrapPersistError(err)
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	emit(eventUpdated, snap)
	return nil
}
