package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"typhon/internal/account"
	"typhon/internal/achievements"
	"typhon/internal/app"
	"typhon/internal/catalog"
	"typhon/internal/clientid"
	"typhon/internal/cloudsaves"
	"typhon/internal/compat"
	"typhon/internal/devmock"
	"typhon/internal/diagnostics"
	"typhon/internal/discovery"
	"typhon/internal/download"
	"typhon/internal/extlib"
	"typhon/internal/gamemode"
	"typhon/internal/handoffgate"
	"typhon/internal/heartbeat"
	"typhon/internal/history"
	"typhon/internal/install"
	"typhon/internal/lan"
	"typhon/internal/library"
	"typhon/internal/messaging"
	"typhon/internal/metadata"
	"typhon/internal/metadata/typhonapi"
	"typhon/internal/online"
	"typhon/internal/overlay"
	"typhon/internal/platform"
	"typhon/internal/playlog"
	"typhon/internal/redact"
	"typhon/internal/relocate"
	"typhon/internal/savebackup"
	"typhon/internal/screenshots"
	"typhon/internal/selfupdate"
	"typhon/internal/settings"
	"typhon/internal/shortcut"
	"typhon/internal/social"
	"typhon/internal/sources"
	"typhon/internal/theme"
	"typhon/internal/titles"
	"typhon/internal/updates"
	"typhon/internal/version"
	"typhon/internal/watchlist"
	"typhon/internal/wine"
	"typhon/internal/wrappers"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var trayIcon []byte

const discordClientID = "1541194395964014623"

const singleInstanceID = "com.typhon.launcher"

const saveHintsTimeout = 10 * time.Second

var errNoWorkerSpec = errors.New("--install-worker требует путь к файлу задания")
var errNoBrokerDir = errors.New("--install-broker требует путь к каталогу задания")
var errNoSelfupdateWorkerSpec = errors.New("--selfupdate-worker требует путь к файлу задания")
var errNoPlayTarget = errors.New("--play требует идентификатор игры")

var errBadProfileTarget = errors.New("--profile требует идентификатор профиля из букв, цифр, дефиса и подчёркивания")

