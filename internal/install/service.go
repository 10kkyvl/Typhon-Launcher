package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"typhon/internal/download"
	"typhon/internal/handoffgate"
	"typhon/internal/history"
	"typhon/internal/library"
	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventStarted   = "install:started"
	EventUpdated   = "install:updated"
	EventCompleted = "install:completed"
	EventFailed    = "install:failed"
	EventCancelled = "install:cancelled"
	EventRemoved   = "install:removed"

	partialSuffix    = ".partial"
	progressEpsilon  = 0.002
	rebootExitCode   = 3010
	maxSuffixAttempt = 50

	installerLogTailLimit = 8 << 10
	installerLogScanLimit = 256 << 10

	innoSuccessMarker       = "Installation process succeeded."
	innoWizardRefusedMarker = "Failed to proceed to next wizard page"
)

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

type settingsSource interface {
	GetSettings() settings.Settings
	Update(func(*settings.Settings) error) (settings.Settings, error)
}

type installHooks struct {
	broker           brokerHost
	progressInterval time.Duration
	resumeInterval   time.Duration
	readResumeState  func(string) (workerState, bool, error)
	removeStaged     func(context.Context, string) error
	removeSource     func(string) error
	shortcutRoots    func() ([]string, error)
}

func defaultInstallHooks() installHooks {
	return installHooks{
		broker:           brokerHost{available: elevationSupported, start: startElevated, stopWait: 10 * time.Second},
		progressInterval: 2 * time.Second,
		resumeInterval:   2 * time.Second,
		readResumeState:  readWorkerState,
		removeStaged:     removeStagedTree,
		removeSource:     os.RemoveAll,
		shortcutRoots:    shortcutRoots,
	}
}

type Service struct {
	hooks installHooks
	mu    sync.Mutex
	// reservedPartials holds the .partial folders that are being deleted from
	// outside; no job may be registered on top of one of them.
	reservedPartials map[string]int
	movePaths        map[string]int
	fileWork         map[*Installation]struct{}
	downloadGuards   []func(download.Download) error
	settings         settingsSource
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

	items         []*Installation
	loadErr       error
	jobs          map[string]*job
	imageAttempts map[string]bool
	brokers       map[string]*broker
	removing      int // removals between their reservation and its release
	onFinished    func(Installation)
	busy          func(gameID string) bool
	title         func(origin download.Origin) string
	release       func(releaseID string) (ReleaseIdentity, bool)
	sameGame      func(a, b string) bool
	repacker      func(releaseID string) string
	usage         func(usagestats.Event)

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

func NewService(settingsService settingsSource, downloads downloadSource, lib *library.Service) (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	s, err := newServiceAt(dir, settingsService)
	if err != nil {
		return nil, err
	}
	s.downloads = platform.OptionalService(downloads)
	if lib != nil {
		s.library = lib
	}
	return s, nil
}

func newServiceAt(dir string, settingsService settingsSource) (*Service, error) {
	if dir == "" {
		return nil, errors.New("installations path unavailable")
	}
	s := &Service{
		hooks:         defaultInstallHooks(),
		settings:      platform.OptionalService(settingsService),
		store:         newStore(dir),
		removals:      newRemovalStore(dir),
		jobs:          map[string]*job{},
		imageAttempts: make(map[string]bool),
		brokers:       map[string]*broker{},
		freeSpace:     platform.GetStorageInfo,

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
		s.sweepRemovals(base, pendingRemovals)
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
		s.spawnFinalize(base, id)
	}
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

// replaceAndPersistLocked commits a single installation change or
// restores the previous record. Build next as a value copy, replacing
// slices and pointers rather than mutating their contents in place.
func (s *Service) replaceAndPersistLocked(item *Installation, next Installation) error {
	previous := *item
	*item = next
	if err := s.persistLocked(); err != nil {
		*item = previous
		return wrapPersistError(err)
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
	return s.startCompleted(d, opts)
}

func (s *Service) startCompleted(d download.Download, opts StartOptions) (Installation, error) {
	opts = withImageOrigin(opts, d.Origin)
	if err := checkImageOptions(opts); err != nil {
		return Installation{}, err
	}
	if err := s.checkImageInstall(d.Origin, opts.Platform); err != nil {
		return Installation{}, err
	}

	s.mu.Lock()
	for _, item := range s.items {
		if item.DownloadID == d.ID && active(item.Status) {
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
		err = s.startBlockedLocked(item, d.ID)
		s.mu.Unlock()
		if err != nil {
			return Installation{}, err
		}
		need := spaceNeeded(plan, mode, s.sameVolume(plan.ContentRoot, dest))
		if err := s.checkSpace(item.Destination, need); err != nil {
			return Installation{}, err
		}
		if err := s.reclaimPartial(*item); err != nil {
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
	if err := s.startBlockedLocked(item, d.ID); err != nil {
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
	if err := s.spawnLocked(snap.ID); err != nil {
		// Запись уже записана как Pending: её подхватит Retry или следующий
		// ServiceStartup — то же состояние, что и после падения процесса
		// между persistLocked и стартом job.
		s.mu.Unlock()
		slog.Error("spawn install job right after starting it", "id", snap.ID, "error", err)
		return Installation{}, err
	}
	s.mu.Unlock()

	s.rememberInstallRoot(snap.Destination)
	slog.Info("install started", "id", snap.ID, "name", snap.Name, "type", snap.Type, "mode", snap.Mode)
	platform.Emit(EventStarted, snap)
	s.recordUsage(usagestats.Event{
		Type:       usagestats.TypeInstallStarted,
		Timestamp:  time.Now(),
		Properties: usageProps(snap),
	})
	platform.Emit(EventUpdated, snap)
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
	next := *item
	next.Status = StatusVerifying
	next.Executable = executable
	if next.Destination == "" {
		next.Destination = filepath.Dir(executable)
	}
	if err := s.replaceAndPersistLocked(item, next); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("install executable confirmed", "id", id, "executable", executable)
	platform.Emit(EventUpdated, snap)

	if err := s.complete(confirmCtx, id); err != nil {
		s.fail(id, err)
		return err
	}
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
	platform.Emit(EventRemoved, RemovedEvent{ID: id})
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
	next := *item
	next.Status = status
	if err := s.replaceAndPersistLocked(item, next); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	platform.Emit(EventUpdated, snap)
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
	platform.Emit(EventUpdated, snap)
}

func (s *Service) waitForUser(id string, candidates []Candidate) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil {
		s.mu.Unlock()
		return nil
	}
	next := *item
	next.Status = StatusWaitingForUser
	next.Candidates = candidates
	if len(candidates) > 0 && next.Executable == "" {
		next.Executable = candidates[0].Path
	}
	if err := s.replaceAndPersistLocked(item, next); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	slog.Info("install waiting for user", "id", id, "candidates", len(candidates),
		"offered", candidatePaths(candidates))
	platform.Emit(EventUpdated, snap)
	return nil
}

// The external installer monitor must not replace cancellation or EXE selection.
func (s *Service) setInstallerVerifying(id string) error {
	s.mu.Lock()
	item := s.findLocked(id)
	if item == nil || item.Status != StatusInstalling {
		s.mu.Unlock()
		return nil
	}
	next := *item
	next.Status = StatusVerifying
	if err := s.replaceAndPersistLocked(item, next); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := snapshotOf(item)
	s.mu.Unlock()
	platform.Emit(EventUpdated, snap)
	return nil
}
