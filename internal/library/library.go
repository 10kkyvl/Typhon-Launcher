package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"typhon/internal/emulators"
	"typhon/internal/history"
	"typhon/internal/platform"
	"typhon/internal/procs"
	"typhon/internal/settings"
	"typhon/internal/steamlink"
	"typhon/internal/storage"
	"typhon/internal/uierr"
	"typhon/internal/usagestats"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type Game struct {
	Archived   bool     `json:"archived,omitempty"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Executable string   `json:"executable"`
	LaunchArgs []string `json:"launchArgs,omitempty"`
	// RequiresSteam — запускать игру в общем бутыле CrossOver со Steam, а не в
	// собственном изолированном. nil значит «на усмотрение лаунчера»: общий
	// бутыль выбирается, когда он есть, потому что Steam Overlay и Steam API
	// работают только когда игра и Steam живут в одном wine-префиксе. Явный
	// false — единственный способ потребовать изолированный бутыль.
	RequiresSteam     *bool             `json:"requiresSteam,omitempty"`
	RunAsAdmin        bool              `json:"runAsAdmin,omitempty"`
	Profiles          []LaunchProfile   `json:"profiles,omitempty"`
	LastProfile       string            `json:"lastProfile,omitempty"`
	InstallDir        string            `json:"installDir"`
	Cover             string            `json:"cover"`
	Version           string            `json:"version"`
	VersionSource     string            `json:"versionSource,omitempty"`
	VersionConfidence float64           `json:"versionConfidence,omitempty"`
	SizeBytes         int64             `json:"sizeBytes"`
	SizeUnknown       bool              `json:"sizeUnknown,omitempty"`
	LastPlayed        *time.Time        `json:"lastPlayed"`
	PlaytimeSeconds   int64             `json:"playtimeSeconds"`
	InstalledAt       time.Time         `json:"installedAt"`
	SourceDownloadID  string            `json:"sourceDownloadId,omitempty"`
	ReleaseID         string            `json:"releaseId,omitempty"`
	SourceID          string            `json:"sourceId,omitempty"`
	DistributionID    string            `json:"distributionId,omitempty"`
	ReleaseUploadedAt *time.Time        `json:"releaseUploadedAt,omitempty"`
	CanonicalGameID   string            `json:"canonicalGameId,omitempty"`
	Repacker          string            `json:"repacker,omitempty"`
	ReleaseVersion    string            `json:"releaseVersion,omitempty"`
	Source            string            `json:"source,omitempty"`
	InstallType       string            `json:"installType,omitempty"`
	Owned             bool              `json:"owned,omitempty"`
	Uninstall         Uninstall         `json:"uninstall,omitzero"`
	UninstallUnknown  bool              `json:"uninstallUnknown,omitempty"`
	Uninstalled       bool              `json:"uninstalled,omitempty"`
	ShortcutPath      string            `json:"shortcutPath,omitempty"`
	SavesDir          string            `json:"savesDir,omitempty"`
	Favorite          bool              `json:"favorite,omitempty"`
	FavoriteAt        *time.Time        `json:"favoriteAt,omitempty"`
	Status            string            `json:"status,omitempty"`
	StatusAt          *time.Time        `json:"statusAt,omitempty"`
	CompletedAt       *time.Time        `json:"completedAt,omitempty"`
	Tags              []string          `json:"tags,omitempty"`
	Notes             string            `json:"notes,omitempty"`
	Hidden            bool              `json:"hidden,omitempty"`
	HiddenAt          *time.Time        `json:"hiddenAt,omitempty"`
	HidePresence      bool              `json:"hidePresence,omitempty"`
	GameMode          *GameModeOverride `json:"gameMode,omitempty"`
	External          *External         `json:"external,omitempty"`
	Emulation         *Emulation        `json:"emulation,omitempty"`
}

type External struct {
	Provider  string `json:"provider"`
	AppID     string `json:"appId"`
	LaunchURI string `json:"launchUri,omitempty"`
}

type Uninstall struct {
	Key          string `json:"key,omitempty"`
	Command      string `json:"command,omitempty"`
	QuietCommand string `json:"quietCommand,omitempty"`
	ProductCode  string `json:"productCode,omitempty"`
}

func (u Uninstall) Empty() bool {
	return u.Command == "" && u.QuietCommand == "" && u.ProductCode == ""
}

// UsesSharedBottle отвечает, разрешено ли игре ехать в общий бутыль. По
// умолчанию разрешено: изоляция — исключение, которое пользователь включает
// руками.
func (g Game) UsesSharedBottle() bool { return g.RequiresSteam == nil || *g.RequiresSteam }

const (
	SourceManaged    = "managed"
	SourceDiscovered = "discovered"
	SourceExternal   = "external"
)

const (
	ProviderSteam = "steam"
	ProviderGOG   = "gog"
	ProviderEpic  = "epic"
)

type InstalledGame struct {
	Title             string     `json:"title"`
	Executable        string     `json:"executable"`
	InstallDir        string     `json:"installDir"`
	Version           string     `json:"version"`
	VersionSource     string     `json:"versionSource"`
	SourceDownloadID  string     `json:"sourceDownloadId"`
	ReleaseID         string     `json:"releaseId"`
	SourceID          string     `json:"sourceId"`
	DistributionID    string     `json:"distributionId"`
	ReleaseUploadedAt *time.Time `json:"releaseUploadedAt"`
	CanonicalGameID   string     `json:"canonicalGameId"`
	Repacker          string     `json:"repacker"`
	ReleaseVersion    string     `json:"releaseVersion"`
	InstallType       string     `json:"installType"`
	Owned             bool       `json:"owned"`
	Uninstall         Uninstall  `json:"uninstall,omitzero"`
	UninstallUnknown  bool       `json:"uninstallUnknown"`
}

type InstalledUpdate struct {
	ID                string     `json:"id"`
	Executable        string     `json:"executable"`
	InstallDir        string     `json:"installDir"`
	Version           string     `json:"version"`
	VersionSource     string     `json:"versionSource"`
	ReleaseID         string     `json:"releaseId"`
	SourceID          string     `json:"sourceId"`
	DistributionID    string     `json:"distributionId"`
	ReleaseUploadedAt *time.Time `json:"releaseUploadedAt"`
}

var (
	errEmptyInstallDir      = uierr.New("library.no_install_dir", "каталог установки не задан")
	errNotFound             = uierr.New("library.game_not_found", "игра не найдена")
	errEmptyCanonicalGameID = uierr.New("library.no_canonical_id", "не указан идентификатор игры каталога")
	errEmptyCatalogTitle    = uierr.New("library.no_catalog_title", "не указано название игры")
	errInstallationChanged  = uierr.New("library.installation_changed", "установка изменилась во время обновления")
	errAlreadyAdded         = uierr.New("library.already_added", "эта игра уже добавлена")
	// errStateUnreadable refuses every save after the library's files could
	// not be read again when a successor's old launcher had gone: the files
	// on disk stay the only copy until the next start reads them.
	errStateUnreadable = uierr.New("library.state_unreadable", "library not saved, its files could not be read")
)

func IsGameNotFound(err error) bool {
	return uierr.Code(err) == uierr.Code(errNotFound)
}

const MaxFavorites = 6

const (
	StatusPlaying   = "playing"
	StatusCompleted = "completed"
	StatusDropped   = "dropped"
	StatusBacklog   = "backlog"
	StatusPaused    = "paused"
)

func ValidStatus(s string) bool {
	switch s {
	case "", StatusPlaying, StatusCompleted, StatusMastered, StatusDropped, StatusBacklog, StatusPaused:
		return true
	default:
		return false
	}
}

var ErrTooManyFavorites = uierr.New("library.too_many_favorites", "favorites limit reached")

var ErrInvalidStatus = uierr.New("library.invalid_status", "invalid game status")

type Service struct {
	starting        map[string]context.CancelFunc
	relocating      map[string]struct{}
	removing        map[string]struct{}
	updating        map[string]int
	wrapping        map[string]bool
	recoveryPending func(string) bool
	moveCopy        func(string) bool
	holds           []*folderHold
	sameCanonical   func(string, string) bool
	onUpdated       func([]Game)
	mu              sync.Mutex
	path            string
	excludedPath    string
	collectionsPath string
	collections     []Collection
	games           []Game
	archived        []Game
	excluded        []string
	// loadErr is set when the files could not be read again at a held-back
	// start; the snapshot stays and nothing is saved over them.
	loadErr error
	// rereadBeforeGate says ReloadBeforeGateOpens has read the files again in
	// a successor, so its held-back start does not.
	rereadBeforeGate bool
	running          map[string]*session
	onSession        func(gameID string, seconds int64)
	// onOutcome получает исход запуска: сколько играли и закрыли ли игру
	// сами. Отдельно от onSession, потому что у того другой смысл — учёт
	// наигранного времени.
	onOutcome     func(gameID string, played time.Duration, stoppedByUser bool)
	onLaunchFail  func(gameID, code, reason string)
	playRecord    func(gameID string, startedAt, endedAt time.Time)
	watchers      []SessionWatcher
	launchHooks   []LaunchHook
	usageRecord   func(ev usagestats.Event)
	historyRecord func(r history.Record) error
	wg            sync.WaitGroup
	sessionWG     sync.WaitGroup
	scan          func(context.Context) ([]procs.Process, bool, error)
	watchInterval time.Duration
	now           func() time.Time
	crash         crashHooks
	ctx           context.Context
	cancel        context.CancelFunc
	closed        bool
	watching      bool
	shortcuts     shortcutBackend
	steam         steamBackend
	steamArt      func(canonicalID string) (steamlink.Art, error)
	steamSync     bool
	// steamViaLauncher makes every Steam shortcut start the game through the
	// launcher (see steamRoute).
	steamViaLauncher bool
	launcherPath     func() (string, error)
	launcherLinks    func(ctx context.Context) error
	saveRoots        func() ([]platform.SaveRoot, error)
	start            gameStarter
	openURI          func(uri string) error
	// prepare готовит окружение запуска. Поле, а не прямой вызов: на macOS
	// настоящая реализация заводит бутыль CrossOver, и тесты обязаны иметь
	// возможность её подменить, иначе прогон оставляет после себя
	// настоящие бутыли на машине разработчика.
	prepare func(ctx context.Context, req launch) error
	// saveHints отдаёт шаблоны путей сохранений каталожной игры. Поле, а не
	// импорт metadata: библиотека не знает про сервис метаданных.
	saveHints func(ctx context.Context, canonicalID string) (SaveHintSet, error)
	saveEnvs  func() ([]platform.SaveEnv, error)
	// steamRoot is the Steam folder that {steam} save templates expand to.
	steamRoot func() (string, error)
	// emulator отдаёт программу для консоли. Поле, а не импорт сервиса
	// эмуляторов: тесты подменяют его, а без настройки эмулятора нет.
	emulator func(platform string) (string, error)
	// emulatorHome is a field so that tests never read the player's real storage.
	emulatorHome func() (emulators.StorageHome, error)
	// biosEnv is a field so that tests never read the player's real BIOS folders.
	biosEnv func() emulators.BIOSEnv
	// emulatorCopies lists running copies of an emulator; tests replace it so
	// that the player's own processes never decide a launch.
	emulatorCopies func(ctx context.Context, program string) ([]int, error)
	// installPackage hands a package to the emulator's installer; tests replace
	// it so that no emulator is ever started.
	installPackage func(program, pkg string) error
	// coverSearch ищет обложку образа по явному действию пользователя.
	coverSearch func(ctx context.Context, title, platform string) (string, error)

	emulatedPath string
	// savedNative и savedEmulated — то, что сейчас лежит в файлах: пишется
	// только изменившийся файл.
	savedNative   []byte
	savedEmulated []byte
}

type SessionWatcher interface {
	SessionStarted(game Game)
	SessionStopped(gameID string)
}

// LaunchHook вызывается синхронно после подготовки окружения и до старта
// процесса, без блокировки библиотеки. Ошибка хука запуск не отменяет:
// библиотека пишет её в журнал и стартует игру; отмену запуска хук видит по ctx.
type LaunchHook interface {
	SessionStarting(ctx context.Context, game Game) error
}

// LaunchBlockedError is the one hook failure that stops the launch: the hook
// found that starting the game now would risk the player's data. Any other
// hook error is only logged.
type LaunchBlockedError struct{ Err error }

func (e *LaunchBlockedError) Error() string { return e.Err.Error() }

func (e *LaunchBlockedError) Unwrap() error { return e.Err }

type SessionChangeWatcher interface {
	SessionChanged(game Game, startedAt time.Time)
}

type session struct {
	process   gameProcess // nil у сессии, обнаруженной в системе, а не запущенной нами
	pid       uint32
	gamePID   uint32    // pid процесса exePath; журналу падений нужен он, а не pid обёртки
	exePath   string    // путь процесса, который реально отслеживается; для обёрток это не exe лаунчера
	createdAt time.Time // время старта процесса по данным ОС; нулевое — неизвестно
	startedAt time.Time // с этого момента считается наигранное время
	lastSeen  time.Time
	external  bool
	// stoppedByUser отделяет «игру закрыли» от «игра умерла сама»: для
	// журнала совместимости это разные события, а по одной длительности их
	// не различить.
	stoppedByUser bool
	exit          *exitInfo
	closeDeferred bool
	emulator      emulatorRun
}

func NewService() (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	if dir == "" {
		return nil, errors.New("config dir unavailable")
	}
	s, err := NewServiceAt(filepath.Join(dir, "library.json"))
	if err != nil {
		return nil, err
	}
	s.launcherLinks = refreshLauncherLinks
	return s, nil
}

//wails:ignore
func NewServiceAt(path string) (*Service, error) {
	if path == "" {
		return nil, errors.New("library path unavailable")
	}
	excludedPath, err := excludedPathFor(path)
	if err != nil {
		return nil, err
	}
	s := &Service{
		path:             path,
		excludedPath:     excludedPath,
		collectionsPath:  collectionsPathFor(path),
		running:          map[string]*session{},
		scan:             procs.List,
		watchInterval:    defaultWatchInterval,
		now:              time.Now,
		crash:            defaultCrashHooks(),
		shortcuts:        systemShortcuts{},
		steam:            disabledSteam{},
		launcherPath:     os.Executable,
		steamViaLauncher: runtime.GOOS == "darwin",
		saveRoots:        platform.SaveRoots,
		saveEnvs:         platform.SaveEnvs,
		steamRoot:        saveSteamRoot,
		start:            newGameStarter(),
		openURI:          platform.OpenURI,
		prepare:          prepareRuntime,
		emulator:         func(string) (string, error) { return "", emulators.ErrNotConfigured },
		emulatorHome:     emulators.DefaultStorageHome,
		biosEnv:          emulators.DefaultBIOSEnv,
		emulatorCopies:   emulators.RunningCopies,
		installPackage:   emulators.InstallPackage,
		coverSearch:      func(context.Context, string, string) (string, error) { return "", emulators.ErrCoverLookup },
		emulatedPath:     emulatedPathFor(path),
		savedNative:      []byte("[]"),
	}
	games, err := s.load()
	if err != nil {
		return nil, err
	}
	emulated, err := loadEmulated(s.emulatedPath)
	if err != nil {
		return nil, err
	}
	if s.savedEmulated, err = encodeEmulated(append([]Game{}, emulated...)); err != nil {
		return nil, err
	}
	games = append(dropRemovalStubs(games, emulated), emulated...)
	excluded, err := loadExcluded(excludedPath)
	if err != nil {
		return nil, err
	}
	collections, err := loadCollections(collectionsPathFor(path))
	if err != nil {
		return nil, err
	}
	for _, game := range games {
		if game.Archived {
			s.archived = append(s.archived, game)
		} else {
			s.games = append(s.games, game)
		}
	}
	s.excluded = excluded
	s.collections = collections
	return s, nil
}

type legacyGame struct {
	Game
	Completed   bool       `json:"completed"`
	CompletedAt *time.Time `json:"completedAt"`
}

func legacyStamp() time.Time { return time.Unix(0, 0).UTC() }

func (s *Service) load() ([]Game, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read library %s: %w", s.path, err)
	}
	var stored []legacyGame
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse library %s: %w", s.path, err)
	}
	s.savedNative = data
	games := make([]Game, 0, len(stored))
	for _, entry := range stored {
		g := entry.Game
		if g.Owned && g.InstallType == "" {
			// Sync used to contaminate this flag. A typed on-disk marker is
			// local installation evidence; a bare cloud flag is not.
			m, markerErr := ReadMarker(g.InstallDir)
			switch {
			case markerErr == nil:
				g.Owned = m.InstallType != "" && m.Owned
			case errors.Is(markerErr, fs.ErrNotExist):
				// ENOENT also describes an unavailable installation volume. Only
				// an accessible directory proves that its marker is absent.
				if _, dirErr := os.Stat(g.InstallDir); dirErr == nil || g.InstallDir == "" {
					g.Owned = false
				}
			default:
				// Permission errors, an unavailable volume and malformed JSON do
				// not prove that the installation stopped being owned.
				// Keep the flag unchanged until the marker can be checked.
			}
		}
		// legacyGame.CompletedAt shadows Game.CompletedAt in JSON, so the date
		// of the current format arrives through the legacy field. A legacy
		// "completed" flag keeps its date in StatusAt only.
		if entry.Completed && g.Status == "" {
			g.Status = StatusCompleted
			g.StatusAt = entry.CompletedAt
		} else if !entry.Completed && IsCompletedStatus(g.Status) {
			g.CompletedAt = entry.CompletedAt
		}
		if g.Status != "" && g.StatusAt == nil {
			stamp := legacyStamp()
			g.StatusAt = &stamp
		}
		if g.Favorite && g.FavoriteAt == nil {
			stamp := legacyStamp()
			g.FavoriteAt = &stamp
		}
		if g.Hidden && g.HiddenAt == nil {
			stamp := legacyStamp()
			g.HiddenAt = &stamp
		}
		games = append(games, g)
	}
	return games, nil
}

func (s *Service) persist() error {
	if s.path == "" {
		return errors.New("library path unavailable")
	}
	if s.loadErr != nil {
		return fmt.Errorf("%w: %w", errStateUnreadable, s.loadErr)
	}
	if err := s.checkHoldsLocked(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	native, emulated := splitEmulated(s.games)
	data, err := json.MarshalIndent(append(native, s.archived...), "", "  ")
	if err != nil {
		return err
	}
	images, err := encodeEmulated(emulated)
	if err != nil {
		return err
	}
	imagesChanged := !bytes.Equal(images, s.savedEmulated)
	nativeChanged := !imagesChanged || !bytes.Equal(data, s.savedNative)
	if nativeChanged {
		if err := storage.WriteAtomic(s.path, data); err != nil {
			return fmt.Errorf("write library %s: %w", s.path, err)
		}
	}
	if imagesChanged {
		if err := storage.Save(s.emulatedPath, emulatedVersion, emulated); err != nil {
			err = fmt.Errorf("write emulated games %s: %w", s.emulatedPath, err)
			// Removing an emulated game touches both files: the caller restores
			// the memory, and the first file must not stay ahead of it.
			if nativeChanged {
				if undo := storage.WriteAtomic(s.path, s.savedNative); undo != nil {
					return errors.Join(err, fmt.Errorf("restore library %s: %w", s.path, undo))
				}
			}
			return err
		}
	}
	s.savedNative, s.savedEmulated = data, images
	return nil
}

const EventUpdated = "library:updated"

func emit(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

func (s *Service) emitUpdated() {
	payload := s.updatedPayload()
	emit(EventUpdated, payload)
	if s.onUpdated != nil {
		s.onUpdated(payload)
	}
}

func (s *Service) updatedPayload() []Game {
	return append([]Game(nil), s.games...)
}

func (s *Service) GetGames() []Game {
	s.mu.Lock()
	defer s.mu.Unlock()
	games := make([]Game, len(s.games))
	copy(games, s.games)
	return games
}

// GetInstalledGames lists installations: updates, repair, discovery and moves
// work on InstallDir as the game's own folder. An emulated game has no such
// folder, see GetPlayableGames.
func (s *Service) GetInstalledGames() []Game {
	s.mu.Lock()
	defer s.mu.Unlock()
	games := make([]Game, 0, len(s.games))
	for _, game := range s.games {
		if game.Uninstalled || game.Emulation != nil {
			continue
		}
		games = append(games, game)
	}
	return games
}

func (s *Service) GetRunningGames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.running))
	for id := range s.running {
		ids = append(ids, id)
	}
	for id := range s.starting {
		ids = append(ids, id)
	}
	return ids
}

func (s *Service) AddGame(ctx context.Context, executable, title string) (Game, error) {
	provided := strings.TrimSpace(title)
	title = provided
	if title == "" {
		title = TitleFromExecutable(executable)
	}
	installDir := strings.TrimSpace(filepath.Dir(executable))
	if installDir == "" {
		return Game{}, errEmptyInstallDir
	}
	id := newID()
	// The folder is held before the executable is looked at: a removal that
	// decided on this folder earlier has either deleted it by now or still
	// holds it, and a removal deciding later sees this card coming.
	release, err := s.holdForAdding(id, title, installDir)
	if err != nil {
		return Game{}, err
	}
	defer release()
	info, err := os.Stat(executable)
	if err != nil || info.IsDir() {
		return Game{}, uierr.New("library.no_executable", "исполняемый файл не найден")
	}
	size, unknown := measureInstall(ctx, "", installDir)
	game := Game{
		ID:          id,
		Title:       title,
		Executable:  executable,
		InstallDir:  installDir,
		SizeBytes:   size,
		SizeUnknown: unknown,
		InstalledAt: time.Now(),
		Source:      SourceManaged,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.games {
		if !strings.EqualFold(s.games[i].Executable, executable) {
			continue
		}
		if !s.games[i].Uninstalled {
			return Game{}, uierr.New("library.already_added", "эта игра уже добавлена")
		}
		return s.reviveLocked(i, provided, installDir, size, unknown)
	}
	s.games = append(s.games, game)
	if err := s.persist(); err != nil {
		s.games = s.games[:len(s.games)-1]
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	slog.Info("game added", "id", game.ID, "title", game.Title)
	s.emitUpdated()
	return game, nil
}

// matchRegisteredLocked ищет запись, которую переустанавливают. Совпадение по
// исполняемому файлу — прежнее правило; запись, снятую с ПК, дополнительно ловим
// по игре каталога, иначе установка в другую папку заводит вторую карточку той
// же игры рядом с первой.
func (s *Service) matchRegisteredLocked(g InstalledGame) int {
	match := -1
	for i := range s.games {
		if strings.EqualFold(s.games[i].Executable, g.Executable) {
			return i
		}
		if match < 0 && s.games[i].Uninstalled && g.CanonicalGameID != "" && s.sameCanonicalLocked(s.games[i].CanonicalGameID, g.CanonicalGameID) {
			match = i
		}
	}
	return match
}

func (s *Service) reviveLocked(pos int, title, installDir string, size int64, unknown bool) (Game, error) {
	if err := s.removingLocked(pos); err != nil {
		return Game{}, err
	}
	previous := s.games[pos]
	clearInstalledProvenance(&s.games[pos])
	s.games[pos].Owned = false
	s.games[pos].InstallType = ""
	s.games[pos].Uninstalled = false
	s.games[pos].InstallDir = installDir
	s.games[pos].SizeBytes = size
	s.games[pos].SizeUnknown = unknown
	if title != "" {
		s.games[pos].Title = title
	}
	if err := s.persist(); err != nil {
		s.games[pos] = previous
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	slog.Info("game reinstalled", "id", s.games[pos].ID, "title", s.games[pos].Title)
	s.emitUpdated()
	return s.games[pos], nil
}

func (s *Service) RegisterInstalled(ctx context.Context, g InstalledGame) (Game, error) {
	installDir := strings.TrimSpace(g.InstallDir)
	if installDir == "" {
		return Game{}, errEmptyInstallDir
	}
	title := strings.TrimSpace(g.Title)
	release, err := s.holdForAdding("", title, installDir)
	if err != nil {
		return Game{}, err
	}
	defer release()
	info, err := os.Stat(g.Executable)
	if err != nil || info.IsDir() {
		return Game{}, uierr.New("library.no_executable", "исполняемый файл не найден")
	}
	size, unknown := measureInstall(ctx, "", installDir)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.removingLocked(s.matchRegisteredLocked(g)); err != nil {
		return Game{}, err
	}
	previousExcluded := s.excluded
	if err := s.allowLocked(installDir); err != nil {
		return Game{}, err
	}
	saveFailed := func(err error) error {
		err = fmt.Errorf("save library: %w", err)
		if rollback := s.restoreExcludedLocked(previousExcluded); rollback != nil {
			return errors.Join(err, rollback)
		}
		return err
	}
	if i := s.matchRegisteredLocked(g); i >= 0 {
		previous := s.games[i]
		if title != "" {
			s.games[i].Title = title
		}
		s.games[i].Executable = g.Executable
		s.games[i].Uninstalled = false
		s.games[i].InstallDir = installDir
		s.games[i].Version = g.Version
		s.games[i].VersionSource = g.VersionSource
		s.games[i].SizeBytes, s.games[i].SizeUnknown = size, unknown
		s.games[i].SourceDownloadID = g.SourceDownloadID
		s.games[i].ReleaseID = g.ReleaseID
		s.games[i].SourceID = g.SourceID
		s.games[i].DistributionID = g.DistributionID
		s.games[i].ReleaseUploadedAt = g.ReleaseUploadedAt
		if g.CanonicalGameID != "" {
			s.games[i].CanonicalGameID = g.CanonicalGameID
		}
		// Переустановка может принести другую сборку, и тогда прошлая больше
		// не описывает то, что лежит на диске.
		s.games[i].Repacker = g.Repacker
		s.games[i].ReleaseVersion = g.ReleaseVersion
		s.games[i].Source = SourceManaged
		s.games[i].InstallType = g.InstallType
		s.games[i].Owned = g.Owned
		s.games[i].Uninstall = g.Uninstall
		s.games[i].UninstallUnknown = g.UninstallUnknown
		if err := s.persist(); err != nil {
			s.games[i] = previous
			return Game{}, saveFailed(err)
		}
		markInstalled(s.games[i])
		slog.Info("game updated", "id", s.games[i].ID, "title", s.games[i].Title)
		s.emitUpdated()
		return s.games[i], nil
	}

	if title == "" {
		title = TitleFromExecutable(g.Executable)
	}
	game := Game{
		ID:                newID(),
		Title:             title,
		Executable:        g.Executable,
		InstallDir:        installDir,
		Version:           g.Version,
		VersionSource:     g.VersionSource,
		SizeBytes:         size,
		SizeUnknown:       unknown,
		InstalledAt:       time.Now(),
		SourceDownloadID:  g.SourceDownloadID,
		ReleaseID:         g.ReleaseID,
		SourceID:          g.SourceID,
		DistributionID:    g.DistributionID,
		ReleaseUploadedAt: g.ReleaseUploadedAt,
		CanonicalGameID:   g.CanonicalGameID,
		Repacker:          g.Repacker,
		ReleaseVersion:    g.ReleaseVersion,
		Source:            SourceManaged,
		InstallType:       g.InstallType,
		Owned:             g.Owned,
		Uninstall:         g.Uninstall,
		UninstallUnknown:  g.UninstallUnknown,
	}
	s.games = append(s.games, game)
	if err := s.persist(); err != nil {
		s.games = s.games[:len(s.games)-1]
		return Game{}, saveFailed(err)
	}
	markInstalled(game)
	slog.Info("game installed", "id", game.ID, "title", game.Title)
	s.emitUpdated()
	return game, nil
}

//wails:ignore
func (s *Service) SetUpdateRecoveryCheck(pending func(string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoveryPending = pending
}

//wails:ignore
func (s *Service) SetOnSessionEnded(fn func(gameID string, seconds int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSession = fn
}

//wails:ignore
func (s *Service) SetOutcomeRecorder(fn func(gameID string, played time.Duration, stoppedByUser bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onOutcome = fn
}

//wails:ignore
func (s *Service) SetLaunchFailureRecorder(fn func(gameID, code, reason string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLaunchFail = fn
}

//wails:ignore
func (s *Service) SetPlayRecorder(fn func(gameID string, startedAt, endedAt time.Time)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playRecord = fn
}

//wails:ignore
func (s *Service) AddSessionWatcher(w SessionWatcher) {
	if w == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers = append(s.watchers, w)
}

//wails:ignore
func (s *Service) AddLaunchHook(h LaunchHook) {
	if h == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.launchHooks = append(s.launchHooks, h)
}

//wails:ignore
func (s *Service) SetUsageRecorder(rec func(ev usagestats.Event)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usageRecord = rec
}

func (s *Service) recordUsage(ev usagestats.Event) {
	if s.usageRecord == nil {
		return
	}
	s.usageRecord(ev)
}

// ApplyInstalledUpdate records the version an update or a rollback wrote into
// the card's folder. It never gives the card another folder: a u.InstallDir
// the card no longer names is ErrFolderChanged (a move finished, an install or
// a scan rebound the card), and a game held by a move or its recovery is
// ErrGameMoving, since the move repoints the card and deletes the old folder.
//
//wails:ignore
func (s *Service) ApplyInstalledUpdate(ctx context.Context, u InstalledUpdate) (Game, error) {
	const maxMeasureRetries = 3
	preserveExecutable := false
	for attempt := 0; attempt < maxMeasureRetries; attempt++ {
		before, err := s.Find(u.ID)
		if err != nil {
			return Game{}, err
		}
		dir := u.InstallDir
		if dir == "" {
			dir = before.InstallDir
		}
		if dir == "" {
			return Game{}, errEmptyInstallDir
		}
		size, unknown := measureInstall(ctx, u.ID, dir)

		s.mu.Lock()
		pos := -1
		for i := range s.games {
			if s.games[i].ID == u.ID {
				pos = i
				break
			}
		}
		if pos < 0 {
			s.mu.Unlock()
			return Game{}, errors.New("игра не найдена")
		}
		previous := s.games[pos]
		otherFolder := u.InstallDir != "" && !platform.SamePath(u.InstallDir, previous.InstallDir)
		if otherFolder {
			if err := s.removingLocked(pos); err != nil {
				s.mu.Unlock()
				return Game{}, err
			}
		}
		if _, ok := s.relocating[u.ID]; ok {
			s.mu.Unlock()
			return Game{}, ErrGameMoving
		}
		if otherFolder {
			s.mu.Unlock()
			return Game{}, fmt.Errorf("%w: %s", ErrFolderChanged, previous.InstallDir)
		}
		if previous.InstallDir != before.InstallDir || previous.Executable != before.Executable {
			s.mu.Unlock()
			if u.InstallDir != "" && previous.InstallDir != u.InstallDir {
				return Game{}, errInstallationChanged
			}
			if previous.Executable != before.Executable {
				// The update pipeline may still carry the executable selected
				// before the measurement started. If the user changed it while
				// we were measuring, keep that newer choice instead of silently
				// switching it back. A different update target is safe only when
				// it agrees with the current user choice; otherwise report a
				// conflict and leave the library untouched.
				switch {
				case u.Executable == "", u.Executable == before.Executable:
					preserveExecutable = true
				case u.Executable != previous.Executable:
					return Game{}, errInstallationChanged
				}
			}
			if attempt+1 == maxMeasureRetries {
				return Game{}, errInstallationChanged
			}
			continue
		}
		if u.Executable != "" && !preserveExecutable {
			s.games[pos].Executable = u.Executable
		}
		if u.InstallDir != "" {
			s.games[pos].InstallDir = u.InstallDir
		}
		if s.games[pos].InstallDir == "" {
			s.mu.Unlock()
			return Game{}, errEmptyInstallDir
		}
		s.games[pos].Version = u.Version
		s.games[pos].VersionSource = u.VersionSource
		s.games[pos].SizeBytes, s.games[pos].SizeUnknown = size, unknown
		s.games[pos].ReleaseID = u.ReleaseID
		s.games[pos].SourceID = u.SourceID
		s.games[pos].DistributionID = u.DistributionID
		s.games[pos].ReleaseUploadedAt = u.ReleaseUploadedAt
		if u.ReleaseID == "" {
			s.games[pos].Repacker = ""
			s.games[pos].ReleaseVersion = ""
		} else {
			s.games[pos].ReleaseVersion = u.Version
		}
		if err := s.persist(); err != nil {
			s.games[pos] = previous
			s.mu.Unlock()
			return Game{}, fmt.Errorf("save library: %w", err)
		}
		updated := s.games[pos]
		markInstalled(updated)
		slog.Info("game version updated", "id", u.ID, "version", u.Version)
		s.emitUpdated()
		s.mu.Unlock()
		return updated, nil
	}
	return Game{}, errInstallationChanged
}

// BindDistribution upgrades an older installation only when its exact saved
// source/release pair still matches. It never guesses from game metadata.
//
//wails:ignore
func (s *Service) BindDistribution(id, sourceID, releaseID, distributionID string, releaseUploadedAt *time.Time) (Game, error) {
	if id == "" || sourceID == "" || releaseID == "" || distributionID == "" {
		return Game{}, errors.New("неполная привязка раздачи")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.games {
		if s.games[i].ID != id {
			continue
		}
		if s.games[i].SourceID != sourceID || s.games[i].ReleaseID != releaseID {
			return Game{}, errors.New("сохранённая привязка раздачи изменилась")
		}
		if s.games[i].DistributionID != "" && s.games[i].DistributionID != distributionID {
			return Game{}, errors.New("установка уже привязана к другой раздаче")
		}
		if s.games[i].DistributionID == distributionID &&
			(s.games[i].ReleaseUploadedAt != nil || releaseUploadedAt == nil) {
			return s.games[i], nil
		}
		previous := s.games[i]
		s.games[i].DistributionID = distributionID
		if s.games[i].ReleaseUploadedAt == nil && releaseUploadedAt != nil {
			stamp := *releaseUploadedAt
			s.games[i].ReleaseUploadedAt = &stamp
		}
		if err := s.persist(); err != nil {
			s.games[i] = previous
			return Game{}, fmt.Errorf("save library: %w", err)
		}
		markInstalled(s.games[i])
		s.emitUpdated()
		return s.games[i], nil
	}
	return Game{}, errNotFound
}

func (s *Service) RemoveGame(id string) error {
	s.mu.Lock()
	err := s.removeGameLocked(id)
	ctx := s.ctx
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.dropSteam(ctx, id)
	return nil
}

// RemoveSyncedGame archives cloud-only cards. A remote tombstone cannot remove
// a local installation, its shortcut or its discovery eligibility, including
// when the installation's volume is temporarily unavailable.
//
//wails:ignore
func (s *Service) RemoveSyncedGame(canonicalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, game := range s.games {
		if s.sameCanonicalLocked(game.CanonicalGameID, canonicalID) {
			if game.InstallDir != "" || game.Executable != "" {
				return nil
			}
			return s.removeGameLocked(game.ID)
		}
	}
	return nil // Already removed is an idempotent sync result.
}

func (s *Service) removeGameLocked(id string) error {
	if s.starting[id] != nil {
		return uierr.New("library.already_running", "игра запускается")
	}
	if _, ok := s.relocating[id]; ok {
		return ErrGameMoving
	}
	for i, game := range s.games {
		if game.ID != id {
			continue
		}
		previousExcluded := s.excluded
		if game.InstallDir != "" && game.External == nil && game.Emulation == nil {
			_, err := os.Stat(game.InstallDir)
			switch {
			case err == nil:
				if err := s.excludeLocked(game.InstallDir); err != nil {
					return err
				}
			case !errors.Is(err, fs.ErrNotExist):
				return fmt.Errorf("stat %s: %w", game.InstallDir, err)
			}
		}
		s.dropShortcutLocked(&s.games[i])
		previous := append([]Game(nil), s.games...)
		previousArchive := append([]Game(nil), s.archived...)
		archived := Game{ID: game.ID, Title: game.Title, Cover: game.Cover, CanonicalGameID: game.CanonicalGameID,
			PlaytimeSeconds: game.PlaytimeSeconds, Status: game.Status, StatusAt: game.StatusAt, CompletedAt: game.CompletedAt, LastPlayed: game.LastPlayed, Hidden: game.Hidden, HiddenAt: game.HiddenAt, Tags: game.Tags, Notes: game.Notes, Archived: true}
		for j, old := range s.archived {
			if old.ID == game.ID {
				archived.PlaytimeSeconds += old.PlaytimeSeconds
				s.archived = append(s.archived[:j:j], s.archived[j+1:]...)
				break
			}
		}
		s.archived = append(s.archived, archived)
		s.games = append(s.games[:i:i], s.games[i+1:]...)
		if err := s.persist(); err != nil {
			s.games = previous
			s.archived = previousArchive
			if rollback := s.restoreExcludedLocked(previousExcluded); rollback != nil {
				return errors.Join(err, rollback)
			}
			return err
		}
		slog.Info("game removed", "id", id, "title", game.Title)
		s.emitUpdated()
		// Игра уже удалена и сохранена. Вернуть отсюда ошибку журнала значит
		// сказать пользователю «не удалось удалить» про удалённую игру; о сбое
		// самого журнала он узнаёт из его признака degraded.
		if s.historyRecord != nil {
			if err := s.historyRecord(history.Record{
				Kind:       history.KindRemoved,
				GameID:     game.ID,
				Title:      game.Title,
				Bytes:      game.SizeBytes,
				BytesKnown: !game.SizeUnknown,
			}); err != nil {
				slog.Error("record history", "kind", history.KindRemoved, "id", id, "error", err)
			}
		}
		return nil
	}
	return errNotFound
}

// MarkUninstalled оставляет карточку в библиотеке, но снимает с неё всё, что
// описывает пропавшую установку: игры на диске больше нет, а наигранное время,
// привязка к каталогу и путь для повторной установки остаются.
//
//wails:ignore
func (s *Service) MarkUninstalled(id string) error {
	s.mu.Lock()
	err := s.markUninstalledLocked(id)
	ctx := s.ctx
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.dropSteam(ctx, id)
	return nil
}

func (s *Service) resetInstallLocked(g *Game) {
	clearInstalledProvenance(g)
	g.Uninstalled = true
	g.SizeBytes = 0
	g.SizeUnknown = false
	g.Version = ""
	g.VersionSource = ""
	g.VersionConfidence = 0
	g.InstallType = ""
	g.Owned = false
	g.Uninstall = Uninstall{}
	g.UninstallUnknown = false
}

func (s *Service) markUninstalledLocked(id string) error {
	if _, ok := s.relocating[id]; ok {
		return ErrGameMoving
	}
	for i := range s.games {
		if s.games[i].ID != id {
			continue
		}
		s.dropShortcutLocked(&s.games[i])
		previous := s.games[i]
		s.resetInstallLocked(&s.games[i])
		if err := s.persist(); err != nil {
			s.games[i] = previous
			return fmt.Errorf("save library: %w", err)
		}
		slog.Info("game uninstalled", "id", id, "title", s.games[i].Title)
		s.emitUpdated()
		// Запись уже обновлена и сохранена — см. комментарий в RemoveGame.
		if s.historyRecord != nil {
			if err := s.historyRecord(history.Record{
				Kind:       history.KindUninstalled,
				GameID:     previous.ID,
				Title:      previous.Title,
				Bytes:      previous.SizeBytes,
				BytesKnown: !previous.SizeUnknown,
			}); err != nil {
				slog.Error("record history", "kind", history.KindUninstalled, "id", id, "error", err)
			}
		}
		return nil
	}
	return errNotFound
}

func (s *Service) SetFavorite(id string, on bool) (Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	game := s.findLocked(id)
	if game == nil {
		return Game{}, errNotFound
	}
	if game.Favorite == on {
		return *game, nil
	}
	if on && s.favoriteCountLocked() >= MaxFavorites {
		return Game{}, ErrTooManyFavorites
	}
	previous := *game
	game.Favorite = on
	now := s.now()
	game.FavoriteAt = &now
	if err := s.persist(); err != nil {
		*game = previous
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	s.emitUpdated()
	return *game, nil
}

func (s *Service) SetRequiresSteam(id string, on bool) (Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	game := s.findLocked(id)
	if game == nil {
		return Game{}, errNotFound
	}
	if game.RequiresSteam != nil && *game.RequiresSteam == on {
		return *game, nil
	}
	previous := *game
	game.RequiresSteam = &on
	if err := s.persist(); err != nil {
		*game = previous
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	s.emitUpdated()
	return *game, nil
}

func (s *Service) SetStatus(id, status string) (Game, error) {
	if !ValidStatus(status) {
		return Game{}, ErrInvalidStatus
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	game := s.findLocked(id)
	if game == nil {
		return Game{}, errNotFound
	}
	if game.Status == status {
		return *game, nil
	}
	previous := *game
	now := s.now()
	game.CompletedAt = completedAtAfter(previous.Status, status, previous.CompletedAt, now)
	game.Status = status
	game.StatusAt = &now
	if err := s.persist(); err != nil {
		*game = previous
		return Game{}, fmt.Errorf("save library: %w", err)
	}
	s.emitUpdated()
	return *game, nil
}

func (s *Service) favoriteCountLocked() int {
	count := 0
	for i := range s.games {
		if s.games[i].Favorite {
			count++
		}
	}
	return count
}

//wails:ignore
func (s *Service) Find(id string) (Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.games {
		if s.games[i].ID == id {
			return s.games[i], nil
		}
	}
	return Game{}, errNotFound
}

// ProcessRunning reports a game whose process runs, leaving out a launch that
// is still starting, which IsRunning and GetRunningGames include.
//
//wails:ignore
func (s *Service) ProcessRunning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[id]
	return ok
}

//wails:ignore
func (s *Service) IsRunning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[id]
	return ok || s.starting[id] != nil
}

//wails:ignore
func (s *Service) RunningGameForPID(pid uint32) (string, bool) {
	if pid == 0 {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.running {
		if sess.pid == pid {
			return id, true
		}
	}
	return "", false
}

func TitleFromExecutable(executable string) string {
	name := strings.TrimSuffix(filepath.Base(executable), filepath.Ext(executable))
	name = strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(name)
	return strings.TrimSpace(name)
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("g%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func dirSizeCtx(ctx context.Context, dir string) (int64, error) {
	return walkSize(dir, ctx.Err)
}

func walkSize(dir string, alive func() error) (int64, error) {
	if dir == "" {
		return 0, errEmptyInstallDir
	}
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := alive(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("measure %s: %w", dir, err)
	}
	return total, nil
}

var measureExternal = func(ctx context.Context, dir string) (int64, bool) {
	size, err := dirSizeCtx(ctx, dir)
	if err != nil {
		slog.Warn("measure install dir", "dir", dir, "error", err)
		return 0, true
	}
	return size, false
}

// measureInstall не роняет регистрацию игры: недоступный подкаталог не повод
// потерять запись, но и нулевой размер выдавать за настоящий нельзя.
var measureInstall = func(ctx context.Context, id, dir string) (int64, bool) {
	size, err := dirSizeCtx(ctx, dir)
	if err != nil {
		slog.Warn("measure install dir", "id", id, "error", err)
		return 0, true
	}
	return size, false
}

// GetHistoryGames includes removed games for local profile history only.
//
//wails:ignore
func (s *Service) GetHistoryGames() []Game {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Game{}, s.games...)
	for _, archived := range s.archived {
		found := false
		for i := range out {
			if out[i].ID == archived.ID {
				out[i].PlaytimeSeconds += archived.PlaytimeSeconds
				found = true
				break
			}
		}
		if !found {
			out = append(out, archived)
		}
	}
	return out
}

func clearInstalledProvenance(g *Game) {
	g.ReleaseID = ""
	g.SourceID = ""
	g.DistributionID = ""
	g.ReleaseUploadedAt = nil
	g.Repacker = ""
	g.ReleaseVersion = ""
}