func init() {
	application.RegisterEvent[account.SessionRejected](account.EventSessionRejected)
	application.RegisterEvent[settings.Settings](settings.EventUpdated)
	application.RegisterEvent[[]library.Game](library.EventUpdated)
	application.RegisterEvent[[]library.Collection](library.EventCollections)
	application.RegisterEvent[navigateEvent](eventNavigate)
	application.RegisterEvent[PendingLaunch](eventLaunchPending)
	application.RegisterEvent[library.SessionEvent](library.EventGameStarted)
	application.RegisterEvent[library.SessionEvent](library.EventGameStopped)
	application.RegisterEvent[library.CrashEvent](library.EventGameCrash)
	application.RegisterEvent[library.ProfileFallback](library.EventProfileFallback)
	application.RegisterEvent[download.Download](download.EventAdded)
	application.RegisterEvent[download.Download](download.EventUpdated)
	application.RegisterEvent[download.ProgressUpdate](download.EventProgress)
	application.RegisterEvent[download.Download](download.EventCompleted)
	application.RegisterEvent[download.Download](download.EventFailed)
	application.RegisterEvent[download.RemovedEvent](download.EventRemoved)
	application.RegisterEvent[download.ReorderedEvent](download.EventReordered)
	application.RegisterEvent[download.NetworkState](download.EventNetwork)
	application.RegisterEvent[download.DegradedStatus](download.EventDegraded)
	application.RegisterEvent[download.PlayThrottleState](download.EventPlayThrottle)
	application.RegisterEvent[install.Installation](install.EventStarted)
	application.RegisterEvent[install.Installation](install.EventUpdated)
	application.RegisterEvent[install.Installation](install.EventCompleted)
	application.RegisterEvent[install.Installation](install.EventFailed)
	application.RegisterEvent[install.Installation](install.EventCancelled)
	application.RegisterEvent[install.RemovedEvent](install.EventRemoved)
	application.RegisterEvent[sources.Source](sources.EventUpdated)
	application.RegisterEvent[sources.SourceError](sources.EventError)
	application.RegisterEvent[sources.ReleaseBatch](sources.EventReleaseAdded)
	application.RegisterEvent[sources.ReleaseBatch](sources.EventReleaseRemoved)
	application.RegisterEvent[sources.ReleaseBatch](sources.EventReleaseMatched)
	application.RegisterEvent[sources.ReleaseBatch](sources.EventReleaseReview)
	application.RegisterEvent[sources.DegradedStatus](sources.EventDegraded)
	application.RegisterEvent[sources.RefreshProgress](sources.EventProgress)
	application.RegisterEvent[metadata.View](metadata.EventUpdated)
	application.RegisterEvent[catalog.PageEvent](catalog.EventPage)
	application.RegisterEvent[discovery.Progress](discovery.EventStarted)
	application.RegisterEvent[discovery.Progress](discovery.EventProgress)
	application.RegisterEvent[discovery.Result](discovery.EventCompleted)
	application.RegisterEvent[extlib.Summary](extlib.EventImported)
	application.RegisterEvent[updates.Update](updates.EventAvailable)
	application.RegisterEvent[updates.Update](updates.EventStarted)
	application.RegisterEvent[updates.Update](updates.EventUpdated)
	application.RegisterEvent[updates.Update](updates.EventCompleted)
	application.RegisterEvent[updates.Update](updates.EventFailed)
	application.RegisterEvent[updates.Update](updates.EventRollback)
	application.RegisterEvent[updates.DegradedStatus](updates.EventDegraded)
	application.RegisterEvent[updates.VerifyState](updates.EventVerifyStarted)
	application.RegisterEvent[updates.VerifyState](updates.EventVerifyUpdated)
	application.RegisterEvent[updates.VerifyState](updates.EventVerifyCompleted)
	application.RegisterEvent[updates.VerifyState](updates.EventRepairStarted)
	application.RegisterEvent[updates.VerifyState](updates.EventRepairUpdated)
	application.RegisterEvent[updates.VerifyState](updates.EventRepairCompleted)
	application.RegisterEvent[relocate.Job](relocate.EventStarted)
	application.RegisterEvent[relocate.Job](relocate.EventProgress)
	application.RegisterEvent[relocate.Job](relocate.EventCompleted)
	application.RegisterEvent[relocate.Job](relocate.EventFailed)
	application.RegisterEvent[relocate.Job](relocate.EventCancelled)
	application.RegisterEvent[relocate.DegradedStatus](relocate.EventDegraded)
	application.RegisterEvent[[]lan.Peer](lan.EventPeers)
	application.RegisterEvent[[]lan.Share](lan.EventShares)
	application.RegisterEvent[lan.HashProgress](lan.EventHashing)
	application.RegisterEvent[lan.Transfer](lan.EventTransfer)
	application.RegisterEvent[lan.Stats](lan.EventStats)
	application.RegisterEvent[history.Record](history.EventRecorded)
	application.RegisterEvent[[]history.Record](history.EventUpdated)
	application.RegisterEvent[history.Status](history.EventDegraded)
	application.RegisterEvent[[]watchlist.Alert](watchlist.EventAlert)
	application.RegisterEvent[[]watchlist.Entry](watchlist.EventUpdated)
	application.RegisterEvent[watchlist.Status](watchlist.EventDegraded)
	application.RegisterEvent[theme.Theme](theme.EventUpdated)
	application.RegisterEvent[[]theme.Theme](theme.EventList)
	application.RegisterEvent[theme.Theme](theme.EventReverted)
	application.RegisterEvent[theme.SourceFailure](theme.EventSourceFailed)
	application.RegisterEvent[selfupdate.Status](selfupdate.EventStatus)
	application.RegisterEvent[selfupdate.HandoffInfo](selfupdate.EventHandoffDone)
	application.RegisterEvent[application.Void](selfupdate.EventHandoffWaiting)
	application.RegisterEvent[selfupdate.Progress](selfupdate.EventProgress)
	application.RegisterEvent[selfupdate.ReleaseNotes](selfupdate.EventReleaseNotes)
	application.RegisterEvent[playlog.Session](playlog.EventRecorded)
	application.RegisterEvent[playlog.DegradedStatus](playlog.EventDegraded)
	application.RegisterEvent[screenshots.Saved](screenshots.EventSaved)
	application.RegisterEvent[screenshots.Failed](screenshots.EventFailed)
	application.RegisterEvent[savebackup.Event](savebackup.EventName)
	application.RegisterEvent[cloudsaves.Event](cloudsaves.EventName)
	application.RegisterEvent[achievements.Event](achievements.EventName)
	application.RegisterEvent[social.FriendsPage](social.EventFriends)
	application.RegisterEvent[social.RequestsSignal](social.EventRequests)
	application.RegisterEvent[messaging.Event](messaging.EventName)
	application.RegisterEvent[messaging.OpenEvent](messaging.EventOpen)
	application.RegisterEvent[overlay.Signal](overlay.EventShown)
	application.RegisterEvent[overlay.Signal](overlay.EventHidden)
	application.RegisterEvent[overlay.Status](overlay.EventStatus)
	application.RegisterEvent[overlay.Signal](overlay.EventBrowserClosed)
	application.RegisterEvent[diagnostics.LogUploadStatus](diagnostics.LogUploadStatusEvent)
	application.RegisterEvent[gamemode.ErrorInfo](gamemode.ErrorEvent)
	application.RegisterEvent[online.StatusEvent](online.EventStatus)
	application.RegisterEvent[wrappers.Progress](wrappers.ProgressEvent)
}

