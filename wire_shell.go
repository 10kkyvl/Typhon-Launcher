package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"typhon/internal/app"
	"typhon/internal/autostart"
	"typhon/internal/clientid"
	"typhon/internal/diskusage"
	"typhon/internal/gamemode"
	"typhon/internal/instance"
	"typhon/internal/library"
	"typhon/internal/media"
	"typhon/internal/messaging"
	"typhon/internal/overlay"
	"typhon/internal/protocolreg"
	"typhon/internal/screenshots"
	"typhon/internal/settings"
	"typhon/internal/sysreq"
	"typhon/internal/telemetrylog"
	"typhon/internal/tray"
	"typhon/internal/windowhandoff"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func (d *launcherDeps) wireShell(ctx context.Context) {
	current := d.settingsService.GetSettings()

	overlayService, err := overlay.NewService(current.OverlayEnabled, current.OverlayHotkey)
	if err != nil {
		fatal("start overlay service", err)
	}
	if err := overlayService.ConfigureScreenshots(current.ScreenshotsEnabled, current.ScreenshotHotkey); err != nil {
		fatal("configure screenshot hotkey", err)
	}
	screenshotService, err := screenshots.NewService(d.settingsService.GetSettings, runningGames{d.libraryService}, d.metadataService.ScreenshotPreview)
	if err != nil {
		fatal("start screenshots service", err)
	}
	screenshotService.SetTitleResolver(func(gameID string) (string, bool) {
		game, err := d.libraryService.Find(gameID)
		if err != nil {
			return "", false
		}
		return game.Title, true
	})
	overlayService.SetScreenshotHandler(screenshotService.Capture)
	screenshotService.SetArmer(overlayService.SetScreenshotsArmed)
	d.libraryService.AddSessionWatcher(screenshotService)

	sysreqService, err := sysreq.NewService(d.metadataService)
	if err != nil {
		fatal("start requirements check", err)
	}
	gameModeWindow := &lateWindow{trayOn: func() bool { return d.settingsService.GetSettings().MinimizeToTray }}
	gameModeDeps := gamemode.SystemDeps()
	gameModeDeps.Settings = d.settingsService.GetSettings
	gameModeDeps.PID = d.libraryService.RunningPID
	gameModeDeps.Window = gameModeWindow
	gameModeDeps.Emit = func(name string, data any) {
		if app := application.Get(); app != nil {
			app.Event.Emit(name, data)
		}
	}
	gameModeService, err := gamemode.New(d.configDir, gameModeDeps)
	if err != nil {
		fatal("start game mode service", err)
	}
	d.libraryService.AddSessionWatcher(gameModeService)

	mediaService := media.NewService()
	diskUsageService, err := diskusage.NewService(diskusage.Deps{
		Settings:    d.settingsService.GetSettings,
		Library:     d.libraryService,
		Downloads:   d.downloadManager,
		Installs:    d.installService,
		Relocations: d.relocateService,
		Updates:     d.updateService,
		Screenshots: screenshotService,
		Snapshots:   d.saveBackupService,
	})
	if err != nil {
		fatal("start disk usage service", err)
	}

	var trayController *tray.Controller

	services := []application.Service{
		application.NewService(d.appService),
		application.NewService(d.navigation),
		application.NewService(d.deeplinkService),
		application.NewService(d.accountService),
		application.NewService(d.accountSyncService),
		application.NewService(d.socialService),
		application.NewService(d.messagingService),
		application.NewService(d.onlineService),
		application.NewService(d.reviewsService),
		application.NewService(d.supportService),
		application.NewService(d.settingsService),
		application.NewService(d.libraryService),
		application.NewService(d.emulatorService),
		application.NewService(d.pendingLaunches),
		application.NewService(d.profileService),
		application.NewService(d.playlogService),
		application.NewService(d.downloadManager),
		application.NewService(d.installService),
		application.NewService(d.titlesDictService),
		application.NewService(d.catalogService),
		application.NewService(d.sourcesService),
		application.NewService(d.searchService),
		application.NewService(d.updateService),
		application.NewService(d.saveBackupService),
		application.NewService(d.cloudSavesService),
		application.NewService(d.achievementsService),
		application.NewService(d.achievementsReporter),
		application.NewService(d.metadataService),
		application.NewService(sysreqService),
		application.NewService(d.discoveryService),
		application.NewService(d.extlibService),
		application.NewService(d.discordService),
		application.NewService(d.legalService),
		application.NewService(d.historyService),
		application.NewService(d.watchlistService),
		application.NewService(d.compatService),
		application.NewService(d.themeService),
		application.NewService(d.lanService),
		application.NewService(d.relocateService),
		application.NewService(d.redistService),
		application.NewService(d.wrappersService),
		// Registered whether or not telemetry ever started: the window that
		// shows what was sent must open and say "nothing" rather than fail.
		application.NewService(telemetrylog.NewService()),
		application.NewService(d.selfupdateService),
		application.NewService(overlayService),
		application.NewService(screenshotService),
		application.NewService(gameModeService),
		application.NewService(mediaService),
		application.NewService(diskUsageService),
	}
	services = append(services, d.extraServices...)
	services = append(services, d.extraCompatServices...)

	windowsOptions := application.WindowsOptions{
		AdditionalBrowserArgs: append(browserArgs(current.HardwareAcceleration), d.qaArgs...),
	}
	instanceID, err := launcherInstanceID()
	if err != nil {
		fatal("resolve single instance id", err)
	}
	if settings.IsPortable() {
		windowsOptions.WebviewUserDataPath = filepath.Join(d.configDir, "webview2")
	}

	// A successor starts beside the running launcher, so it must not claim the
	// single-instance role through Wails: the check would take it for a second
	// launch and exit. It claims the role itself once the old launcher is gone.
	var singleInstance *application.SingleInstanceOptions
	if !d.handoffMode {
		singleInstance = &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				d.launches.Receive(data.Args)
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
			Middleware: application.ChainMiddleware(overlay.GuardAssets, d.metadataService.Middleware, screenshotService.Middleware),
		},
		Mac: application.MacOptions{
			// С включённым сворачиванием в трей приложение обязано пережить
			// закрытие окна: иначе крестик убивает лаунчер вместе с
			// загрузками, а иконка в строке меню возвращать уже нечего.
			ApplicationShouldTerminateAfterLastWindowClosed: !current.MinimizeToTray,
			// A successor runs beside the outgoing launcher as an accessory app (no
			// second Dock tile, no activation at launch) until windowhandoff.Settle
			// makes it a regular one.
			ActivationPolicy: successorActivationPolicy(d.handoffMode),
		},
	})

	// The dark theme's --bg; a successor opens in the outgoing window's theme.
	windowBackground := application.NewRGB(14, 15, 17)
	if d.handoffMode {
		r, g, b := d.handoffSpec.BackgroundRGB()
		windowBackground = application.NewRGB(r, g, b)
	}
	// Started from a game shortcut the launcher stays out of the way, but
	// only when the tray icon is there to bring it back: hiding a window
	// nobody can reopen leaves a process the user cannot reach.
	// A successor stays hidden until its first frame is painted, then takes
	// the old window's place (HandoffRendered).
	startHidden := d.handoffMode || (d.playRequested && current.MinimizeToTray)
	window := wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            windowTitle(),
		Width:            windowhandoff.StartWidth,
		Height:           windowhandoff.StartHeight,
		MinWidth:         windowhandoff.FloorWidth,
		MinHeight:        windowhandoff.FloorHeight,
		Frameless:        !app.NativeWindowControls(),
		BackgroundColour: windowBackground,
		Hidden:           startHidden,
		Mac: application.MacWindow{
			Backdrop: application.MacBackdropTranslucent,
			TitleBar: application.MacTitleBarHidden,
			// Escape closes menus and dialogs in the page; AppKit would also take it
			// as "leave fullscreen" whenever the page had nothing to close.
			DisableEscapeExitsFullscreen: true,
		},
		URL: "/",
	})

	gameModeWindow.window.Store(window)

	d.selfupdateService.SetHandoffWindow(window)
	d.selfupdateService.SetHandoffBackground(d.themeService.Background)
	// An install, a removal, a move or a game update keeps the old launcher
	// from exiting: the update is refused until that work is done.
	d.selfupdateService.SetHandoffBlocker(func() bool {
		return d.installService.WorkRunning() || d.relocateService.WorkRunning() || d.updateService.WorkRunning()
	})
	// Before any held-back service of a successor starts: the library, the play
	// log and the history were read while the old launcher still wrote them,
	// and a save from that copy would drop its last writes.
	d.selfupdateService.SetBeforeGateOpens(
		d.accountService.ReloadBeforeGateOpens,
		d.libraryService.ReloadBeforeGateOpens,
		d.playlogService.ReloadBeforeGateOpens,
		d.historyService.ReloadBeforeGateOpens,
	)
	var handoffStarted chan struct{}
	if d.handoffMode {
		handoffStarted = make(chan struct{})
		started := sync.OnceFunc(func() { close(handoffStarted) })
		// The native window appears inside wails.Run, so it is prepared from the
		// first event that finds it there. If preparing fails the window is shown
		// plainly: a visible start still lets the old launcher hand over, a
		// window left hidden draws nothing and the hand-over times out.
		preparer := windowhandoff.NewPreparer(window, d.handoffSpec.Geometry)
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
		// that finds it and the screens. Wails queues the Windows navigation
		// event without waiting for its hooks before showing the window.
		// When the chosen screen might require another resize, keep the window
		// hidden through that fit. The macOS hook already precedes the show.
		deferWindowsShow := runtime.GOOS == "windows" && application.System.IsDesktop() && !startHidden
		startFitter := windowhandoff.NewStartFitter(window, current.UIScale)
		logStartFit := func(trigger string, fit windowhandoff.StartFit) {
			slog.Info("start window measured against its screen", "trigger", trigger, "screen", fit.Screen,
				"work", fit.Work, "from", fit.From, "to", fit.To, "least", fit.Least, "resized", fit.Resized)
		}
		wails.RegisterService(application.NewService(&beforeWindow{run: func() {
			if fit, done := startFitter.BeforeNative(deferWindowsShow); done {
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
				if deferWindowsShow {
					application.InvokeSync(startFitter.ShowAfterFit)
				}
			})
		}
		if deferWindowsShow {
			for _, event := range []events.WindowEventType{events.Windows.WindowShow, events.Common.WindowClosing} {
				window.RegisterHook(event, func(*application.WindowEvent) {
					startFitter.CancelShow()
				})
			}
		}
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			fitStartWindow("runtime ready")
		})
	}

	chatDesktop := messaging.NewDesktop(ctx, wails, window)
	d.messagingService.SetNotifier(chatDesktop.Notify, chatDesktop.Clear)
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
	recentCtx, stopRecent := context.WithCancel(ctx)
	recent := &recentMenu{
		fetch:    func() []tray.Game { return trayGames(d.libraryService.RecentGames(tray.MaxRecent)) },
		language: d.appService.UILanguage,
		open:     func() { trayController.Open() },
		quit:     func() { trayController.Quit() },
		play:     func(id string) { playFromTray(d.outsidePlayer, id, func() { trayController.Open() }) },
		stop:     func(id string) { stopFromTray(d.libraryService, id, func() { trayController.Open() }) },
	}
	recent.setGames(recent.fetch())
	menuRefresh := tray.NewCoalescer(recentCtx, recentRefreshDelay, recent.refresh)
	refreshJumpList := jumpListRefresher(d.libraryService, d.appService.UILanguage, jumpListAllowed(portable, qaTitleSuffix != ""))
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
	d.settingsService.Subscribe(func(settings.Settings) { recentChanged() })
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		recent.running.Store(true)
		recentChanged()
	})
	// The first of our shutdown hooks: a launch accepted after this would be dropped.
	wails.OnShutdown(func() { refuseLaunchesOnQuit(d.selfupdateService, instance.Quitting) })

	memory := new(backgroundMemory)
	d.libraryService.AddSessionWatcher(memory)
	for _, event := range []events.WindowEventType{
		events.Common.WindowMinimise, events.Common.WindowUnMinimise,
		events.Common.WindowHide, events.Common.WindowShow,
	} {
		window.RegisterHook(event, func(*application.WindowEvent) { memory.windowEvent(event) })
	}
	wails.OnShutdown(memory.close)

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
	if err := d.settingsService.AddApplier(func(prev, next settings.Settings) error {
		if prev.LaunchOnStartup == next.LaunchOnStartup {
			return nil
		}
		return autostartService.Apply(next.LaunchOnStartup)
	}); err != nil {
		fatal("register autostart applier", err)
	}
	if err := d.settingsService.AddApplier(func(prev, next settings.Settings) error {
		if prev.MinimizeToTray == next.MinimizeToTray {
			return nil
		}
		return trayController.Apply(next.MinimizeToTray)
	}); err != nil {
		fatal("register tray applier", err)
	}
	if err := d.settingsService.AddApplier(overlayService.Apply); err != nil {
		fatal("register overlay applier", err)
	}
	// Remote control has its own device id, like compat sharing: the
	// telemetry installation id must not become linked to the account.
	remoteDeviceID := ""
	if remoteIdentity, err := clientid.LoadAt(filepath.Join(d.configDir, "remote-device.json")); err != nil {
		slog.Error("load remote control device id", "error", err)
	} else {
		remoteDeviceID = remoteIdentity.InstallationID
	}
	stopRemoteControl, err := startRemoteControl(ctx, remoteControlDeps{
		installationID: remoteDeviceID,
		access:         d.accountService.SessionAccess(),
		downloads:      d.downloadManager,
		manager:        d.downloadManager,
		releases:       d.sourcesService,
		library:        d.libraryService,
		settings:       d.settingsService,
		messaging:      d.messagingService,
	})
	if err != nil {
		fatal("start discord remote control", err)
	}
	wails.OnShutdown(stopRemoteControl)
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { d.catalogTrimmer.Start() })
	wails.OnShutdown(func() { waitBounded("catalog trim", shutdownWaitLimit, d.catalogTrimmer.Stop) })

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
	if d.playRequested && current.MinimizeToTray {
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			d.startGuard.Succeeded()
		})
	} else {
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			d.startGuard.Succeeded()
		})
	}

	if d.playRequested {
		// PlayGame нужен контекст из ServiceStartup, а сервисы стартуют только
		// внутри wails.Run: вызов до него ярлык с холодного старта отклонял.
		wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			playFromShortcut(d.outsidePlayer, d.playReq, func() { window.Show() })
		})
	}

	// Launches that reached the running instance during start-up wait here: the
	// tray controller exists and the services have their contexts only once the
	// application is running.
	if urlEventCarriesLink(runtime.GOOS) {
		wails.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(event *application.ApplicationEvent) {
			d.launches.Receive(launchFromURL(event.Context().URL()))
		})
	}
	handleLaunch := func(args []string) {
		handleSecondLaunch(args, d.outsidePlayer, trayController, d.navigation, func(route string) { emitNavigate(application.Get(), route) })
	}
	// A launch that reaches this launcher while it hands itself over is set
	// aside: the successor does not repeat it. If the hand-over fails, the last
	// one is acted on here after all.
	d.selfupdateService.SetLaunchReplay(func(args []string) { runRecovered(handleLaunch, args) })
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		d.launches.Ready(func(args []string) {
			if d.selfupdateService.HoldLaunch(args) {
				slog.Info("second launch held: the launcher is handing itself over", "args", argsForLog(args))
				return
			}
			handleLaunch(args)
		})
	})

	//nolint:contextcheck // Takeover must end with wails.Context() even while the process still runs shutdown hooks.
	d.runWindow(wails, instanceID, handoffStarted)
}

func (d *launcherDeps) runWindow(wails *application.App, instanceID string, handoffStarted <-chan struct{}) {
	if d.handoffMode {
		handoffCtx, stopHandoff := context.WithCancel(wails.Context())
		quitSuccessor := successorQuit(handoffCtx, application.InvokeAsync, wails.Quit)
		d.selfupdateService.SetSuccessorQuit(quitSuccessor)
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
			err := d.selfupdateService.CompleteHandoff(handoffCtx, func() error {
				l, err := instance.Takeover(handoffCtx, instanceID, d.launches.Receive)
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
