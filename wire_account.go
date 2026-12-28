package main

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/achievementsync"
	"typhon/internal/cloudsaves"
	"typhon/internal/compat"
	"typhon/internal/discord"
	"typhon/internal/discovery"
	"typhon/internal/download"
	"typhon/internal/extlib"
	"typhon/internal/lan"
	"typhon/internal/legal"
	"typhon/internal/messaging"
	"typhon/internal/online"
	"typhon/internal/presence"
	"typhon/internal/profile"
	"typhon/internal/redist"
	"typhon/internal/relocate"
	"typhon/internal/reviews"
	"typhon/internal/savebackup"
	"typhon/internal/search"
	"typhon/internal/selfupdate"
	"typhon/internal/social"
	"typhon/internal/updates"
	"typhon/internal/wrappers"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (d *launcherDeps) wireAccount() {
	var err error
	d.achievementsReporter, err = achievementsync.New(achievementsync.Config{
		ConfigDir: d.configDir,
		BaseURL:   account.BaseURL(),
		Session:   d.accountService.SessionAccess(),
		AccountID: func(token string) (string, error) {
			id := d.accountService.DurableAccountID(token)
			if id == "" {
				return "", errors.New("account id is not known yet")
			}
			return id, nil
		},
		Consent: func() bool { return d.settingsService.GetSettings().AccountSync },
		Games:   d.libraryService,
		IGDBID:  d.catalogService.IGDBIDOf,
	})
	if err != nil {
		fatal("start achievements sync", err)
	}
	d.achievementsService = newAchievementsService(d.profileDir, d.accountService, d.libraryService, d.catalogService, d.appService, d.achievementsReporter)
	d.accountSyncService, err = accountsync.NewService(
		d.configDir,
		account.BaseURL(),
		d.accountService.SessionAccess(),
		syncSettings{d.settingsService},
		syncLibrary{svc: d.libraryService, log: d.playlogService, unlocks: d.achievementsService},
		syncCatalog{d.catalogService},
		syncMetadata{d.provider},
	)
	if err != nil {
		fatal("start account sync service", err)
	}
	d.accountSyncService.SetAccountID(d.accountService.SyncAccountID)
	d.accountService.SetLocalProfile(func(owner string, commit func() error) error {
		dir, err := accountsync.ProfileDir(d.configDir, owner)
		if err != nil {
			return err
		}
		if dir != d.profileDir && (d.installService.WorkRunning() || d.relocateService.WorkRunning() || d.updateService.WorkRunning()) {
			return errors.New("finish game installation, move or update before switching profiles")
		}
		if err := d.accountSyncService.SelectProfile(owner, commit); err != nil {
			return err
		}
		d.profileDir = dir
		return nil
	})
	d.discoveryService, err = discovery.NewService(d.settingsService, d.libraryService, d.catalogService, d.metadataService)
	if err != nil {
		fatal("start discovery service", err)
	}
	d.extlibService, err = extlib.NewService(d.libraryService, d.catalogService, d.metadataService)
	if err != nil {
		fatal("start external libraries service", err)
	}
	d.searchService = search.NewService(playableGames{d.libraryService}, d.catalogService, d.sourcesService)
	d.saveBackupService, err = savebackup.NewService(d.settingsService, d.libraryService)
	if err != nil {
		fatal("start save backup service", err)
	}
	cloudClient, err := account.NewClient(account.BaseURL(), d.accountService.SessionAccess())
	if err != nil {
		fatal("start cloud saves client", err)
	}
	d.cloudSavesService, err = cloudsaves.NewService(
		d.configDir,
		d.settingsService.GetSettings,
		d.accountService.SessionToken,
		func(token string) (string, error) {
			id := d.accountService.SyncAccountID(token)
			if id == "" {
				return "", errors.New("account id is not bound to the session yet")
			}
			return id, nil
		},
		d.accountService.DurableAccountID,
		cloudClient,
		d.libraryService,
		d.saveBackupService,
	)
	if err != nil {
		fatal("start cloud saves service", err)
	}
	d.updateService, err = updates.NewService(d.settingsService, d.libraryService, d.sourcesService, d.downloadManager, d.installService, d.saveBackupService)
	if err != nil {
		fatal("start updates service", err)
	}
	d.installService.AddDownloadGuard(d.updateService.CheckDownloadDeletable)
	d.relocateService, err = relocate.NewService(d.settingsService, d.libraryService, d.downloadManager, d.installService, d.updateService)
	if err != nil {
		fatal("start relocate service", err)
	}
	d.updateService.SetMoveRecoveryCheck(d.relocateService.RecoveryPending)
	d.libraryService.SetMoveCopyCheck(d.relocateService.IsMoveCopy)
	d.redistService, err = redist.NewService(d.libraryService.FindNative)
	if err != nil {
		fatal("start redist service", err)
	}
	d.wrappersService, err = wrappers.NewService(d.configDir, nativeGames{d.libraryService})
	if err != nil {
		fatal("start wrappers service", err)
	}
	d.lanService, err = lan.NewService(d.settingsService, d.libraryService)
	if err != nil {
		fatal("start lan service", err)
	}
	d.selfupdateService, err = selfupdate.NewService()
	if err != nil {
		fatal("start selfupdate service", err)
	}
	if d.handoffMode {
		if d.handoffSpec.ConfigDir != d.configDir {
			fatal("check the hand-off config dir", fmt.Errorf("the old launcher uses %q, this one %q", d.handoffSpec.ConfigDir, d.configDir))
		}
		d.selfupdateService.SetHandoff(d.handoffSpec)
	}
	d.selfupdateService.SetBetaAccess(func() (string, bool, error) {
		if !d.settingsService.GetSettings().UpdateBetaChannel {
			return "", false, nil
		}
		return d.accountService.BetaToken()
	})
	d.discordService, err = discord.NewService(discordClientID)
	if err != nil {
		fatal("start discord presence", err)
	}
	d.legalService, err = legal.NewService(legalDocs)
	if err != nil {
		fatal("start legal service", err)
	}
	presenceWatcher, err := presence.New(d.discordService, d.metadataService.CoverSourceURL)
	if err != nil {
		fatal("start discord presence", err)
	}
	d.installService.SetTitleResolver(func(origin download.Origin) string {
		return gameTitle(d.catalogService, d.sourcesService, origin.GameID, origin.ReleaseID)
	})
	if err := d.libraryService.SyncTitles(func(canonicalGameID, releaseID string) string {
		return gameTitle(d.catalogService, d.sourcesService, canonicalGameID, releaseID)
	}); err != nil {
		fatal("sync library titles", err)
	}
	d.libraryService.SetHistoryRecorder(d.historyService.Record)
	d.downloadManager.SetHistoryRecorder(d.historyService.Record)
	d.installService.SetHistoryRecorder(d.historyService.Record)
	d.updateService.SetHistoryRecorder(d.historyService.Record)
	d.lanService.SetHistoryRecorder(d.historyService.Record)
	d.relocateService.SetHistoryRecorder(d.historyService.Record)
	d.downloadManager.SetOnCompleted(d.installService.HandleDownloadCompleted)
	d.downloadManager.SetOnStarted(d.installService.HandleDownloadStarted)
	d.downloadManager.SetOnGone(func(downloadID string) {
		if err := d.installService.HandleDownloadGone(downloadID); err != nil {
			slog.Error("release installs of a gone download", "download_id", downloadID, "error", err)
		}
	})
	d.installService.SetOnFinished(d.updateService.HandleInstallFinished)
	d.installService.SetBusyCheck(d.updateService.Busy)
	d.sourcesService.SetOnChanged(d.updateService.HandleSourcesRefreshed)
	d.sourcesService.AddRefreshListener(d.watchlistService.HandleSourcesRefreshed)
	d.libraryService.SetOnSessionEnded(d.updateService.HandleSessionEnded)
	d.libraryService.SetPlayRecorder(d.playlogService.Record)
	d.playlogService.SetTitleResolver(func(gameIDs []string) map[string]string {
		wanted := make(map[string]struct{}, len(gameIDs))
		for _, id := range gameIDs {
			wanted[id] = struct{}{}
		}
		titles := make(map[string]string, len(gameIDs))
		for _, game := range d.libraryService.GetHistoryGames() {
			if _, ok := wanted[game.ID]; ok {
				titles[game.ID] = game.Title
			}
		}
		return titles
	})

	// Журнал совместимости набирается сам из исходов запусков: без него
	// каждый пользователь заново выясняет, какие игры на его машине не идут.
	d.compatService, err = compat.NewService()
	if err != nil {
		fatal("start compat service", err)
	}
	d.libraryService.SetOutcomeRecorder(d.compatService.RecordSession)
	d.libraryService.SetLaunchFailureRecorder(d.compatService.RecordLaunchFailure)
	d.installService.SetRepackerResolver(func(releaseID string) string {
		release, ok := d.sourcesService.FindRelease(releaseID)
		if !ok {
			return ""
		}
		return release.Repacker
	})
	// Общая статистика совместимости живёт рядом с журналом, но отдельно от
	// него: журнал ведётся всегда, отчёты уходят только по согласию.
	compatStats := compat.NewStatsAt(compatStatsPath(d.configDir))
	compatSharer, err := newCompatSharer(d.compatService, compatStats, d.configDir,
		d.settingsService, d.libraryService, d.catalogService)
	if err != nil {
		// Без общей статистики лаунчер полностью работоспособен: локальный
		// журнал ведётся, каталог просто молчит про чужие машины.
		slog.Error("start compat sharing", "error", err)
	} else {
		d.extraCompatServices = append(d.extraCompatServices, application.NewService(compatSharer))
	}

	// Каталог сам переводит свой идентификатор в идентификатор IGDB и спрашивает
	// уже по нему: этот колбэк зовётся под мьютексом каталога, и обращение к
	// каталогу изнутри повесило бы запрос намертво.
	d.catalogService.SetCompatLookup(func(igdbID string) (int, int, bool) {
		shared, ok := compatStats.Game(igdbID)
		if !ok {
			return 0, 0, false
		}
		return shared.Works, shared.Total, true
	})

	d.profileService, err = profile.NewService(d.libraryService, d.playlogService, d.catalogService, func() []string {
		return d.accountService.CurrentProfileSettings().Showcase
	}, func() []account.LayoutBlock {
		if layout := d.accountService.CurrentProfileSettings().Layout.Value; layout != nil {
			return layout.Blocks
		}
		return nil
	})
	if err != nil {
		fatal("start profile service", err)
	}
	d.libraryService.AddSessionWatcher(presenceWatcher)
	d.libraryService.AddSessionWatcher(d.saveBackupService)
	addLaunchHooks(d.libraryService, d.cloudSavesService, d.saveBackupService)
	d.saveBackupService.SetPlaytime(savebackup.PlaytimeFrom(d.playlogService, time.Now))
	d.libraryService.AddSessionWatcher(d.cloudSavesService)
	d.libraryService.AddSessionWatcher(d.achievementsService)
	playWatcher := d.downloadManager.PlayWatcher()
	playWatcher.Listen(d.lanService.SetGamesRunning)
	d.libraryService.AddSessionWatcher(playWatcher)
	d.settingsService.Subscribe(d.cloudSavesService.SettingsChanged)
	presenceWatcher.Apply(d.settingsService.GetSettings())
	d.settingsService.Subscribe(presenceWatcher.Apply)

	d.resolveGameID = func(catalogGameID string) string { return d.catalogService.IGDBIDOf(catalogGameID) }
	d.socialService, err = social.NewService(account.BaseURL(), d.accountService.SessionAccess(), socialSettings{d.settingsService}, d.resolveGameID)
	if err != nil {
		fatal("start social service", err)
	}
	d.messagingService, err = messaging.NewService(account.BaseURL(), d.accountService.SessionAccess(), func() bool { return d.settingsService.GetSettings().AccountSync })
	if err != nil {
		fatal("start messaging service", err)
	}
	d.onlineService, err = online.NewService(account.BaseURL(), d.accountService.SessionAccess(), d.resolveGameID, d.settingsService)
	if err != nil {
		fatal("start online service", err)
	}
	d.libraryService.AddSessionWatcher(d.onlineService)

	d.reviewsService, err = reviews.NewService(account.BaseURL(), d.accountService.SessionAccess(), d.resolveGameID)
	if err != nil {
		fatal("start reviews service", err)
	}
}