// registerLocalIdentity hands the machine and account names to redact so they
// are scrubbed from diagnostics text wherever they appear, not only inside a
// path: a username in "account egor is not authorized" matches no path rule.
// A name that will not resolve is logged and skipped rather than fatal — the
// pattern rules still run, and a launcher that refuses to start over a
// hostname lookup trades far more than it gains.
func registerLocalIdentity() {
	host, err := os.Hostname()
	if err != nil {
		slog.Warn("resolve hostname for redaction", "error", err)
	}
	user := ""
	home, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("resolve home dir for redaction", "error", err)
	} else {
		user = filepath.Base(home)
	}
	redact.SetLocal(host, user)
}

func main() {
	// A broken portable marker must stop the launcher before it picks a data
	// directory: falling back to the profile would quietly start with an empty one.
	if err := settings.PortableError(); err != nil {
		fmt.Fprintf(os.Stderr, "Typhon: cannot start in portable mode: %v\n", err)
		platform.FatalDialog("Typhon", fmt.Sprintf("Typhon не может запуститься в портативном режиме: %v", err))
		os.Exit(1)
	}

	steamHandedOver, steamRelaunchErr := systemSteamRelaunch(runtime.GOOS).handOver(os.Args)
	if steamHandedOver {
		return
	}

	launches := &secondLaunches{}
	instanceCheck := handOffLaunch(context.Background(), os.Args, launches)
	if instanceCheck.handedOver {
		return
	}
	if instanceCheck.listener != nil {
		defer func() {
			if err := instanceCheck.listener.Close(); err != nil {
				slog.Warn("stop the second launch receiver", "component", "app", "error", err)
			}
		}()
	}

	// A locked or unwritable log file must not stop the launcher from
	// starting, but it must not pass silently either: stderr logging is
	// already live here, so the failure is recorded rather than discarded.
	if err := app.InitLogging(); err != nil {
		slog.Error("init logging", "component", "app", "operation", "init_logging", "error", err)
	}
	instanceCheck.log()
	if steamRelaunchErr != nil {
		slog.Warn("hand the steam launch over", "component", "app", "operation", "steam_relaunch", "error", steamRelaunchErr)
	}
	// Before anything is started: every game and CrossOver command inherits
	// this environment.
	if dropped, err := platform.DropSteamLaunchEnv(); err != nil {
		slog.Error("drop the steam launch environment", "component", "app", "operation", "steam_env", "error", err)
	} else if len(dropped) > 0 {
		slog.Info("started by steam: its game environment dropped", "component", "app", "vars", dropped)
	}

	// Without an explicit AppUserModelID a launcher started from a game shortcut inherits that
	// shortcut's ID and the taskbar groups the window as the game.
	if err := shortcut.SetProcessAppID(shortcut.LauncherAppID); err != nil {
		slog.Error("set process app id", "component", "app", "operation", "set_app_id", "error", err)
	}

	registerLocalIdentity()
	if devmock.Enabled {
		slog.Warn("devmock build: Windows-only subsystems are mocked", "marker", devmock.Banner())
	}
	// Отсутствие CrossOver — не повод не стартовать: каталог и загрузки
	// работают и без него, а установка и запуск отдадут понятную ошибку.
	if status := platform.Wine(); status.Required {
		slog.Info("wine runtime", "runtime", status.Runtime, "installed", status.Installed, "version", status.Version)
	}

	// Read the live slot in case the panic happens after telemetry starts.
	var d launcherDeps
	defer func() {
		if r := recover(); r != nil {
			if d.diagService != nil {
				d.diagService.CapturePanic("launcher", r, debug.Stack())
			}
			panic(r) //nolint:forbidigo // re-throws an already-recovered invariant violation so the process still crashes as it would have; this is not a new panic on input/file/network
		}
	}()

	if code, handled := runHelperMode(os.Args); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}

	// A successor in a seamless update: started by the outgoing launcher, which
	// is still running. Malformed arguments end the process, which the old
	// launcher reads as a failed hand-off and rolls back.
	handoffSpec, handoffMode, handoffArgErr := selfupdate.ParseHandoffArgs(os.Args)
	if handoffArgErr != nil {
		fatal("read the hand-off argument", handoffArgErr)
	}
	if handoffMode {
		handoffgate.Arm()
	}

	qaArgs, err := qaStart()
	if err != nil {
		fatal("start qa build", err)
	}

	// При автозапуске и запуске из фонового процесса передавать нечего:
	// ErrNoForegroundRight там — ожидаемый исход, а не сбой.
	if err := platform.AllowForegroundHandoff(); err != nil {
		if errors.Is(err, platform.ErrNoForegroundRight) {
			slog.Debug("allow foreground handoff", "error", err)
		} else {
			slog.Warn("allow foreground handoff", "error", err)
		}
	}

	navigation := &NavigationService{}
	playReq, playRequested := firstLaunch(os.Args, navigation)

	configDir, err := settings.ConfigDir()
	if err != nil {
		fatal("resolve config dir", err)
	}

	// Before any service reads its state: a file put back after a service has
	// loaded it would be overwritten by that service's next save.
	// A successor leaves all of this to the old launcher, which is still
	// alive and still owns the journal and the snapshot.
	if !handoffMode {
		if err := selfupdate.RecoverHandoff(configDir, app.Version); err != nil {
			slog.Error("settle an interrupted seamless update", "error", err)
		}
		if err := selfupdate.RecoverInterrupted(configDir, app.Version); err != nil {
			slog.Error("settle an interrupted update or rollback", "error", err)
		}
	}

	// Counted for --play starts as well: a shortcut start runs the same
	// services and fails the same way. The workers above never get here, so
	// an update or a rollback in progress is not counted as a failed start.
	var startGuard *selfupdate.StartGuard
	if handoffMode {
		startGuard = selfupdate.InertStartGuard(configDir, app.Version)
	} else {
		startGuard = selfupdate.BeginStart(configDir, app.Version)
	}
	rolledBack, err := startGuard.OfferRollback(settings.IsPortable())
	if err != nil {
		slog.Error("offer rollback after failed starts", "error", err)
	}
	if rolledBack {
		slog.Info("rolling back after repeated failed starts", "attempts", startGuard.Attempts())
		os.Exit(0)
	}

	if err := titles.Ready(); err != nil {
		fatal("load title dictionary", err)
	}

	d.launches = launches
	d.handoffSpec = handoffSpec
	d.handoffMode = handoffMode
	d.qaArgs = qaArgs
	d.navigation = navigation
	d.playReq = playReq
	d.playRequested = playRequested
	d.configDir = configDir
	d.startGuard = startGuard
	ctx := context.Background()
	d.wireSettings()
	d.wireCore(ctx)
	d.wireAccount()
	d.wireTelemetry()
	d.wireShell(ctx)
}

