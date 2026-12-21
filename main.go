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
	"sync"
	"sync/atomic"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/achievements"
	"typhon/internal/achievementsync"
	"typhon/internal/app"
	"typhon/internal/autostart"
	"typhon/internal/catalog"
	"typhon/internal/clientid"
	"typhon/internal/cloudsaves"
	"typhon/internal/compat"
	"typhon/internal/deeplink"
	"typhon/internal/devmock"
	"typhon/internal/diagnostics"
	"typhon/internal/discord"
	"typhon/internal/discovery"
	"typhon/internal/diskusage"
	"typhon/internal/download"
	"typhon/internal/emulators"
	"typhon/internal/extlib"
	"typhon/internal/gamemode"
	"typhon/internal/handoffgate"
	"typhon/internal/heartbeat"
	"typhon/internal/history"
	"typhon/internal/install"
	"typhon/internal/instance"
	"typhon/internal/lan"
	"typhon/internal/legal"
	"typhon/internal/library"
	"typhon/internal/media"
	"typhon/internal/messaging"
	"typhon/internal/metadata"
	"typhon/internal/metadata/typhonapi"
	"typhon/internal/online"
	"typhon/internal/overlay"
	"typhon/internal/platform"
	"typhon/internal/playlog"
	"typhon/internal/presence"
	"typhon/internal/profile"
	"typhon/internal/protocolreg"
	"typhon/internal/redact"
	"typhon/internal/redist"
	"typhon/internal/relocate"
	"typhon/internal/reviews"
	"typhon/internal/savebackup"
	"typhon/internal/screenshots"
	"typhon/internal/search"
	"typhon/internal/selfupdate"
	"typhon/internal/settings"
	"typhon/internal/shortcut"
	"typhon/internal/social"
	"typhon/internal/sources"
	"typhon/internal/steamlink"
	"typhon/internal/support"
	"typhon/internal/sysreq"
	"typhon/internal/telemetrylog"
	"typhon/internal/theme"
	"typhon/internal/titles"
	"typhon/internal/titlesdict"
	"typhon/internal/tray"
	"typhon/internal/updates"
	"typhon/internal/usagestats"
	"typhon/internal/version"
	"typhon/internal/watchlist"
	"typhon/internal/windowhandoff"
	"typhon/internal/wine"
	"typhon/internal/wrappers"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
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
	application.RegisterEvent[settings.Settings]("settings:updated")
	application.RegisterEvent[[]library.Game]("library:updated")
	application.RegisterEvent[[]library.Collection](library.EventCollections)
	application.RegisterEvent[navigateEvent](eventNavigate)
	application.RegisterEvent[PendingLaunch](eventLaunchPending)
	application.RegisterEvent[library.SessionEvent]("game:started")
	application.RegisterEvent[library.SessionEvent]("game:stopped")
	application.RegisterEvent[library.CrashEvent]("game:crash")
	application.RegisterEvent[library.ProfileFallback](library.EventProfileFallback)
	application.RegisterEvent[download.Download]("download:added")
	application.RegisterEvent[download.Download]("download:updated")
	application.RegisterEvent[download.ProgressUpdate]("download:progress")
	application.RegisterEvent[download.Download]("download:completed")
	application.RegisterEvent[download.Download]("download:failed")
	application.RegisterEvent[download.RemovedEvent]("download:removed")
	application.RegisterEvent[download.ReorderedEvent]("download:reordered")
	application.RegisterEvent[download.NetworkState]("download:network")
	application.RegisterEvent[download.DegradedStatus]("download:degraded")
	application.RegisterEvent[download.PlayThrottleState]("downloads:play-throttle")
	application.RegisterEvent[install.Installation]("install:started")
	application.RegisterEvent[install.Installation]("install:updated")
	application.RegisterEvent[install.Installation]("install:completed")
	application.RegisterEvent[install.Installation]("install:failed")
	application.RegisterEvent[install.Installation]("install:cancelled")
	application.RegisterEvent[install.RemovedEvent]("install:removed")
	application.RegisterEvent[sources.Source]("source:updated")
	application.RegisterEvent[sources.SourceError]("source:error")
	application.RegisterEvent[sources.ReleaseBatch]("release:added")
	application.RegisterEvent[sources.ReleaseBatch]("release:removed")
	application.RegisterEvent[sources.ReleaseBatch]("release:matched")
	application.RegisterEvent[sources.ReleaseBatch]("release:needs-review")
	application.RegisterEvent[sources.DegradedStatus]("source:degraded")
	application.RegisterEvent[sources.RefreshProgress]("sources:progress")
	application.RegisterEvent[metadata.View]("metadata:updated")
	application.RegisterEvent[catalog.PageEvent]("catalog:page")
	application.RegisterEvent[discovery.Progress]("discovery:started")
	application.RegisterEvent[discovery.Progress]("discovery:progress")
	application.RegisterEvent[discovery.Result]("discovery:completed")
	application.RegisterEvent[extlib.Summary](extlib.EventImported)
	application.RegisterEvent[updates.Update]("update:available")
	application.RegisterEvent[updates.Update]("update:started")
	application.RegisterEvent[updates.Update]("update:updated")
	application.RegisterEvent[updates.Update]("update:completed")
	application.RegisterEvent[updates.Update]("update:failed")
	application.RegisterEvent[updates.Update]("update:rollback")
	application.RegisterEvent[updates.DegradedStatus]("update:degraded")
	application.RegisterEvent[updates.VerifyState]("verify:started")
	application.RegisterEvent[updates.VerifyState]("verify:updated")
	application.RegisterEvent[updates.VerifyState]("verify:completed")
	application.RegisterEvent[updates.VerifyState]("repair:started")
	application.RegisterEvent[updates.VerifyState]("repair:updated")
	application.RegisterEvent[updates.VerifyState]("repair:completed")
	application.RegisterEvent[relocate.Job]("move:started")
	application.RegisterEvent[relocate.Job]("move:progress")
	application.RegisterEvent[relocate.Job]("move:completed")
	application.RegisterEvent[relocate.Job]("move:failed")
	application.RegisterEvent[relocate.Job]("move:cancelled")
	application.RegisterEvent[relocate.DegradedStatus]("move:degraded")
	application.RegisterEvent[[]lan.Peer]("lan:peers")
	application.RegisterEvent[[]lan.Share]("lan:shares")
	application.RegisterEvent[lan.HashProgress]("lan:hashing")
	application.RegisterEvent[lan.Transfer]("lan:transfer")
	application.RegisterEvent[lan.Stats]("lan:stats")
	application.RegisterEvent[history.Record]("history:recorded")
	application.RegisterEvent[[]history.Record]("history:updated")
	application.RegisterEvent[history.Status]("history:degraded")
	application.RegisterEvent[[]watchlist.Alert]("watchlist:alert")
	application.RegisterEvent[[]watchlist.Entry]("watchlist:updated")
	application.RegisterEvent[watchlist.Status]("watchlist:degraded")
	application.RegisterEvent[theme.Theme]("theme:updated")
	application.RegisterEvent[[]theme.Theme]("theme:list")
	application.RegisterEvent[theme.Theme]("theme:reverted")
	application.RegisterEvent[theme.SourceFailure]("theme:source-failed")
	application.RegisterEvent[selfupdate.Status]("launcher:update_status")
	application.RegisterEvent[selfupdate.HandoffInfo]("launcher:handoff_done")
	application.RegisterEvent[application.Void]("launcher:handoff_waiting")
	application.RegisterEvent[selfupdate.Progress]("launcher:update_progress")
	application.RegisterEvent[selfupdate.ReleaseNotes]("launcher:release_notes")
	application.RegisterEvent[playlog.Session]("playlog:recorded")
	application.RegisterEvent[playlog.DegradedStatus]("playlog:degraded")
	application.RegisterEvent[screenshots.Saved](screenshots.EventSaved)
	application.RegisterEvent[screenshots.Failed](screenshots.EventFailed)
	application.RegisterEvent[savebackup.Event](savebackup.EventName)
	application.RegisterEvent[cloudsaves.Event](cloudsaves.EventName)
	application.RegisterEvent[achievements.Event](achievements.EventName)
	application.RegisterEvent[social.FriendsPage](social.EventFriends)
	application.RegisterEvent[social.RequestsSignal](social.EventRequests)
	application.RegisterEvent[messaging.Event](messaging.EventName)
	application.RegisterEvent[messaging.OpenEvent]("chat:open")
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
		slog.Info("wine runtime", "installed", status.Installed, "version", status.Version)
	}

	// diagService is assigned once the identity/telemetry block below
	// constructs it; the defer reads the variable itself at panic time, not
	// a snapshot taken here, so it still reports panics that happen after
	// the service exists.
	var diagService *diagnostics.Service
	defer func() {
		if r := recover(); r != nil {
			if diagService != nil {
				diagService.CapturePanic("launcher", r, debug.Stack())
			}
			panic(r) //nolint:forbidigo // re-throws an already-recovered invariant violation so the process still crashes as it would have; this is not a new panic on input/file/network
		}
	}()

	if len(os.Args) > 1 && os.Args[1] == "--install-worker" {
		if len(os.Args) < 3 {
			slog.Error("install worker failed", "error", errNoWorkerSpec)
			os.Exit(1)
		}
		specPath, specSHA256 := install.ParseWorkerArgs(os.Args[2:])
		if err := install.RunWorker(specPath, specSHA256); err != nil {
			slog.Error("install worker failed", "error", err)
			if errors.Is(err, install.ErrWorkerSpecRejected) {
				os.Exit(install.WorkerSpecRejectedExit)
			}
			os.Exit(1)
		}
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--install-broker" {
		if len(os.Args) < 4 {
			slog.Error("install broker failed", "error", errNoBrokerDir)
			os.Exit(1)
		}
		outcome, err := install.RunBroker(os.Args[2], os.Args[3])
		if err != nil {
			slog.Error("install broker failed", "outcome", string(outcome), "error", err)
			os.Exit(1)
		}
		slog.Info("install broker finished", "outcome", string(outcome))
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--selfupdate-worker" {
		if len(os.Args) < 3 {
			slog.Error("selfupdate worker failed", "error", errNoSelfupdateWorkerSpec)
			os.Exit(1)
		}
		if err := selfupdate.RunWorker(os.Args[2]); err != nil {
			slog.Error("selfupdate worker failed", "error", err)
			os.Exit(1)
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

	settingsService, err := settings.NewService()
	if err != nil {
		fatal("start settings service", err)
	}
	appService := app.NewService(settingsService)
	accountService, err := account.NewService()
	if err != nil {
		fatal("start account service", err)
	}
	accountService.SetLanguage(appService.UILanguage)
	accountService.SetAcceptedTerms(func() string { return settingsService.GetSettings().LegalAcceptedVersion })
	settingsService.Subscribe(func(settings.Settings) { accountService.SyncTerms() })
	historyService, err := history.NewService()
	if err != nil {
		fatal("start history service", err)
	}
	themeService, err := theme.NewService()
	if err != nil {
		fatal("start theme service", err)
	}
	libraryService, err := library.NewService()
	if err != nil {
		fatal("start library service", err)
	}
	emulatorService, err := emulators.NewService(settingsService)
	if err != nil {
		fatal("start emulators service", err)
	}
	libraryService.SetEmulatorResolver(emulatorService.Resolve)
	pendingLaunches := newPendingLaunchService(libraryService, func(needed PendingLaunch) {
		emitLaunchPending(application.Get(), needed)
	})
	outsidePlayer := promptingPlayer{player: libraryService, prompts: pendingLaunches}
	playlogService, err := playlog.NewService()
	if err != nil {
		fatal("start playlog service", err)
	}
	downloadManager, err := download.NewManager(settingsService)
	if err != nil {
		fatal("start download manager", err)
	}
	installService, err := install.NewService(settingsService, downloadManager, libraryService)
	if err != nil {
		fatal("start install service", err)
	}
	downloadManager.SetDeleteGuard(installService.CheckDownloadDeletable)
	titlesDictService, err := titlesdict.NewService()
	if err != nil {
		fatal("start title dictionary service", err)
	}
	catalogService, err := catalog.NewService()
	if err != nil {
		fatal("start catalog service", err)
	}
	// Recommendations consume a compact snapshot so catalog ranking stays
	// independent from the library package and can rank the complete catalog
	// before pagination. Session counts make a single short launch insufficient
	// evidence of a preference.
	catalogService.SetRecommendationLibrarySource(func() []catalog.RecommendationLibraryItem {
		games := libraryService.GetGames()
		sessions := playlogService.Since(time.Unix(0, 0))
		counts := make(map[string]int, len(sessions))
		for _, session := range sessions {
			counts[session.GameID]++
		}
		items := make([]catalog.RecommendationLibraryItem, 0, len(games))
		for _, game := range games {
			items = append(items, catalog.RecommendationLibraryItem{
				LibraryID: game.ID, CanonicalGameID: game.CanonicalGameID, Title: game.Title, Cover: game.Cover,
				Favorite: game.Favorite, PlaytimeSeconds: game.PlaytimeSeconds,
				Sessions: counts[game.ID], LastPlayed: game.LastPlayed,
				Installed: !game.Uninstalled, Hidden: game.Archived || game.Hidden,
				ContinuePlaying: game.Status == library.StatusPlaying,
			})
		}
		return items
	})
	libraryService.SetCanonicalIdentity(catalogService.SameGame)
	sourcesService, err := sources.NewService(settingsService, catalogService)
	if err != nil {
		fatal("start sources service", err)
	}
	installService.SetReleaseIdentity(func(releaseID string) (install.ReleaseIdentity, bool) {
		release, ok := sourcesService.FindRelease(releaseID)
		if !ok {
			return install.ReleaseIdentity{}, false
		}
		identity := install.ReleaseIdentity{SourceID: release.SourceID, Platform: release.Platform}
		if release.CanonicalGameID != nil {
			identity.GameID = *release.CanonicalGameID
		}
		return identity, true
	}, catalogService.SameGame)
	watchlistService, err := watchlist.NewService(sourcesService, catalogService)
	if err != nil {
		fatal("start watchlist service", err)
	}
	// Downloads and installs read their lists in ServiceStartup: the trim
	// waits for every service to start (catalogTrim.Start, below).
	catalogTrimmer := newCatalogTrim(context.Background(), catalogService, []catalogReferences{
		{owner: "sources", list: readList(sourcesService.ReferencedGameIDs)},
		{owner: "library", list: readList(libraryService.ReferencedCatalogIDs)},
		{owner: "watch list", list: readList(watchlistService.ReferencedGameIDs)},
		{owner: "downloads", list: downloadManager.ReferencedGameIDs},
		{owner: "installs", list: installService.ReferencedGameIDs},
	})
	provider := metadataProvider(accountService)
	if remote, ok := provider.(catalog.RemoteCatalog); ok {
		catalogService.SetRemoteCatalog(remote)
	}
	metadataService, err := metadata.NewService(catalogService, provider)
	if err != nil {
		fatal("start metadata service", err)
	}
	deeplinkService, err := deeplink.NewService(catalogService, metadataService, appService.UILanguage)
	if err != nil {
		fatal("start link service", err)
	}
	libraryService.EnableSteam()
	libraryService.SetCoverSearch(func(ctx context.Context, title, platform string) (string, error) {
		return emulators.FindCover(ctx, metadataService.FindCover, title, platform)
	})
	libraryService.SetSaveHints(func(ctx context.Context, canonicalID string) (library.SaveHintSet, error) {
		// A save search must not hang on the network: a slower answer falls back to heuristics with the reason shown.
		ctx, cancel := context.WithTimeout(ctx, saveHintsTimeout)
		defer cancel()
		found, err := metadataService.SavePaths(ctx, canonicalID)
		if errors.Is(err, metadata.ErrNoSaveData) || errors.Is(err, metadata.ErrGameNotResolved) {
			return library.SaveHintSet{}, nil // the game has no PCGamingWiki page: heuristics take over, nothing failed
		}
		if err != nil {
			return library.SaveHintSet{}, err
		}
		return library.SaveHintSet{
			Templates: found.Windows,
			Source:    library.SaveHintSource{Source: found.Source, License: found.License, Via: found.Via, PageURL: found.PageURL},
		}, nil
	})
	libraryService.SetSteamArt(func(canonicalID string) (steamlink.Art, error) {
		files, err := metadataService.ArtFiles(canonicalID)
		if err != nil {
			return steamlink.Art{}, err
		}
		return steamlink.Art{Cover: files.Cover, Hero: files.Hero}, nil
	})
	accountSyncService, err := accountsync.NewService(
		configDir,
		account.BaseURL(),
		accountService.SessionToken,
		syncSettings{settingsService},
		syncLibrary{libraryService},
		syncCatalog{catalogService},
		syncMetadata{provider},
	)
	if err != nil {
		fatal("start account sync service", err)
	}
	accountSyncService.SetAccountID(accountService.SyncAccountID)
	discoveryService, err := discovery.NewService(settingsService, libraryService, catalogService, metadataService)
	if err != nil {
		fatal("start discovery service", err)
	}
	extlibService, err := extlib.NewService(libraryService, catalogService, metadataService)
	if err != nil {
		fatal("start external libraries service", err)
	}
	searchService := search.NewService(playableGames{libraryService}, catalogService, sourcesService)
	saveBackupService, err := savebackup.NewService(settingsService, libraryService)
	if err != nil {
		fatal("start save backup service", err)
	}
	cloudClient, err := account.NewClient(account.BaseURL(), accountService.SessionToken)
	if err != nil {
		fatal("start cloud saves client", err)
	}
	cloudSavesService, err := cloudsaves.NewService(
		configDir,
		settingsService.GetSettings,
		accountService.SessionToken,
		func(token string) (string, error) {
			id := accountService.SyncAccountID(token)
			if id == "" {
				return "", errors.New("account id is not bound to the session yet")
			}
			return id, nil
		},
		accountService.DurableAccountID,
		cloudClient,
		libraryService,
		saveBackupService,
	)
	if err != nil {
		fatal("start cloud saves service", err)
	}
	achievementsReporter, err := achievementsync.New(achievementsync.Config{
		ConfigDir: configDir,
		BaseURL:   account.BaseURL(),
		Token:     accountService.SessionToken,
		AccountID: func(token string) (string, error) {
			id := accountService.DurableAccountID(token)
			if id == "" {
				return "", errors.New("account id is not known yet")
			}
			return id, nil
		},
		Consent: func() bool { return settingsService.GetSettings().AccountSync },
		Games:   libraryService,
		IGDBID:  catalogService.IGDBIDOf,
	})
	if err != nil {
		fatal("start achievements sync", err)
	}
	achievementsService := newAchievementsService(configDir, accountService, libraryService, catalogService, appService, achievementsReporter)
	updateService, err := updates.NewService(settingsService, libraryService, sourcesService, downloadManager, installService, saveBackupService)
	if err != nil {
		fatal("start updates service", err)
	}
	installService.AddDownloadGuard(updateService.CheckDownloadDeletable)
	relocateService, err := relocate.NewService(settingsService, libraryService, downloadManager, installService, updateService)
	if err != nil {
		fatal("start relocate service", err)
	}
	updateService.SetMoveRecoveryCheck(relocateService.RecoveryPending)
	libraryService.SetMoveCopyCheck(relocateService.IsMoveCopy)
	redistService, err := redist.NewService(libraryService.FindNative)
	if err != nil {
		fatal("start redist service", err)
	}
	wrappersService, err := wrappers.NewService(configDir, nativeGames{libraryService})
	if err != nil {
		fatal("start wrappers service", err)
	}
	lanService, err := lan.NewService(settingsService, libraryService)
	if err != nil {
		fatal("start lan service", err)
	}
	selfupdateService, err := selfupdate.NewService()
	if err != nil {
		fatal("start selfupdate service", err)
	}
	if handoffMode {
		if handoffSpec.ConfigDir != configDir {
			fatal("check the hand-off config dir", fmt.Errorf("the old launcher uses %q, this one %q", handoffSpec.ConfigDir, configDir))
		}
		selfupdateService.SetHandoff(handoffSpec)
	}
	selfupdateService.SetBetaAccess(func() (string, bool, error) {
		if !settingsService.GetSettings().UpdateBetaChannel {
			return "", false, nil
		}
		return accountService.BetaToken()
	})
	discordService, err := discord.NewService(discordClientID)
	if err != nil {
		fatal("start discord presence", err)
	}
	legalService, err := legal.NewService(legalDocs)
	if err != nil {
		fatal("start legal service", err)
	}
	presenceWatcher, err := presence.New(discordService, metadataService.CoverSourceURL)
	if err != nil {
		fatal("start discord presence", err)
	}
	installService.SetTitleResolver(func(origin download.Origin) string {
		return gameTitle(catalogService, sourcesService, origin.GameID, origin.ReleaseID)
	})
	if err := libraryService.SyncTitles(func(canonicalGameID, releaseID string) string {
		return gameTitle(catalogService, sourcesService, canonicalGameID, releaseID)
	}); err != nil {
		fatal("sync library titles", err)
	}
	libraryService.SetHistoryRecorder(historyService.Record)
	downloadManager.SetHistoryRecorder(historyService.Record)
	installService.SetHistoryRecorder(historyService.Record)
	updateService.SetHistoryRecorder(historyService.Record)
	lanService.SetHistoryRecorder(historyService.Record)
	relocateService.SetHistoryRecorder(historyService.Record)
	downloadManager.SetOnCompleted(installService.HandleDownloadCompleted)
	downloadManager.SetOnStarted(installService.HandleDownloadStarted)
	downloadManager.SetOnGone(func(downloadID string) {
		if err := installService.HandleDownloadGone(downloadID); err != nil {
			slog.Error("release installs of a gone download", "download_id", downloadID, "error", err)
		}
	})
	installService.SetOnFinished(updateService.HandleInstallFinished)
	installService.SetBusyCheck(updateService.Busy)
	sourcesService.SetOnChanged(updateService.HandleSourcesRefreshed)
	sourcesService.AddRefreshListener(watchlistService.HandleSourcesRefreshed)
	libraryService.SetOnSessionEnded(updateService.HandleSessionEnded)
	libraryService.SetPlayRecorder(playlogService.Record)
	playlogService.SetTitleResolver(func(gameIDs []string) map[string]string {
		wanted := make(map[string]struct{}, len(gameIDs))
		for _, id := range gameIDs {
			wanted[id] = struct{}{}
		}
		titles := make(map[string]string, len(gameIDs))
		for _, game := range libraryService.GetHistoryGames() {
			if _, ok := wanted[game.ID]; ok {
				titles[game.ID] = game.Title
			}
		}
		return titles
	})

	var extraCompatServices []application.Service

	// Журнал совместимости набирается сам из исходов запусков: без него
	// каждый пользователь заново выясняет, какие игры на его машине не идут.
	compatService, err := compat.NewService()
	if err != nil {
		fatal("start compat service", err)
	}
	libraryService.SetOutcomeRecorder(compatService.RecordSession)
	libraryService.SetLaunchFailureRecorder(compatService.RecordLaunchFailure)
	installService.SetRepackerResolver(func(releaseID string) string {
		release, ok := sourcesService.FindRelease(releaseID)
		if !ok {
			return ""
		}
		return release.Repacker
	})
	// Общая статистика совместимости живёт рядом с журналом, но отдельно от
	// него: журнал ведётся всегда, отчёты уходят только по согласию.
	compatStats := compat.NewStatsAt(compatStatsPath(configDir))
	compatSharer, err := newCompatSharer(compatService, compatStats, configDir,
		settingsService, libraryService, catalogService)
	if err != nil {
		// Без общей статистики лаунчер полностью работоспособен: локальный
		// журнал ведётся, каталог просто молчит про чужие машины.
		slog.Error("start compat sharing", "error", err)
	} else {
		extraCompatServices = append(extraCompatServices, application.NewService(compatSharer))
	}

	// Каталог сам переводит свой идентификатор в идентификатор IGDB и спрашивает
	// уже по нему: этот колбэк зовётся под мьютексом каталога, и обращение к
	// каталогу изнутри повесило бы запрос намертво.
	catalogService.SetCompatLookup(func(igdbID string) (int, int, bool) {
		shared, ok := compatStats.Game(igdbID)
		if !ok {
			return 0, 0, false
		}
		return shared.Works, shared.Total, true
	})

	profileService, err := profile.NewService(libraryService, playlogService, catalogService, func() []string {
		return accountService.CurrentProfileSettings().Showcase
	}, func() []account.LayoutBlock {
		if layout := accountService.CurrentProfileSettings().Layout.Value; layout != nil {
			return layout.Blocks
		}
		return nil
	})
	if err != nil {
		fatal("start profile service", err)
	}
	libraryService.AddSessionWatcher(presenceWatcher)
	libraryService.AddSessionWatcher(saveBackupService)
	addLaunchHooks(libraryService, cloudSavesService, saveBackupService)
	saveBackupService.SetPlaytime(savebackup.PlaytimeFrom(playlogService, time.Now))
	libraryService.AddSessionWatcher(cloudSavesService)
	libraryService.AddSessionWatcher(achievementsService)
	playWatcher := downloadManager.PlayWatcher()
	playWatcher.Listen(lanService.SetGamesRunning)
	libraryService.AddSessionWatcher(playWatcher)
	settingsService.Subscribe(cloudSavesService.SettingsChanged)
	presenceWatcher.Apply(settingsService.GetSettings())
	settingsService.Subscribe(presenceWatcher.Apply)

	resolveGameID := func(catalogGameID string) string { return catalogService.IGDBIDOf(catalogGameID) }
	socialService, err := social.NewService(account.BaseURL(), accountService.SessionToken, socialSettings{settingsService}, resolveGameID)
	if err != nil {
		fatal("start social service", err)
	}
	messagingService, err := messaging.NewService(account.BaseURL(), accountService.SessionToken, func() bool { return settingsService.GetSettings().AccountSync })
	if err != nil {
		fatal("start messaging service", err)
	}
	onlineService, err := online.NewService(account.BaseURL(), accountService.SessionToken, resolveGameID, settingsService)
	if err != nil {
		fatal("start online service", err)
	}
	libraryService.AddSessionWatcher(onlineService)

	reviewsService, err := reviews.NewService(account.BaseURL(), accountService.SessionToken, resolveGameID)
	if err != nil {
		fatal("start reviews service", err)
	}

	var extraServices []application.Service

	var uploadLogs func(ctx context.Context) (string, error)

	// Битый или недоступный installation.json — не повод не пускать пользователя
	// играть: presence и телеметрия в этом запуске просто не поднимаются, лаунчер
	// работает дальше без них.
	identity, err := clientid.Load()
	if err != nil {
		slog.Error("load client identity", "error", err)
	} else {
		heartbeatService, err := heartbeat.NewService(identity, resolveGameID)
		if err != nil {
			fatal("start presence", err)
		}
		// The heartbeat identifies the installation and the game only under the
		// current consent: an answer to an older prompt did not cover them.
		mockOnProduction := devmock.Enabled && account.UsesProductionAPI()
		if mockOnProduction {
			slog.Info("presence heartbeat off: devmock build talks to the production API")
		}
		settingsService.Subscribe(func(s settings.Settings) {
			heartbeatService.SetPolicy(heartbeatPolicy(s, mockOnProduction))
		})
		heartbeatService.SetPolicy(heartbeatPolicy(settingsService.GetSettings(), mockOnProduction))

		// Both services ask *Allowed, never the switch itself: a switch read
		// before the consent prompt is answered holds a preselection, and
		// sending on the strength of that would be collecting from someone
		// who has not been asked yet.
		usageService, err := usagestats.NewService(identity,
			func() bool { return settingsService.GetSettings().UsageStatsAllowed() }, resolveGameID)
		if err != nil {
			fatal("start usage stats", err)
		}
		usageService.SetEnabled(settingsService.GetSettings().UsageStatsAllowed())
		settingsService.Subscribe(func(s settings.Settings) { usageService.SetEnabled(s.UsageStatsAllowed()) })

		diagnosticsService, err := diagnostics.NewService(identity,
			func() bool { return settingsService.GetSettings().DiagnosticsAllowed() })
		if err != nil {
			fatal("start diagnostics", err)
		}
		diagnosticsService.SetEnabled(settingsService.GetSettings().DiagnosticsAllowed())
		settingsService.Subscribe(func(s settings.Settings) { diagnosticsService.SetEnabled(s.DiagnosticsAllowed()) })
		diagService = diagnosticsService
		uploadLogs = func(ctx context.Context) (string, error) {
			sent, err := diagnosticsService.SendLogsContext(ctx)
			return sent.ID, err
		}
		slog.SetDefault(slog.New(diagnostics.NewLogHandler(slog.Default().Handler(), diagnosticsService)))

		libraryService.AddSessionWatcher(heartbeatService)
		libraryService.SetUsageRecorder(usageService.Record)
		downloadManager.SetUsageRecorder(usageService.Record)
		installService.SetUsageRecorder(usageService.Record)
		updateService.SetUsageRecorder(usageService.Record)

		extraServices = append(extraServices,
			application.NewService(heartbeatService),
			application.NewService(usageService),
			application.NewService(diagnosticsService),
		)
	}

	supportService, err := support.NewService(account.BaseURL(), accountService.SessionToken,
		support.Deps{Language: appService.UILanguage, UploadLogs: uploadLogs})
	if err != nil {
		fatal("start support service", err)
	}

	current := settingsService.GetSettings()

	overlayService, err := overlay.NewService(current.OverlayEnabled, current.OverlayHotkey)
	if err != nil {
		fatal("start overlay service", err)
	}
	if err := overlayService.ConfigureScreenshots(current.ScreenshotsEnabled, current.ScreenshotHotkey); err != nil {
		fatal("configure screenshot hotkey", err)
	}
	screenshotService, err := screenshots.NewService(settingsService.GetSettings, runningGames{libraryService}, metadataService.ScreenshotPreview)
	if err != nil {
		fatal("start screenshots service", err)
	}
	screenshotService.SetTitleResolver(func(gameID string) (string, bool) {
		game, err := libraryService.Find(gameID)
		if err != nil {
			return "", false
		}
		return game.Title, true
	})
	overlayService.SetScreenshotHandler(screenshotService.Capture)
	screenshotService.SetArmer(overlayService.SetScreenshotsArmed)
	libraryService.AddSessionWatcher(screenshotService)

	sysreqService, err := sysreq.NewService(metadataService)
	if err != nil {
		fatal("start requirements check", err)
	}
	gameModeWindow := &lateWindow{trayOn: func() bool { return settingsService.GetSettings().MinimizeToTray }}
	gameModeDeps := gamemode.SystemDeps()
	gameModeDeps.Settings = settingsService.GetSettings
	gameModeDeps.PID = libraryService.RunningPID
	gameModeDeps.Window = gameModeWindow
	gameModeDeps.Emit = func(name string, data any) {
		if app := application.Get(); app != nil {
			app.Event.Emit(name, data)
		}
	}
	gameModeService, err := gamemode.New(configDir, gameModeDeps)
	if err != nil {
		fatal("start game mode service", err)
	}
	libraryService.AddSessionWatcher(gameModeService)

	mediaService := media.NewService()
	diskUsageService, err := diskusage.NewService(diskusage.Deps{
		Settings:    settingsService.GetSettings,
		Library:     libraryService,
		Downloads:   downloadManager,
		Installs:    installService,
		Relocations: relocateService,
		Updates:     updateService,
		Screenshots: screenshotService,
		Snapshots:   saveBackupService,
	})
	if err != nil {
		fatal("start disk usage service", err)
	}

	var trayController *tray.Controller

	services := []application.Service{
		application.NewService(appService),
		application.NewService(navigation),
		application.NewService(deeplinkService),
		application.NewService(accountService),
		application.NewService(accountSyncService),
		application.NewService(socialService),
		application.NewService(messagingService),
		application.NewService(onlineService),
		application.NewService(reviewsService),
		application.NewService(supportService),
		application.NewService(settingsService),
		application.NewService(libraryService),
		application.NewService(emulatorService),
		application.NewService(pendingLaunches),
		application.NewService(profileService),
		application.NewService(playlogService),
		application.NewService(downloadManager),
		application.NewService(installService),
		application.NewService(titlesDictService),
		application.NewService(catalogService),
		application.NewService(sourcesService),
		application.NewService(searchService),
		application.NewService(updateService),
		application.NewService(saveBackupService),
		application.NewService(cloudSavesService),
		application.NewService(achievementsService),
		application.NewService(achievementsReporter),
		application.NewService(metadataService),
		application.NewService(sysreqService),
		application.NewService(discoveryService),
		application.NewService(extlibService),
		application.NewService(discordService),
		application.NewService(legalService),
		application.NewService(historyService),
		application.NewService(watchlistService),
		application.NewService(compatService),
		application.NewService(themeService),
		application.NewService(lanService),
		application.NewService(relocateService),
		application.NewService(redistService),
		application.NewService(wrappersService),
		// Registered whether or not telemetry ever started: the window that
		// shows what was sent must open and say "nothing" rather than fail.
		application.NewService(telemetrylog.NewService()),
		application.NewService(selfupdateService),
		application.NewService(overlayService),
		application.NewService(screenshotService),
		application.NewService(gameModeService),
		application.NewService(mediaService),
		application.NewService(diskUsageService),
	}
	services = append(services, extraServices...)
	services = append(services, extraCompatServices...)

	windowsOptions := application.WindowsOptions{
		AdditionalBrowserArgs: append(browserArgs(current.HardwareAcceleration), qaArgs...),
	}
	instanceID, err := launcherInstanceID()
	if err != nil {
		fatal("resolve single instance id", err)
	}
	if settings.IsPortable() {
		windowsOptions.WebviewUserDataPath = filepath.Join(configDir, "webview2")
	}

	// A successor starts beside the running launcher, so it must not claim the
	// single-instance role through Wails: the check would take it for a second
	// launch and exit. It claims the role itself once the old launcher is gone.
	var singleInstance *application.SingleInstanceOptions
	if !handoffMode {
		singleInstance = &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				launches.Receive(data.Args)
			},
		}
	}

	wails := application.New(application.Options{
		Name:           "Typhon",
		Description:    "Typhon game launcher",
		Windows:        windowsOptions,
		SingleInstance: singleInstance,
		Services:       services,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: application.ChainMiddleware(overlay.GuardAssets, metadataService.Middleware, screenshotService.Middleware),
		},
		Mac: application.MacOptions{
			// С включённым сворачиванием в трей приложение обязано пережить
			// закрытие окна: иначе крестик убивает лаунчер вместе с
			// загрузками, а иконка в строке меню возвращать уже нечего.
			ApplicationShouldTerminateAfterLastWindowClosed: !current.MinimizeToTray,
			// A successor runs beside the outgoing launcher as an accessory app (no
			// second Dock tile, no activation at launch) until windowhandoff.Settle
			// makes it a regular one.
			ActivationPolicy: successorActivationPolicy(handoffMode),
		},
	})

	// The dark theme's --bg; a successor opens in the outgoing window's theme.
	windowBackground := application.NewRGB(14, 15, 17)
	if handoffMode {
		r, g, b := handoffSpec.BackgroundRGB()
		windowBackground = application.NewRGB(r, g, b)
	}
	window := wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            windowTitle(),
		Width:            windowhandoff.StartWidth,
		Height:           windowhandoff.StartHeight,
		MinWidth:         windowhandoff.FloorWidth,
		MinHeight:        windowhandoff.FloorHeight,
		Frameless:        true,
		BackgroundColour: windowBackground,
		// Started from a game shortcut the launcher stays out of the way, but
		// only when the tray icon is there to bring it back: hiding a window
		// nobody can reopen leaves a process the user cannot reach.
		// A successor stays hidden until its first frame is painted, then takes
		// the old window's place (HandoffRendered).
		Hidden: handoffMode || (playRequested && current.MinimizeToTray),
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 55,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
			// Escape closes menus and dialogs in the page; AppKit would also take it
			// as "leave fullscreen" whenever the page had nothing to close.
			DisableEscapeExitsFullscreen: true,
		},
		URL: "/",
	})

	gameModeWindow.window.Store(window)

	selfupdateService.SetHandoffWindow(window)
	selfupdateService.SetHandoffBackground(themeService.Background)
	// An install, a removal, a move or a game update keeps the old launcher
	// from exiting: the update is refused until that work is done.
	selfupdateService.SetHandoffBlocker(func() bool {
		return installService.WorkRunning() || relocateService.WorkRunning() || updateService.WorkRunning()
	})
	// Before any held-back service of a successor starts: the library, the play
	// log and the history were read while the old launcher still wrote them,
	// and a save from that copy would drop its last writes.
	selfupdateService.SetBeforeGateOpens(
		accountService.ReloadBeforeGateOpens,
		libraryService.ReloadBeforeGateOpens,
		playlogService.ReloadBeforeGateOpens,
		historyService.ReloadBeforeGateOpens,
	)
	var handoffStarted chan struct{}
	if handoffMode {
		handoffStarted = make(chan struct{})
		started := sync.OnceFunc(func() { close(handoffStarted) })
		// The native window appears inside wails.Run, so it is prepared from the
		// first event that finds it there. If preparing fails the window is shown
		// plainly: a visible start still lets the old launcher hand over, a
		// window left hidden draws nothing and the hand-over times out.
		preparer := windowhandoff.NewPreparer(window, handoffSpec.Geometry)
		prepareHandoffWindow := func() {
			prepared, err := preparer.Try()
			if prepared && err != nil {
				slog.Warn("prepare the hand-off window, showing it plainly", "error", err)
				window.Show()
			}
			started()
		}
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			prepareHandoffWindow()
		})
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			prepareHandoffWindow()
		})
	} else {
		// Wails learns the screens and makes the native window inside wails.Run.
		// On Windows the screens are known while the services start, before the
		// window is made: the last service sizes its options there. Elsewhere,
		// and as the check after it, the window is fitted from the first event
		// that finds it and the screens. Wails shows the window once its first
		// page has loaded: the macOS navigation hook runs before that show, the
		// Windows one beside it, and the runtime-ready event is the last chance.
		startFitter := windowhandoff.NewStartFitter(window, current.UIScale)
		logStartFit := func(trigger string, fit windowhandoff.StartFit) {
			slog.Info("start window measured against its screen", "trigger", trigger, "screen", fit.Screen,
				"work", fit.Work, "from", fit.From, "to", fit.To, "least", fit.Least, "resized", fit.Resized)
		}
		wails.RegisterService(application.NewService(&beforeWindow{run: func() {
			if fit, done := startFitter.BeforeNative(); done {
				logStartFit("before the window", fit)
			}
		}}))
		fitStartWindow := func(trigger string) {
			if fit, done := startFitter.Try(); done {
				logStartFit(trigger, fit)
			}
		}
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			fitStartWindow("application started")
		})
		for _, navigated := range []events.WindowEventType{events.Mac.WebViewDidFinishNavigation, events.Windows.WebViewNavigationCompleted} {
			window.RegisterHook(navigated, func(*application.WindowEvent) {
				fitStartWindow("navigation finished")
			})
		}
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			fitStartWindow("runtime ready")
		})
	}

	chatDesktop := messaging.NewDesktop(context.Background(), wails, window)
	messagingService.SetNotifier(chatDesktop.Notify, chatDesktop.Clear)
	chatDesktop.SetSuppress(overlayService.Visible)
	defer chatDesktop.Close()
	overlayService.Attach(wails)
	portable := settings.IsPortable()
	owner := protocolOwner{production: productionBuild, portable: portable, qa: qaTitleSuffix != ""}
	if err := registerProtocol(owner, os.Executable, protocolreg.InstallDir, protocolreg.Register); err != nil {
		slog.Warn("register typhon protocol", "component", "app", "operation", "register_protocol", "error", err)
	}
	autostartManager := autostart.ForPlatform(wails.Autostart)
	if portable {
		autostartManager = autostart.Unsupported("автозапуск недоступен в портативном режиме")
	}
	autostartService, err := autostart.NewService(autostartManager)
	if err != nil {
		fatal("start autostart service", err)
	}
	recentCtx, stopRecent := context.WithCancel(context.Background())
	recent := &recentMenu{
		fetch:    func() []tray.Game { return trayGames(libraryService.RecentGames(tray.MaxRecent)) },
		language: appService.UILanguage,
		open:     func() { trayController.Open() },
		quit:     func() { trayController.Quit() },
		play:     func(id string) { playFromTray(outsidePlayer, id, func() { trayController.Open() }) },
		stop:     func(id string) { stopFromTray(libraryService, id, func() { trayController.Open() }) },
	}
	recent.setGames(recent.fetch())
	menuRefresh := tray.NewCoalescer(recentCtx, recentRefreshDelay, recent.refresh)
	refreshJumpList := jumpListRefresher(libraryService, appService.UILanguage, jumpListAllowed(portable, qaTitleSuffix != ""))
	var listRefresh *tray.Coalescer
	if refreshJumpList != nil {
		listRefresh = tray.NewCoalescer(recentCtx, recentRefreshDelay, refreshJumpList)
	}
	recentChanged := func() {
		menuRefresh.Trigger()
		if listRefresh != nil {
			listRefresh.Trigger()
		}
	}
	for _, name := range []string{"game:started", "game:stopped", library.EventUpdated} {
		unsubscribe := wails.Event.On(name, func(*application.CustomEvent) { recentChanged() })
		defer unsubscribe()
	}
	settingsService.Subscribe(func(settings.Settings) { recentChanged() })
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		recent.running.Store(true)
		recentChanged()
	})
	// The first of our shutdown hooks: a launch accepted after this would be dropped.
	wails.OnShutdown(func() { refuseLaunchesOnQuit(selfupdateService, instance.Quitting) })
	// A refresh that reaches InvokeSync after the UI loop has stopped would wait
	// on it forever, so the menu is cut off from refreshes as shutdown begins.
	wails.OnShutdown(func() {
		recent.running.Store(false)
		stopRecent()
		waitBounded("tray click handlers", shutdownWaitLimit, recent.async.Close)
	})
	defer func() {
		stopRecent()
		menuRefresh.Close()
		waitBounded("tray menu refresh", shutdownWaitLimit, menuRefresh.Wait)
		if listRefresh != nil {
			listRefresh.Close()
			waitBounded("jump list refresh", shutdownWaitLimit, listRefresh.Wait)
		}
	}()

	trayController, err = tray.New(windowControl{window: window}, func() (tray.Tray, error) {
		return newSystemTray(wails, recent)
	}, wails.Quit)
	if err != nil {
		fatal("start tray controller", err)
	}
	if err := settingsService.AddApplier(func(prev, next settings.Settings) error {
		if prev.LaunchOnStartup == next.LaunchOnStartup {
			return nil
		}
		return autostartService.Apply(next.LaunchOnStartup)
	}); err != nil {
		fatal("register autostart applier", err)
	}
	if err := settingsService.AddApplier(func(prev, next settings.Settings) error {
		if prev.MinimizeToTray == next.MinimizeToTray {
			return nil
		}
		return trayController.Apply(next.MinimizeToTray)
	}); err != nil {
		fatal("register tray applier", err)
	}
	if err := settingsService.AddApplier(overlayService.Apply); err != nil {
		fatal("register overlay applier", err)
	}
	// Remote control has its own device id, like compat sharing: the
	// telemetry installation id must not become linked to the account.
	remoteDeviceID := ""
	if remoteIdentity, err := clientid.LoadAt(filepath.Join(configDir, "remote-device.json")); err != nil {
		slog.Error("load remote control device id", "error", err)
	} else {
		remoteDeviceID = remoteIdentity.InstallationID
	}
	stopRemoteControl, err := startRemoteControl(context.Background(), remoteControlDeps{
		installationID: remoteDeviceID,
		token:          accountService.SessionToken,
		downloads:      downloadManager,
		manager:        downloadManager,
		releases:       sourcesService,
		library:        libraryService,
		settings:       settingsService,
		messaging:      messagingService,
	})
	if err != nil {
		fatal("start discord remote control", err)
	}
	wails.OnShutdown(stopRemoteControl)
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { catalogTrimmer.Start() })
	wails.OnShutdown(func() { waitBounded("catalog trim", shutdownWaitLimit, catalogTrimmer.Stop) })

	// A locked-down registry or a refused tray icon must not keep the launcher
	// from starting: the toggle in settings goes through SaveSettingsPatch, which
	// runs the same appliers and does report the failure to the user.
	if !portable {
		if err := autostartService.Apply(current.LaunchOnStartup); err != nil {
			slog.Error("apply autostart", "error", err)
		}
	}
	if err := trayController.Apply(current.MinimizeToTray); err != nil {
		slog.Error("apply tray", "error", err)
	}

	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if trayController.CloseRequested() {
			event.Cancel()
			return
		}
		// Трея нет — значит возвращать окно будет нечем. На macOS выход по
		// закрытию последнего окна отключён ради трея, поэтому без этого
		// вызова остался бы процесс без окна и без иконки.
		wails.Quit()
	})

	// Services have all started by the time either event fires. A start that
	// hides the window in the tray is judged by ApplicationStarted: nothing
	// promises that a hidden webview reports its runtime as ready.
	if playRequested && current.MinimizeToTray {
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			startGuard.Succeeded()
		})
	} else {
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			startGuard.Succeeded()
		})
	}

	if playRequested {
		// PlayGame нужен контекст из ServiceStartup, а сервисы стартуют только
		// внутри wails.Run: вызов до него ярлык с холодного старта отклонял.
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			playFromShortcut(outsidePlayer, playReq, func() { window.Show() })
		})
	}

	// Launches that reached the running instance during start-up wait here: the
	// tray controller exists and the services have their contexts only once the
	// application is running.
	if urlEventCarriesLink(runtime.GOOS) {
		wails.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(event *application.ApplicationEvent) {
			launches.Receive(launchFromURL(event.Context().URL()))
		})
	}
	handleLaunch := func(args []string) {
		handleSecondLaunch(args, outsidePlayer, trayController, navigation, func(route string) { emitNavigate(application.Get(), route) })
	}
	// A launch that reaches this launcher while it hands itself over is set
	// aside: the successor does not repeat it. If the hand-over fails, the last
	// one is acted on here after all.
	selfupdateService.SetLaunchReplay(func(args []string) { runRecovered(handleLaunch, args) })
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		launches.Ready(func(args []string) {
			if selfupdateService.HoldLaunch(args) {
				slog.Info("second launch held: the launcher is handing itself over", "args", argsForLog(args))
				return
			}
			handleLaunch(args)
		})
	})

	if handoffMode {
		handoffCtx, stopHandoff := context.WithCancel(wails.Context())
		quitSuccessor := successorQuit(handoffCtx, application.InvokeAsync, wails.Quit)
		selfupdateService.SetSuccessorQuit(quitSuccessor)
		// However the successor is quit (tray, the window, the session ending),
		// the wait for the old launcher ends before the services stop: left
		// running, it could ask to quit a main loop that is already ending.
		wails.OnShutdown(stopHandoff)
		var takenOver instance.Listener
		handoffDone := make(chan struct{})
		defer func() {
			stopHandoff()
			// The take-over goroutine sets takenOver; it returns once the
			// context is cancelled, so the listener is read only after it.
			<-handoffDone
			if takenOver != nil {
				if err := takenOver.Close(); err != nil {
					slog.Warn("stop the second launch receiver", "component", "app", "error", err)
				}
			}
		}()
		go func() {
			defer close(handoffDone)
			// If the old process died before our first frame, even an
			// immediate takeover failure needs a live native event loop.
			select {
			case <-handoffCtx.Done():
				return
			case <-handoffStarted:
			}
			err := selfupdateService.CompleteHandoff(handoffCtx, func() error {
				l, err := instance.Takeover(handoffCtx, instanceID, launches.Receive)
				if err != nil {
					return err
				}
				takenOver = l
				return nil
			})
			if err != nil {
				// Without the single-instance role this process must not go
				// on beside whatever holds it. The old launcher, if it is
				// still alive, keeps its window.
				slog.Error("complete the hand-off", "component", "app", "error", err)
				quitSuccessor()
			}
		}()
	}

	slog.Info("typhon starting", "version", app.Version)
	if err := wails.Run(); err != nil {
		fatal("run application", err)
	}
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
	client, err := typhonapi.New(account.BaseURL(), accountService.SessionToken)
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
	client, err := typhonapi.New(account.BaseURL(), accountService.SessionToken)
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
		env.CrossOver = rt.Version
	case errors.Is(err, wine.ErrNotInstalled):
	default:
		return compat.Env{}, fmt.Errorf("detect CrossOver: %w", err)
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
