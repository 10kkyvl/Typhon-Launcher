package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"typhon/internal/account"
	"typhon/internal/accountsync"
	"typhon/internal/achievements"
	"typhon/internal/achievementsync"
	"typhon/internal/app"
	"typhon/internal/catalog"
	"typhon/internal/cloudsaves"
	"typhon/internal/compat"
	"typhon/internal/deeplink"
	"typhon/internal/diagnostics"
	"typhon/internal/discord"
	"typhon/internal/discovery"
	"typhon/internal/download"
	"typhon/internal/emulators"
	"typhon/internal/extlib"
	"typhon/internal/history"
	"typhon/internal/install"
	"typhon/internal/lan"
	"typhon/internal/legal"
	"typhon/internal/library"
	"typhon/internal/messaging"
	"typhon/internal/metadata"
	"typhon/internal/online"
	"typhon/internal/platform"
	"typhon/internal/playlog"
	"typhon/internal/profile"
	"typhon/internal/redist"
	"typhon/internal/relocate"
	"typhon/internal/reviews"
	"typhon/internal/savebackup"
	"typhon/internal/search"
	"typhon/internal/selfupdate"
	"typhon/internal/settings"
	"typhon/internal/social"
	"typhon/internal/sources"
	"typhon/internal/steamlink"
	"typhon/internal/support"
	"typhon/internal/theme"
	"typhon/internal/titlesdict"
	"typhon/internal/updates"
	"typhon/internal/watchlist"
	"typhon/internal/wrappers"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type launcherDeps struct {
	diagService   *diagnostics.Service
	launches      *secondLaunches
	handoffSpec   selfupdate.HandoffSpec
	handoffMode   bool
	qaArgs        []string
	navigation    *NavigationService
	playReq       playRequest
	playRequested bool
	configDir     string
	profileDir    string
	startGuard    *selfupdate.StartGuard

	settingsService   *settings.Service
	appService        *app.Service
	accountService    *account.Service
	historyService    *history.Service
	themeService      *theme.Service
	libraryService    *library.Service
	emulatorService   *emulators.Service
	pendingLaunches   *PendingLaunchService
	outsidePlayer     promptingPlayer
	playlogService    *playlog.Service
	downloadManager   *download.Manager
	installService    *install.Service
	titlesDictService *titlesdict.Service
	catalogService    *catalog.Service
	sourcesService    *sources.Service
	watchlistService  *watchlist.Service
	catalogTrimmer    *catalogTrim
	provider          metadata.Provider
	metadataService   *metadata.Service
	deeplinkService   *deeplink.Service

	accountSyncService   *accountsync.Service
	discoveryService     *discovery.Service
	extlibService        *extlib.Service
	searchService        *search.Service
	saveBackupService    *savebackup.Service
	cloudSavesService    *cloudsaves.Service
	achievementsReporter *achievementsync.Service
	achievementsService  *achievements.Service
	updateService        *updates.Service
	relocateService      *relocate.Service
	redistService        *redist.Service
	wrappersService      *wrappers.Service
	lanService           *lan.Service
	selfupdateService    *selfupdate.Service
	discordService       *discord.Service
	legalService         *legal.Service
	extraCompatServices  []application.Service
	compatService        *compat.Service
	profileService       *profile.Service
	resolveGameID        func(string) string
	socialService        *social.Service
	messagingService     *messaging.Service
	onlineService        *online.Service
	reviewsService       *reviews.Service

	extraServices  []application.Service
	supportService *support.Service
}

func (d *launcherDeps) wireSettings() {
	var err error
	d.accountService, err = account.NewService()
	if err != nil {
		fatal("start account service", err)
	}
	owner, err := d.accountService.LocalOwner()
	if err != nil {
		fatal("read local account", err)
	}
	d.profileDir, err = accountsync.StartupProfileDir(d.configDir, owner)
	if err != nil {
		fatal("select local account files", err)
	}
	d.settingsService, err = settings.NewServiceAt(filepath.Join(d.profileDir, "settings.json"))
	if err != nil {
		fatal("start settings service", err)
	}
	d.appService = app.NewService(d.settingsService)
	d.accountService.SetLanguage(d.appService.ServerLanguage)
	d.accountService.OnSessionRejected(func() {
		platform.Emit(account.EventSessionRejected, account.SessionRejected{})
	})
	d.accountService.SetAcceptedTerms(func() string { return d.settingsService.GetSettings().LegalAcceptedVersion })
	d.settingsService.Subscribe(func(settings.Settings) { d.accountService.SyncTerms() })
}

func consoleCoverSource(find emulators.CoverSource) emulators.CoverSource {
	return func(ctx context.Context, title string, accept func([]string) bool) (string, error) {
		cover, err := find(ctx, title, accept)
		if errors.Is(err, metadata.ErrNoMatch) {
			return "", emulators.ErrCoverNotFound
		}
		return cover, err
	}
}