type launchHookAdder interface {
	AddLaunchHook(h library.LaunchHook)
}

// addLaunchHooks adds the pre-launch hooks in the order the library runs
// them. The cloud check goes first: the library stops at the first block, so
// a launch the cloud holds back costs no pre-launch backup.
func addLaunchHooks(lib launchHookAdder, cloudSaves, saveBackup library.LaunchHook) {
	lib.AddLaunchHook(cloudSaves)
	lib.AddLaunchHook(saveBackup)
}

type gamePlayer interface {
	PlayGameProfile(id, profileID string) error
}

// playRequest is what a shortcut asks for: a game and, optionally, one of its
// launch profiles. An empty profile is the game's own executable.
type playRequest struct {
	id      string
	profile string
}

func playFromShortcut(player gamePlayer, req playRequest, reveal func()) {
	if err := player.PlayGameProfile(req.id, req.profile); err != nil {
		if !noteLaunchHeld(req.id, err) {
			slog.Error("play from shortcut", "id", req.id, "profile", req.profile, "error", err)
		}
		reveal()
	}
}

func playTarget(args []string) (playRequest, bool, error) {
	var req playRequest
	requested := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--play":
			if i+1 >= len(args) {
				return playRequest{}, true, errNoPlayTarget
			}
			req.id = strings.TrimSpace(args[i+1])
			if req.id == "" {
				return playRequest{}, true, errNoPlayTarget
			}
			requested = true
			i++
		case "--profile":
			if i+1 >= len(args) {
				return playRequest{}, true, errBadProfileTarget
			}
			req.profile = strings.TrimSpace(args[i+1])
			if !library.SafeProfileID(req.profile) {
				return playRequest{}, true, errBadProfileTarget
			}
			i++
		}
	}
	if !requested {
		return playRequest{}, false, nil
	}
	return req, true, nil
}

func browserArgs(hardwareAcceleration bool) []string {
	if hardwareAcceleration {
		return nil
	}
	return []string{"--disable-gpu"}
}

type windowControl struct {
	window *application.WebviewWindow
}

func (w windowControl) Show() {
	w.window.Show()
}

func (w windowControl) Hide() {
	w.window.Hide()
}

func (w windowControl) Focus() {
	w.window.Focus()
}

// lateWindow exists before the window does.
type lateWindow struct {
	window atomic.Pointer[application.WebviewWindow]
	trayOn func() bool
}

// CanHide is false without the tray icon: a hidden window nobody can reopen
// leaves a process the user cannot reach.
func (w *lateWindow) CanHide() bool {
	return w.window.Load() != nil && w.trayOn()
}

func (w *lateWindow) Visible() bool {
	win := w.window.Load()
	return win != nil && win.IsVisible() && !win.IsMinimised()
}

func (w *lateWindow) Hide() {
	if win := w.window.Load(); win != nil {
		win.Hide()
	}
}

func (w *lateWindow) Show() {
	if win := w.window.Load(); win != nil {
		win.Show()
	}
}

func newAchievementsService(configDir string, accountService *account.Service, libraryService *library.Service, catalogService *catalog.Service, appService *app.Service, reporter achievements.Reporter) *achievements.Service {
	client, err := typhonapi.New(account.BaseURL(), accountService.SessionAccess())
	if err != nil {
		fatal("start achievements api client", err)
	}
	games, err := achievements.NewLookup(libraryService, catalogService)
	if err != nil {
		fatal("start achievements lookup", err)
	}
	schema, err := achievements.NewSchemaSource(client)
	if err != nil {
		fatal("start achievements schema source", err)
	}
	service, err := achievements.New(achievements.Config{ConfigDir: configDir, Games: games, Schema: schema, Language: appService.UILanguage, Reporter: reporter})
	if err != nil {
		fatal("start achievements service", err)
	}
	return service
}

func metadataProvider(accountService *account.Service) metadata.Provider {
	client, err := typhonapi.New(account.BaseURL(), accountService.SessionAccess())
	if err != nil {
		slog.Error("metadata provider disabled", "error", err)
		return nil
	}
	return client
}

// newCompatSharer собирает отправку статистики совместимости. Псевдоним для неё
// заводится свой, а не берётся из installation.json: отчёт везёт список
// установленных игр, версию системы и чип, и склеенный по общему
// идентификатору с обычной телеметрией он давал бы профиль заметно жирнее, чем
// каждая из них по отдельности.
func newCompatSharer(
	journal *compat.Service,
	stats *compat.Stats,
	configDir string,
	settingsService *settings.Service,
	libraryService *library.Service,
	catalogService *catalog.Service,
) (*compat.Sharer, error) {
	identity, err := clientid.LoadAt(filepath.Join(configDir, "compat-client.json"))
	if err != nil {
		return nil, fmt.Errorf("compat client id: %w", err)
	}
	return compat.NewSharer(journal, stats, account.BaseURL(),
		identity.InstallationID, app.Version,
		func() bool { return settingsService.GetSettings().CompatReportsAllowed() },
		compatEnv,
		func(localID string) (compat.Build, bool) {
			for _, g := range libraryService.GetGames() {
				if g.ID != localID {
					continue
				}
				return compat.Build{
					GameID:   catalogService.IGDBIDOf(g.CanonicalGameID),
					Repacker: g.Repacker,
					Version:  g.ReleaseVersion,
				}, true
			}
			return compat.Build{}, false
		})
}