func (d *launcherDeps) wireCore(ctx context.Context) {
	var err error
	d.historyService, err = history.NewService()
	if err != nil {
		fatal("start history service", err)
	}
	d.themeService, err = theme.NewService()
	if err != nil {
		fatal("start theme service", err)
	}
	d.libraryService, err = library.NewServiceIn(d.profileDir)
	if err != nil {
		fatal("start library service", err)
	}
	d.emulatorService, err = emulators.NewService(d.settingsService)
	if err != nil {
		fatal("start emulators service", err)
	}
	d.libraryService.SetEmulatorResolver(d.emulatorService.Resolve)
	d.pendingLaunches = newPendingLaunchService(d.libraryService, func(needed PendingLaunch) {
		emitLaunchPending(application.Get(), needed)
	})
	d.outsidePlayer = promptingPlayer{player: d.libraryService, prompts: d.pendingLaunches}
	d.playlogService, err = playlog.NewServiceAt(filepath.Join(d.profileDir, "playlog.json"))
	if err != nil {
		fatal("start playlog service", err)
	}
	d.downloadManager, err = download.NewManager(d.settingsService)
	if err != nil {
		fatal("start download manager", err)
	}
	d.installService, err = install.NewService(d.settingsService, d.downloadManager, d.libraryService)
	if err != nil {
		fatal("start install service", err)
	}
	d.downloadManager.SetOriginCheck(d.installService.CheckDownloadOrigin)
	d.downloadManager.SetDeleteGuard(d.installService.CheckDownloadDeletable)
	d.titlesDictService, err = titlesdict.NewService()
	if err != nil {
		fatal("start title dictionary service", err)
	}
	d.catalogService, err = catalog.NewService()
	if err != nil {
		fatal("start catalog service", err)
	}
	// Recommendations consume a compact snapshot so catalog ranking stays
	// independent from the library package and can rank the complete catalog
	// before pagination. Session counts make a single short launch insufficient
	// evidence of a preference.
	d.catalogService.SetRecommendationLibrarySource(func() []catalog.RecommendationLibraryItem {
		games := d.libraryService.GetGames()
		sessions := d.playlogService.Since(time.Unix(0, 0))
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
	d.libraryService.SetCanonicalIdentity(d.catalogService.SameGame)
	d.sourcesService, err = sources.NewService(d.settingsService, d.catalogService)
	if err != nil {
		fatal("start sources service", err)
	}
	d.installService.SetReleaseIdentity(func(releaseID string) (install.ReleaseIdentity, bool) {
		release, ok := d.sourcesService.FindRelease(releaseID)
		if !ok {
			return install.ReleaseIdentity{}, false
		}
		identity := install.ReleaseIdentity{SourceID: release.SourceID, Platform: release.Platform}
		if release.CanonicalGameID != nil {
			identity.GameID = *release.CanonicalGameID
		}
		return identity, true
	}, d.catalogService.SameGame)
	d.watchlistService, err = watchlist.NewService(d.sourcesService, d.catalogService)
	if err != nil {
		fatal("start watchlist service", err)
	}
	// Downloads and installs read their lists in ServiceStartup: the trim
	// waits for every service to start (catalogTrim.Start, below).
	d.catalogTrimmer = newCatalogTrim(ctx, d.catalogService, []catalogReferences{
		{owner: "sources", list: readList(d.sourcesService.ReferencedGameIDs)},
		{owner: "library", list: profileReferences(d.configDir, d.libraryService)},
		{owner: "watch list", list: readList(d.watchlistService.ReferencedGameIDs)},
		{owner: "downloads", list: d.downloadManager.ReferencedGameIDs},
		{owner: "installs", list: d.installService.ReferencedGameIDs},
	})
	d.provider = metadataProvider(d.accountService)
	if remote, ok := d.provider.(catalog.RemoteCatalog); ok {
		d.catalogService.SetRemoteCatalog(remote)
	}
	d.metadataService, err = metadata.NewService(d.catalogService, d.provider)
	if err != nil {
		fatal("start metadata service", err)
	}
	d.catalogTrimmer.prune = d.metadataService.PruneCaches
	d.deeplinkService, err = deeplink.NewService(d.catalogService, d.metadataService, d.appService.UILanguage)
	if err != nil {
		fatal("start link service", err)
	}
	d.libraryService.EnableSteam()
	consoleCovers := consoleCoverSource(d.metadataService.FindCover)
	d.libraryService.SetCoverSearch(func(ctx context.Context, title, platform string) (string, error) {
		return emulators.FindCover(ctx, consoleCovers, title, platform)
	})
	d.libraryService.SetSaveHints(func(ctx context.Context, canonicalID string) (library.SaveHintSet, error) {
		// A save search must not hang on the network: a slower answer falls back to heuristics with the reason shown.
		ctx, cancel := context.WithTimeout(ctx, saveHintsTimeout)
		defer cancel()
		found, err := d.metadataService.SavePaths(ctx, canonicalID)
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
	d.libraryService.SetSteamArt(func(canonicalID string) (steamlink.Art, error) {
		files, err := d.metadataService.ArtFiles(canonicalID)
		if err != nil {
			return steamlink.Art{}, err
		}
		return steamlink.Art{Cover: files.Cover, Hero: files.Hero}, nil
	})
}