// compatStatsPath обычно указывает в каталог конфигурации. В devmock-сборке
// TYPHON_DEVMOCK_COMPAT_STATS подменяет его готовым снимком: бейджи в каталоге
// иначе нечем показать, пока агрегат не набрал порог наблюдений на живом
// сервере.
func compatStatsPath(configDir string) string {
	if devmock.Enabled {
		if path := os.Getenv("TYPHON_DEVMOCK_COMPAT_STATS"); path != "" {
			slog.Info("devmock compat stats", "path", path)
			return path
		}
	}
	return filepath.Join(configDir, "compat-stats.json")
}

// compatEnv собирает окружение запуска. Сведение к тому, что можно отправлять,
// делает сам compat: сюда попадают сырые значения, и это намеренно — так
// вызывающему негде забыть их обезличить.
func compatEnv() (compat.Env, error) {
	return compatEnvFrom(platform.GetSystemInfo, wine.Detect)
}

// compatEnvFrom не подменяет ошибку пустым полем: окружение, которое не
// определилось, отчёта не получает вовсе, а причину сообщает compat. Исключение
// одно — wine.ErrNotInstalled: отсутствие CrossOver установленный факт, и
// отчёт без него остаётся отчётом.
func compatEnvFrom(
	systemInfo func() (platform.SystemInfo, error),
	detect func() (wine.Runtime, error),
) (compat.Env, error) {
	info, err := systemInfo()
	if err != nil {
		return compat.Env{}, fmt.Errorf("read system info: %w", err)
	}
	env := compat.Env{OSVersion: info.OS, Chip: info.CPU}
	rt, err := detect()
	switch {
	case err == nil:
		if rt.Wine == "" {
			env.CrossOver = rt.Version
		}
	case errors.Is(err, wine.ErrNotInstalled):
	default:
		return compat.Env{}, fmt.Errorf("detect Windows runtime: %w", err)
	}
	return env, nil
}

func gameTitle(cat *catalog.Service, src *sources.Service, canonicalGameID, releaseID string) string {
	if title := cat.TitleOf(canonicalGameID); title != "" {
		return title
	}
	if release, ok := src.FindRelease(releaseID); ok {
		return release.Title
	}
	return ""
}

// heartbeatPolicy turns the heartbeat off for a devmock build aimed at the
// production API: its mocked games would show up as real players in the admin
// panel, and its version string is the same as the release's.
func heartbeatPolicy(s settings.Settings, mockOnProduction bool) heartbeat.Policy {
	if mockOnProduction {
		return heartbeat.Policy{}
	}
	return heartbeat.Policy{Enabled: s.SessionHeartbeat, Identified: s.UsageStatsAllowedCurrent()}
}

// playableGames lets search find emulated games, which are not installations.
type playableGames struct{ *library.Service }

func (g playableGames) GetInstalledGames() []library.Game { return g.GetPlayableGames() }

// nativeGames keeps wrappers out of the folder an image happens to lie in.
type nativeGames struct{ *library.Service }

func (g nativeGames) Find(id string) (library.Game, error) { return g.FindNative(id) }

type runningGames struct{ *library.Service }

func (g runningGames) RunningGames() []string { return g.GetRunningGames() }

func (g runningGames) InstallDir(gameID string) (string, bool) {
	game, err := g.Find(gameID)
	if err != nil || game.InstallDir == "" {
		return "", false
	}
	return game.InstallDir, true
}

func fatal(stage string, err error) {
	slog.Error("startup failed", "stage", stage, "err", err)
	os.Exit(1)
}

func windowTitle() string {
	return windowTitleFor(app.Version)
}

func windowTitleFor(ver string) string {
	name := "Typhon"
	if version.IsPrerelease(version.Parse(ver)) {
		name = "Typhon beta"
	}
	if devmock.Enabled {
		return name + " [devmock]"
	}
	return name + qaTitleSuffix
}

func successorActivationPolicy(successor bool) application.ActivationPolicy {
	if successor {
		return application.ActivationPolicyAccessory
	}
	return application.ActivationPolicyRegular
}
