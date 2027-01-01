# Typhon Launcher — End-to-end flows

Each flow: entry point → key functions in order → state reads/writes → filesystem/process side effects → invariants → error paths. Symbols are `path::Func`. State paths are relative to `<ConfigDir>` unless they start with `<Library>` (see `DEBUGGING.md` §5). Working tree of 2026-09-11; [INDEX.md](INDEX.md) explains freshness and evidence limits.

## 1. App startup

1. `main.go::main`: `second_instance.go::handOffLaunch` before logging (not for workers or `--handoff`; Windows, `internal/instance`): a running launcher takes the launch and this process exits; a launcher that has begun quitting answers "quitting" (`instance.Quitting` from `refuseLaunchesOnQuit`, the first `OnShutdown` hook; skipped for a hand-off, `HandoffInProgress`, and for an update or rollback this run handed to its worker, `RestartPending`), and the launch waits until that process has exited (the early mutex is claimable), then starts as the first instance with its own arguments (INFO `second launch waited for the quitting launcher to exit`), or hands over to another waiter that won; past the hand-over's 30 s it ends as handed over without opening anything, one stderr line `Typhon: launch not opened, the previous launcher is still quitting` (logging is not up yet). macOS is not covered: it relies on Wails' check in `application.New` (step 5), and a launch that meets a quitting launcher there is lost → `app.InitLogging` (failure logged, not fatal) → `redact.SetLocal` → CLI dispatch (`--install-worker`, `--install-broker`, `--selfupdate-worker` exit after running; `--play` parsed by `playTarget`).
2. `titles.Ready` (embedded dictionary) — fatal on error.
3. `wireSettings` connects the app and account to settings. `wireCore` connects the local services, catalog and metadata. `wireAccount` adds the sync and play paths, update services, watchers and account features. Constructors register their callbacks as the required services become available (ARCHITECTURE §4).
4. `wireTelemetry` installs heartbeat, usage reporters and the diagnostics log handler if the installation identity loads. Support can run without a log uploader. `wireShell` sets up the remaining desktop services before it registers the complete list with Wails.
5. `application.New` with all services, `SingleInstance` (second launch → `--play` forwarded to `PlayGameProfile` through `outsidePlayer` (§8 2d), or `tray.Open`), window (hidden when started via shortcut and `MinimizeToTray`), autostart/tray appliers, `WindowClosing` hook (tray hide vs `Quit`). The window is created 1440×900 with the 960×600 floor, the screen being unknown until `wails.Run`; unless the start is a hand-off successor, `windowhandoff.StartFitter` then fits it to its screen once (`StartSize`: the start size when it fits the work area with a margin, else the largest that does, never under the floor at the saved interface scale capped by the work area): on Windows `BeforeNative` sizes the options from the last service's `ServiceStartup` (`start_window.go::beforeWindow`), before the native window exists, holding the minimum at zero until `Try` gives it back; elsewhere, and as the check after it, `Try` runs from `ApplicationStarted`, the navigation-finished hook and `WindowRuntimeReady`, whichever first finds the native window and the screens. Windows can choose a smaller monitor after sizing the options. When that could shrink the window again, a visible start defers its first show to the navigation hook after `Try` returns. A manual open or close cancels that pending show. One INFO line per step: `start window measured against its screen` with `trigger`.
6. `wails.Run` → each service's `ServiceStartup(ctx)` runs. Recovery work per service (see §14): `library/watch.go::ServiceStartup` detection loop; `download/manager.go::ServiceStartup` load → client → sweep metainfo → `restore` + `tick`; `install/service.go::ServiceStartup` resume/finalize/interrupt + sweeps; `updates/service.go::ServiceStartup` load six stores → demote states → `recoverJournals` → `housekeeping` → `checkAll`; `relocate/service.go::ServiceStartup` → `recoverJobs`; `sources` schedule loop; `selfupdate` outcome pickup + periodic check; `metadata`, `accountsync`, `social`, `online`, `heartbeat`, `usagestats`, `diagnostics`, `compat.Sharer`, `lan`, `titlesdict`, `discord`.
7. `ApplicationStarted` → `catalog_trim.go::catalogTrim.Start` (background, once): waits for startups the hand-over held back (`handoffgate.Wait`, `Settled`), then `trimCatalog` compacts the catalog against the lists of sources, library (`CanonicalGameID` and a console card's `Emulation.CatalogGameID`), watch list (entries and alerts), downloads and installs; a list that is not read (`download.state_unread`, the installs' not-loaded error) skips the trim for this start with a WARN. Shutdown cancels a trim not begun and waits (bounded) for a running one.
   Once compaction succeeds, `metadata.PruneCaches` waits for the variant sweep and reads `catalog.MetadataOwners`. Media and Steam information use game IDs, including server aliases and redirects. Save-path hints use the shared IGDB ID or `steam:<id>`. A failed or skipped trim leaves all three caches alone. The cleanup compares snapshots again before writing each index and removes pictures only after committing the media index.

State: every constructor loads its file(s); a corrupt file (not `ErrNotExist`) is fatal for constructors, and a `ServiceStartup` error makes `wails.Run` return (`error starting service '<name>'`) → `main.go::fatal("run application")` — the launcher exits either way. Invariants: I-1, I-2 (`INVARIANTS.md`). Errors: `startup failed stage=<name>` in `typhon.log`.

Frontend: `App.svelte` runs `init*()` for every store (subscribe + initial fetch); `authState` gate shows boot/consent/auth screens before `AppShell`.

## 2. Source / catalog refresh

Entry: UI `sources.Service.AddSource(url)` / `AddSourceFile(path)` / `RefreshSource(id)` / `RefreshAll`, or `sources/service.go::scheduleLoop` (1 min tick, per-source interval from `SourceRefreshInterval`: manual/1h/6h/12h/24h; failures back off via `retryDelay` ≤ 1 h). `AddSource` saves the source before its first refresh; when that refresh fails it answers `sources.added_refresh_failed` wrapping the refresh error, and the source stays.

1. `sources/service.go::refresh`: mark `StatusUpdating`, emit `source:updated`; `fetchFeed` → preview cache, or `feed.ReadFile` (file source), or `feed.Fetch` (conditional GET with ETag/Last-Modified through `feed/guard.go::NewClient`, private hosts refused, redirects re-validated, 64 MiB / 60 s limits, Cloudflare challenge → distinct error).
   Only an add may consume a preview, and only once. Removing a source
   invalidates its pending preview. A refresh with no local releases requests
   a full feed. A replacement response replaces both HTTP validators even
   when one or both headers are missing.
2. `parseIncoming` checks a release snapshot for HTTP 304 or calls `parseFeedEntries` for a new feed. `sources/titlecache.go` verifies optional `titleDigests` from `sources.json` against blocks of 256 stored releases and the active dictionary. Matching blocks supply parsed fields and query keys for identical raw titles, hints and target versions. Missing or stale blocks fall back to parsing. Bump `titleCacheVersion` when changing parsing, repacker detection, spellings or query key construction. Dictionary contents have their own fingerprint. `resolveRemoteReleases` still checks expiry, server rules and game availability before the local merge.
3. `sources/settle.go` merges by `DistributionID` with a legacy identity fallback, keeps manual matches and computes counts on a private list. When an edit changes the published list, the refresh repeats the local work with the same feed and answers. Progress callbacks run outside the mutex.
4. `commitRefreshLocked` reserves writes and releases the mutex while it saves changed releases and then `sources.json`. Readers can still inspect the last published state. If the second file fails, publish only the durable releases and mark the source degraded. A successful refresh emits `source:updated` and release events, then notifies listeners. `storage.SaveList` streams release and catalog rows into the atomic replacement file. `storage.LoadList` reads release rows individually and uses the standard document decoder for unusual envelopes.
5. On a fetch, merge or release write failure, `fail` records the error and health, emits `source:error` with a redacted URL and schedules a retry. Cancellation before the commit leaves the release file intact.

Catalog reads and search use `GetGame` and `TitlesOf`. Browsing a preview alone leaves `catalog.json` untouched. Changes to saved games are written atomically to `catalog-changes.json` against a specific revision of `catalog.json`. Back up both files together. Readers keep the previous games until the save succeeds. A full save or a page bringing the total above 512 changed rows folds them into a new snapshot. A leftover changes file from a different revision is ignored. Older launchers read only the base snapshot.

Opening a card through `services/sources.ts` calls `Promote` and can be retried after a failed save. `ConfirmMatch` uses the ID returned by promotion, including when a preview acquired a local identity meanwhile. Background art lookup uses only stored games. Local title rules come from `match_overrides.json`.

## 3. Search

The top search bar calls `search/search.go::Service.Search`. It reads installed games and the first `catalog.BrowseGames` page, then asks `sources.ReleaseStats` for the games and aliases in that page. The page can come from the remote catalog or the offline cache. The library's genre filter uses `catalog.GameGenresByIDs` to load only IDs, aliases and genres.

## 4. Download

Entry: release → `sources.PrepareDownload(releaseID)` → `DownloadRequest{URIs, Origin}` → UI `download.Manager.FetchMetadata(source)` → `StartDownloadFrom(infoHash, destination, selected, origin)`. Non-UI entry for updates/repair: `tasks.go::AddTask`.

1. `fetch.go::FetchMetadata`: under one lock — duplicate check, pending check, `hashBusyLocked`, `m.reserved[hash]=reservation{}` (`reservation.discarded` records a `DiscardMetadata` that came while a Start held the hash); add to `meta/`, wait `GotInfo` (90 s); `torrent.go::validateInfo` (path safety); `store.saveMetainfo` (`torrents/<hash>.torrent`); move into `m.pending`.
2. `StartDownloadFrom`: `checkOrigin` first (also `tasks.go::AddTask`; wired by `install.NewService`: `checkImageOrigin`, then for a console request `image_auto.go::checkImageRelease` against the release the sources hold, which refuses a game or console other than the release's with `install.image_release_mismatch`; a release the sources do not list, another source, an unmatched release or a PC request passes); take pending + reserve hash in one section; `MkdirAll(destination)`; `requiredBytes` → `checkFreeSpace` (stat error = refusal); re-add with real storage (`newStorage`: flat / in-place); `setPriorities`; `watchWriteErrors`; persist the proposed queue to `downloads.json`; publish the item and its engine after success; `download:added`; `onStarted` → `install.HandleDownloadStarted` (may raise a broker, §6); usage `download_started`; `schedule` (≤ `MaxActiveDownloads`). A failed Start (`download.add_torrent_failed`, `download.metainfo_not_saved`, `download.save_failed`, `download.state_unread`) hands the fetched torrent back to `pending` (`fetch.go::handBack`, re-adding the probe from the metainfo already in hand), so the next Start needs no fetch. When nothing waits (no pending torrent at Start; the client was stopped or replaced meanwhile; the client refuses the probe), the error carries `download.metadata_required` in front of its cause, except for `download.state_unread`, which stays first (`giveUpLocked`). A `DiscardMetadata` that arrives while a Start holds the hash wins: after a failed Start nothing waits and the error is the Start's own cause; a Start that succeeds keeps its download. `remote/add.go::addFailed` reports the cause behind `metadata_required` (`uierr.Codes`), since the bot never fetches again. On `download.metadata_required` `AddDownloadModal` fetches the same source once by itself, keeping the chosen files by path, the folder and the install options, and asks in a notice for Start again. Any failed fetch is said on the dialog's source step by its code in a `Notice` whose Retry fetches the same source; closing cancels the fetch in flight by the source it was started with.
   Big Picture's two start paths do the same once on that code: the game page through `lib/bigpicture/gameDownload.ts` (`GameDownloadFlow.start` answers with the fetch, `kept` = the choices by path), the downloads page with that file's helpers (`nothingWaiting`, `choicesByPath`, `keptChoices`). Each lands on its files step with the desktop's "press Start again" line and Start focused; a failed fetch is said as that page says one, with its Retry, which keeps the choices; nothing fetches by itself again.
3. Every 250 ms, `tick` samples progress, speeds, ETA and stalls (2 min). The `download:progress` event omits files. `DownloadDetailsModal` reads on open, on status changes and once a second during a download. For more than 40 known files it requests a window through `GetFilePage` and refreshes it on scroll. Smaller lists use `Get`. Verification updates file bytes when it ends. Progress persists at most every 5 s. When `Downloaded >= Total`, there is no job and all selected pieces have been hashed, `idleLocked` clears speeds and stalls, sets ETA to −1 and enters `verifying` before `spawnVerifyLocked`.
4. `verifyCompletion` (`beginJob` exclusivity) → `verify.go::verifyFilesOnDisk` (missing/`.part`/truncated/oversized/AV) → `completeLocked`: `completed`, `SeedAfterDownload` (seed or `detachEngineLocked`), persist (not rolled back), usage, `download:completed`, history `downloaded`, `onCompleted` → `install.HandleDownloadCompleted` (§5).

Queue writers take `lockQueue` before checking the current state. A save
captures detached records, releases `mu` during JSON encoding and atomic file
replacement, then takes `mu` again to apply the result. Other writers wait
without holding `mu`. `Get`, `List` and `ByOrigin` read the published items,
so a pending admission, removal or reorder stays private. Background progress
and terminal states remain visible if the disk fails. `download:degraded`
reports the failure and clears on the next successful save.

Pause/Resume/ForceStart: state check → save candidate (corrective event on failure) → engine gate → emit → `schedule`. `MoveUp`/`MoveDown`/`MoveTo(id, position)` (queued downloads only; `MoveTo` places among the queued ones in one write): publish the new order after saving it, then `download:reordered` `ReorderedEvent{IDs}` (every download id in the manager's order), emitted under `m.mu` so the last event carries the final order; a move to the place already held writes and emits nothing. The frontend (`lib/stores/downloads.ts`, `lib/downloads/order.ts::followOrder`) sorts its list by the ids and reads nothing again; its first read of the list is `initDownloads` (listeners first, then `List`: `downloadsLoaded`; a failed first read is kept in `downloadsLoadError`, Retry = `reloadDownloads`).

`Cancel` calls `discard(id, true)`. It saves the queue without the task, releases the
installer broker, cancels the job and emits `download:removed`. The tracked teardown
drops the engine. It removes unfinished data only when the download has an exclusive
root outside an in-place installation. `Remove` always keeps the files.

`DeleteData` accepts completed downloads outside in-place installations. It journals
the paths in `cleanup.json` before dropping the queue record and stopping any seed.
A flat download removes only its own files via `os.OpenRoot`. For other downloads,
`root` and `rootKind` identify what the torrent wrote. A directory owns its tree.
Only a single-file torrent can own a sibling `.part`, and neither of its two paths
can authorize recursive removal. A legacy record needs matching torrent metadata
to recover a missing type. Otherwise cancellation keeps the data and `DeleteData`
returns `download.root_unknown`. Disk cleanup also refuses untyped journal entries.

Restart: `loadLocked` demotes downloading/verifying/metadata → queued; `restore` → `restoreOne` (`reserveHashExcept`, `reattach` from cached metainfo or magnet, `settleRestored` re-verifies outside the lock) → paused/queued/downloading. No client ⇒ everything non-terminal `failed` (`download.no_client`).

Invariants: I-11 (one lock for check+act on infohash), I-6 (goroutines tracked, no start while closing), I-3 (persist before engine gating, rollback on failure), I-10 (`removeContent` root; flat handled separately). Errors: `download.*` codes → `frontend/src/lib/install/installErrors.ts`.

On a network change, a settled download can skip a full recheck. Opening a
`.part` file clears its completion bits. `recoverPartPieces` rechecks the
previously verified pieces that lost their bits before resuming. An explicit
pause survives another disconnect during metadata recovery or verification.
A normal resume after pausing an offline force-start returns the download to
the queue. When pausing an active transfer, the launcher also withdraws its
file requests and restores the saved selection on resume.

## 5. Installation

`download.SetOnCompleted` calls `install/service.go::HandleDownloadCompleted` for a finished
download. Only `Origin.Purpose == PurposeRelease` can trigger automatic installation.

- For a PC release, `auto.go::autoInstallFor` checks the per-download override or
  `Settings.AutoInstall`. `InspectDownload` must report `Plan.CanAutoInstall`,
  `ownDestination(Type, Silent)` must allow the target and there must be enough
  free space before the callback calls `Start`.
- For a console release (`Origin.Platform != ""`), `image_auto.go::installImageDownload`
  calls `startCompleted`. `beginImageAttempt` coalesces the completion callback with
  `resumeImageInstalls` at startup. `recordImageRefusal` keeps a visible failed record
  for manual retry. The current download's `ImageAttempted` marker prevents a late
  event from recreating a dismissed refusal.
- For manual installation, the UI calls `InspectDownload(downloadID)` and then
  `Start(downloadID, StartOptions{Destination, Mode, Type, InstallerPath})`.
- For an update, `updates/apply.go::installInto` calls `Start` with `Unattended`
  and `SkipRegister`.

1. `Start`: for a console `Platform`, `checkImageInstall` (the stored origin against the release's game and console) before anything is recorded or moved; refuse second active install for the download (`install.busy`); `inspect.go::Inspect` (file → archive/msi/exe; `normalizeRoot`; msi → installer exe chain (`orderInstallers`, engine mix refused) → dominant archive ≥80 % → portable when `installedLayout`); UI `Type`/`InstallerPath` overrides validated (`ManualInstaller`); for own destinations: absolute, `destAvailable`, `Owned = controlled(Type)`, `checkSpace`; portable `Mode` (seeding forces `copy`); record `pending`, persist with rollback, `spawnLocked`, `install:started`.
2. `flow.go::run` by type:
   - Before publishing a controlled installation, `reclaimPartial` checks for an
     existing `<dest>.partial` against earlier records. A folder with unknown
     ownership or the only remaining copy of a moved game blocks admission.
     Approved cleanup journals the `.removing` path before renaming the tree.
     The job checks the temporary path is still free when it starts.
   - Portable installs use one rename for a same-volume move when possible.
     Otherwise `CopyDirVerified` copies to `.partial`, then `commit` and `finalize`
     install and register the game. Portable and archive installs publish the
     staged tree with a rename on the destination volume. A locked staging
     folder fails the commit so recovery cannot register an incomplete copy.
     Move mode retires the source after registration.
     After a legacy move consumed the source, `recoverMovePartial` compares every
     file in the destination to the corresponding prefix in `.partial` by SHA-256.
     It rechecks the two directory trees and journals removal of the redundant
     copy. Unexpected paths or changed files leave both copies in place.
   - archive: `extracting` → `archive.go::ExtractArchive` (`EstimateExtracted` first; `safeJoin` per entry) into `.partial` → `commitExtracted` (drops single wrapper dir) → `finalize`.
   - installer: `takeSnapshot(installRoots)` + `readUninstallEntries` + shell baseline → silent (`runSilent`: `rememberInstallerDestination`, per-chain `runSpec` with state/inf/cancel paths and broker hand-off, `trackInstallSize` 2 s, `runSilentChain` forgives Inno "Installation process succeeded." crashes, `silentDestination` re-locates real output, `setRemoval` (Owned if dir did not exist before or matches `OwnedDestination`; uninstall entry via `pickUninstall`; registry read error ⇒ `UninstallUnknown`), `dropShortcuts`, `finalize`) or interactive (`setExternal`, exit 0/3010, snapshot diff → candidates → `pickInstallDir` → `waitForUser`). `Unattended` + interactive ⇒ `install.needs_user`.
3. On Windows, `runner_windows.go` uses a process, a job object and `installguard.Start` (elevation in §6). On macOS, `runner_darwin.go` runs the `installguard.exe` bridge in a CrossOver bottle or a standalone Wine prefix. For a new private Wine prefix, `wine.Manager.initPrefix` runs `wineboot.exe -i` before the bridge is staged. The devmock runner simulates the installer. `msiexec` always uses an absolute path (`exec.go::systemExecutable`).
4. `finalize`: `verifying`; exe = existing or `exepicker/detect.go::FindExecutables` → `HighConfidence` auto-pick / `Unattended` top / `waitForUser` (`waiting_for_user`, candidates listed; UI `ConfirmExecutable` → `validExecutable`).
5. `complete`: `verifyInstall` (if `VerifyAfterInstall`) → `detectVersion` (release metadata → PE version → version files) → `register` → `library.RegisterInstalled(InstalledGame{…, Owned, Uninstall, ReleaseID, DistributionID, Repacker…})` (marker written) → `prepareRuntime` (darwin bottle, warn-only) → `CreateShortcut` (warn-only) → `completed`+`GameID` → `install:completed` → `applyCleanup` (`InstallCleanupPolicy=delete` and not seeding ⇒ `download.DeleteData`) → `notifyFinished` → `updates.HandleInstallFinished` → history `installed`.

Cancel: `Cancel` refuses while an interactive installer window is open (`install.external_runs`); otherwise job ctx cancel → copy/extract abort, or runner kills the tree (Windows `TerminateJobObject`; darwin cancel file; elevated worker cancel marker + 30 s then terminate but status stays `failed` with `install.installer_not_confirmed_stopped` and the directory is kept). Result `cancelled`, `.partial` swept. Both retry modes check that the record is eligible and the download and destination are free before inspection and again under lock before starting the worker. An interactive retry requires a failed or interrupted external installer. A live worker blocks a retry. For a refused image, `checkImageInstall` runs again. A manually chosen installer survives re-planning.

State: `installations.json` (every transition, rollback on persist failure), `<Library>/Games/<name>.partial`, `installer-<id>.log`, worker/broker files. Invariants: I-3 (every transition persisted with rollback), I-4 (hash before deleting `ContentRoot`), I-5 (single copy recoverable: `sweepPartial`/`recoverMovePartial`), I-10 (never delete a dir an installer may write to), I-15 (`validExecutable`, `checkSpace` fail on unknown). Errors: `install.*` codes.

## 6. Elevated worker and broker (Windows; devmock mimics)

- Ahead of time: `download.SetOnStarted` → `broker_host.go::HandleDownloadStarted` (release purpose, `Origin.ElevateAhead`, elevation available, auto-install on, `auto.go::InstallerLikely`) → `startBroker`: `broker-<downloadID>/pin.json` (content root, library root, state dir), `alive` heartbeat 30 s, `startElevated(self --install-broker <dir>)` → one UAC prompt while the user is present. `RunBroker` polls 500 ms: `spec.json` validated against the pin, consumed before running (`runWorkerSpec`), `abort` ⇒ exit, heartbeat stale 2 min ⇒ abandoned, 12 h ⇒ expired. `DropBroker` on download gone/completed-without-install/`runInstaller` exit.
- At install: `elevated.go::elevatedRunner.run`: `clearWorkerCancel`, per-attempt `Run` token, `worker-<id>-spec.json`; hand-off to the broker (write `spec.json`, wait `Gone`) or `startElevated(self --install-worker <spec>)` (`ShellExecuteExW runas`, `ERROR_CANCELLED` ⇒ `install.elevation_declined`). Poll `worker-<id>-state.json` every 250 ms; accept only `Done && Run == run`; ctx cancel ⇒ write `worker-<id>-cancel`, wait 30 s, terminate, still `install.installer_not_confirmed_stopped`.
- Worker (`worker_run.go::runWorkerSpec`): state `discovering` (Inno `/SAVEINF` component discovery, `components.go` filtering per `InstallSkipShortcuts/Extras`) → `installing` → final `{Code, Done, Error, Cancelled}`; cancel watcher polls the marker.
- Restart with a live worker: `service.go::ServiceStartup` → `transientWorkerStatus` → `spawnResumeWatcher` (2 s) → `finishResumed` (`markResumedOwnership`: Owned only if `OwnedDestination == Destination`, `UninstallUnknown=true`) → `finalize`.

## 7. Executable detection

Three entry points share `exepicker/detect.go`: (a) after install — `flow.go::finalize` (`FindExecutables(Destination, Name)`, `HighConfidence`, else `waitForUser` → UI `ConfirmExecutable`); (b) discovery — `discovery/scan.go::executableFor` (current exe → marker's `MarkerExecutable` → `detect` = `FindExecutables`+`HighConfidence`, else the folder is skipped for review); (c) manual — UI `library.Service.SetExecutable(id, path)` after `app.Service.SelectGameExecutable` (darwin runs `exepicker` inside the bottle via `platform/executable_darwin.go`). Scoring in `scoreExe` (depth, `binDirs`, arch dirs, server/editor penalties, title similarity, Unity/Godot data pair, `shipping`, size); exclusions in `excludedExe`/`skippedDirs`. Launch requires the exe to exist (`library.executable_missing`) and, after a move, `library/relocate.go::Relocate` rebases it (`ErrExecutableOutside` if not inside the old dir).

## 8. Game launch and sessions

Entry: UI `library.Service.PlayGame(id)`; shortcut `typhon --play <id>` (`main.go::playTarget`; second instance forwards via `OnSecondInstanceLaunch`).

1. `launch.go::play` checks pending recovery and calls `planLaunchLocked`. Moves, removals, updates, duplicate launches and uninstalled games block the launch. It reserves `starting[id]` before releasing the lock. `runLaunch` checks the chosen profile, executable and working directory outside the lock. `selectLaunch` rechecks the card before remembering the profile. A changed target restarts selection. `RequiresSteam` unset or true allows the shared Steam bottle on macOS.
2. `prepare` (`runtime_darwin.go::prepareRuntime`: ensure/boot bottle unless shared covers it; no-op elsewhere) — failure recorded via `noteLaunchFailure` (`compat.RecordLaunchFailure`) and returned as `library.runtime_failed`.
2a. Pre-launch hooks (`library.go::LaunchHook`, `AddLaunchHook`; `launch.go::runLaunch` after `prepare`, before `start`): run in the order added, with the library lock released, under the launch's ctx; `main.go::addLaunchHooks` adds cloud saves first, then save backup. A plain error is logged (WARN `pre-launch hook failed, launching anyway`) and the next hook runs. A `library.LaunchBlockedError` stops the launch with its inner `uierr` code (WARN `pre-launch hook stopped the launch`, `error=` carries the code: a hold the player answers, not a failure), skips the later hooks (a blocked launch costs no pre-launch snapshot) and is not recorded as a launch failure. A ctx cancelled meanwhile ⇒ `library.launch_cancelled`. A game with an external `LaunchURI` takes `playExternal` and runs no hook.
2b. Cloud saves check (`cloudsaves/launch.go::SessionStarting`; nil when cloud saves are off, signed out, the game has no valid catalog id or the library holds two entries of it; a game the pass leaves alone (`sync.go::leftAlone`: excluded by `DeleteRemote`, or a Steam game the player has not turned sync on for) starts without the check):
   - A recorded conflict ⇒ `cloud.conflict_unresolved` without the network, also before the session is confirmed (`launchGate` with `storedAccount` = `account.DurableAccountID`), unless the player let this launch past it: `AllowLaunchOnce(gameID)` (refused with `cloud.no_conflict`, `cloud.game_not_found`, `cloud.disabled`, `cloud.not_signed_in`, `cloud.duplicate`, `cloud.no_canonical_id`, `cloud.invalid_id`, `cloud.state_unreadable`) holds one memory-only permission per game for the recorded conflict's digests; `launchGate` → `usePermit` takes it in the same `mu` hold as the check and lets the game start on the local saves with no cloud request when it matches that conflict, is younger than `launchPermitTTL` (30 s) and no download of the game runs (`fetching`). The first launch of the game that reaches the conflict uses it up, honoured or not; a change of the conflict in `commit`/`drop` (resolved or replaced) voids it. The conflict stays recorded and is asked again at the next Play.
   - Otherwise `joinCheck` starts one service-owned goroutine per game (`launches`, owner `wg`, service ctx) that every launch of the game joins. `runCheck`: `ListSaves` and the tree hash outside `opMu`; under `opMu` the decision is taken again. Newer cloud copy + unchanged local saves ⇒ `download` (marks `fetching`, restores through `savebackup.RestoreBeforeLaunch`) before the game starts. Changed on both sides ⇒ `conflict` recorded and `cloud.conflict_unresolved`.
   - Steam games (`External.Provider == steam`): `sync.go::steamOff` (no turn-on of this library entry: `SteamOn[entry id]` is not the entry's catalog id, `syncState.steamOn`) makes the pass (`modeAuto`), `launchGate`, `runCheck`, `AllowLaunchOnce` and the conflict lists leave the game alone; its session entry is `skipped` with `cloud.steam_off`. `SyncNow` records the entry's turn-on in `cloud-saves-<owner>.json` and syncs, `DeleteRemote` and `Forget` clear every turn-on of the catalog id; a sync of the game through another entry, or an earlier `SyncedAt`, is not a turn-on. A version 1 `steamOptIn` migrates (`store.go::migrateTurnOnToEntries`) to `steamHandOver` and goes to the one Steam entry of the game (`sync.go::heir`: the only installed one, otherwise the only one in the library) at the next `identify`; `PullRemote` and `ResolveConflict` answer `cloud.steam_off` for a game that is off.
   - Saves or a cloud copy over the limit (`cloud.too_large`: the client's `errTooLarge` and the server's `save_too_large`) end a pass as `skipped`, not `failed` (`sync.go::skippable`); an upload refused once is not rebuilt until a file or the limit changes (`refused`). A downloaded archive past the extraction caps (entry count, unpacked bytes) is not one of them: it fails as `cloud.invalid_archive`.
   - `Status()` lists a game its record leaves alone (`skipped` with `cloud.steam_off` or `cloud.excluded`) before any pass has reached it, so the game's page can say why and offer the turn-on; a session entry of the game wins over that listing.
   - `awaitCheck` waits `launchTimeout` (10 s). Past it, a download running or proved necessary ⇒ `cloud.syncing`, and the check goes on in the background (WARN `cloud saves check finished after the launch stopped waiting` if it later fails unheard). Nothing proved yet ⇒ the check is cancelled and the game starts. A cloud failure or no answer with nothing known ⇒ plain error, the game starts.
2c. UI recovery (`frontend/src/lib/services/library.ts::recoverLaunch`, `relaunchProfile`): `cloud.syncing` ⇒ info notice, the launch is given up (`launchGame` returns false). `cloud.conflict_unresolved` ⇒ `stores/cloudsaves.ts::askToResolveConflict` opens `CloudConflictModal` (mounted once in `App.svelte` under `linksReady`, for both modes) and the same launch is made once more after the choice; leaving the dialog gives it up. Both game and profile launches surface `savebackup.recovery_pending` as an error without an automatic retry. See §17 for the backup gate and restore journal. The dialog reads the conflict's details from `Status()`, which lists every recorded conflict the gate in 2b would block on (`service.go::recordedStatuses`: the stored account, then the confirmed one when it differs, an exclusion ends the look, no duplicated or invalid catalog id), before any pass and without the network; a session entry that is a conflict stays, any other session entry of that game (failed, skipped) yields to the record. It goes offline when a choice or the details load failed with `cloud.network` or `cloud.account_unknown` (`lib/cloudsaves/messages.ts::cloudUnreachable`; the latter is what every operation answers while a launcher started offline has no confirmed session), or, until Retry, when `Status().error` is `cloud.network` or `Status().pending` is true (the pass could not confirm the session; a game event `synced` clears both in the store): with the `cloud.network` text as the reason for either, it explains that a copy can be chosen only with a connection, keeps the copies, and offers Retry (repeats the failed choice, or gives the choice back), Later and, while a launch waits on it (`cloudConflictLaunch`), "play with the saves on this computer": `allowConflictLaunch` → `AllowLaunchOnce`, then the launch is answered "resolved" and repeated once, which the permission lets through; no "resolved" toast. A conflict found with no launch waiting (a `saves:cloud` event with `status=conflict`, or one `Status()` lists at start) opens no dialog: `stores/liveIslandFeed.ts::trackConflicts` says it once per game and recorded copies (`saidConflicts`, session memory) as a live island message (`kind: 'conflict'`, ranked ahead of errors, said in the alert region; one action, "choose a version" ⇒ `openCloudConflict`; the island's own "dismiss" puts it away; 12 s on screen; an island action held from the keyboard gives focus back where it was before the island, so the dialog returns it there) or, where no island is mounted (motion off: `AppShell`; Big Picture: `BigPictureShell`), through `initConflictToasts` as a warning toast with the same action; a message the island still holds when it unmounts becomes that toast (`fallback`), and an island that mounts again (a language switch rebuilds `AppShell`, Big Picture left, motion back on) takes a conflict whose toast is still up back as its own message with a fresh 12 s, as the same conflict and with no second toast. A game whose launch from the window waits on Go (`services/library.ts::launchesInFlight`: between a `PlayGame`/`PlayGameProfile` call and its answer, repeats included; the call counts as answered once its recovery has opened the dialog) is not said: the launch puts the conflict it found to the player; a launch that answers without a dialog lets it be said. A conflict whose dialog is open counts as seen; what was said goes once the conflict is resolved or its dialog opens; a game the library does not have is said once it is listed. While the island holds a game's message the sidebar status line (`components/sidebarStatus.ts::cloudRow`, `aside` = `conflictsInIsland`) leaves that game out. While a game's page is open the page's banner (`components/CloudConflictBanner.svelte`, under the hero on every tab) says its conflict once its details are loaded: the island, the toast and the status line leave that game to the page from the banner's mount (`stores/cloudsaves.ts::holdConflictOnPage`/`conflictsOnPage`), and a conflict the banner never showed is said once the page lets the game go. The banner goes as soon as a choice is applied (`unsettledConflicts`). A conflict is also an entry in the bell (`stores/notifications.ts`, one per game and recorded copies, opening the game's page and the dialog) and a mark on the game's library card, catalog card, list rows and Installed rows (`conflictedGames`, `SaveConflictBadge`); all read `unsettledConflicts`, which is empty unless cloud saves are on and the player is signed in. A change of account resets the status, the settled choices and the open dialog (answered "given up"); the first player becoming known at startup resets nothing.
2d. The tray, cold `--play` and second instance use `pending_launch.go::promptingPlayer`. A failed launch reveals the window. For an emulator prompt or one of the three holds in 2c, `offerProfile` looks up the game and keeps the latest request in memory. `launch:pending` wakes `stores/pendingLaunch.ts`. On mount and on each event, `TakePending` drains the slot once. An emulator prompt needs a platform. A saves hold waits for the window and library, then retries the original call through the bound library. An empty explicit profile means the game's own executable. A newer request supersedes one still waiting. A second hold follows 2c without filling the slot again. A game already running needs no retry. Big Picture registers the return from a resumed session with `bindPendingLaunchSession`.
3. `start` = `process_windows.go::createProcessStarter` or `startElevated` / `process.go::execStarter` / `process_darwin.go::wineStarter` (`wine.Manager.StartDetached` via standalone Wine with an explicit `WINEPREFIX` or CrossOver’s `cxstart --no-wait`, then `await` process appearance, `proxyDLLOverrides`, `steamfix_darwin.go` monitoring) / `process_devmock.go` (`devmock.Start`, lifetime `TYPHON_DEVMOCK_GAME_SECONDS`). Failure ⇒ `library.launch_failed`.
4. `commitSessionLocked` registers `running[id]`, enqueues start observers and usage, and emits `game:started`. The library delivers callbacks in order after unlocking. Child waits belong to `sessionWG` and may outlive the launcher. Without process detection, child exit ends the session. With detection enabled, a confirmed emulator exit still ends its own session, even if a scan fails. Other games can hand off to another process. Detached Wine games use the shared scan after `await` confirms the process in the bottle.
5. `watch.go::detectTick` scans immediately at startup, then every three seconds while idle or every second during a launch, a pending directory match or an active session. Direct launches and exact executable matches start immediately. For other programs in the deepest matching installation folder, `processMatch.confirm` requires two seconds of observation of the same process or three seconds of process age (Wine reports whole seconds). Confirmation keeps the original start or the first sighting when the start is unknown. An active session can pass directly to a child. Uninstallers are ignored.
   - On macOS a child can appear in `ps` as `.\Game.exe`. For detection only, `wine.relativeGames` checks the runtime loader and, for standalone Wine, the process prefix, PID, start time and mapped executable against known drives. File names alone cannot select a game. Unknown paths can retain a session by PID and creation time. A failed scan changes nothing. Only a scan begun after registration can close a session. A detached process has no exit code to collect.
6. `StopGame`: kill process (darwin: `wine.Manager.KillProcesses` by install dir; never `wineserver -k` in the shared bottle) → `finishSession`.
7. `finishSessionLocked` queues `SessionStopped` and the play log write. The library
   drains both callbacks before another profile can take over. It schedules
   `onOutcome` and `onSession` separately. They call `compat.RecordSession`
   and `updates.HandleSessionEnded` respectively. After at least 60 seconds
   of play the latter retires the `AwaitLaunch` rollback and its `.previous`.
   The library queues the `game_stopped` usage event and saves `LastPlayed` and
   `PlaytimeSeconds` to `library.json`. A failed save rolls back the changes
   and logs the error. The UI receives `game:stopped` and `library:updated`.

Invariants: I-6 (games outlive the launcher), I-12 (session observers and launch hooks run outside the library lock). Errors: `library.*` codes; launch blocks `cloud.conflict_unresolved`, `cloud.syncing` (`cloudsaves`) and `savebackup.recovery_pending` (`savebackup`) come through `LaunchBlockedError` and are not in the compat journal; `compat.json` records the other failures per game.

## 9. Update detection

Entry: `sources.SetOnChanged` → `updates/service.go::HandleSourcesRefreshed` (only if `UpdateCheckAutomatically`; one `checkAll`), startup `checkAll`, UI `CheckUpdates`/`CheckGame`, `recheck` after an update/rollback.

1. `checkAll` collects installed games once. For multiple games, `sources.ReleasesForGames` selects the matching releases in one pass and copies them under the source lock. A single check uses `sources.ReleasesFor`. Both resolve legacy titles and present confirmed aliases in the installed game's identity. `bindLegacyDistribution` can persist a unique distribution match through `library.BindDistribution`.
2. `resolver.go::ResolveUpdate(installed, releases, PatchesFrom(releases))`: keep releases with `sameDistribution` (same `SourceID` and `DistributionID`; legacy: exact `ReleaseID`), `usable` (not patch/ignored, available, URIs, same canonical game), `compat.go::Compatible` (edition mismatch fatal; language/size lower confidence); `order.go::OrderReleases` newest-first (Sequence → `version.Compare` → UploadedAt → FirstSeenAt → ID); skip the installed revision; first strictly newer version ⇒ `KindUpdate`; else newest equal/incomparable published strictly later ⇒ `KindNewRelease`; confidence = version source × match confidence × compat; `<0.6` demotes update → new_release, `<0.25` ⇒ none. `graph.go::FindPatchPath` (Dijkstra) may replace the full-release strategy when cheaper.
3. `publishChecks` merges the results, preserving active downloads and updates. A cancelled resolution publishes nothing. It saves `updates.json` once for the batch and restores all prior entries on failure, reporting `update:degraded`. Only a successful save produces `update:updated` and any new `update:available` offers. A separate `prune` removes uninstalled games.

Invariants: I-8 (identity = `SourceID`+`DistributionID`/`ReleaseID`, never title/repacker fuzzy matching), persisted offers are never exposed before re-validation in this process (`provenance_test.go`). Frontend: `stores/updates.ts`, `UpdateCard.svelte`. No periodic re-check timer exists.

## 10. Update installation

Entry: UI `updates.Service.PreparePlan(gameID)` → (optional `PrefetchUpdate`) → `StartUpdate(gameID)`. Also `Rollback`, `VerifyGame`, `RepairGame`.

Plan (`plan.go`): job slot (`beginJob`, one per game; `Busy` consulted by install/relocate) → `planInputFor` re-resolves and refuses if target/installed moved (`updates.no_target`) → `inspectReuse` (if `AllowTorrentReuse` and infohash) → first strategy that `CanHandle`: patch chain (path bytes < target size) → torrent reuse (`direct_files`, matched ≥15 %) → full release → `locateSaves` (plan-time only) → `Plan{Steps, RequiredDiskBytes, Patches…}`.

Apply (`apply.go::StartUpdate` → `runUpdate`): `validatePlan` twice (identity, target, patch set) → history `running` → `updating` → `saves.go::backupSaves` if `UpdateSaveBackup` (verified copy into `saves/<gameID>`; failure fails the update) → strategy:
- **Full release** (`applyFullRelease`) clears `<Library>/Games/.staging/<gameID>`,
  calls `downloadRelease` with `Purpose=update`, `UpdatePlanID` and `LibraryID`,
  and reuses an `existingTask` where possible. `waitDownload` checks once a
  second. It reports a stall after 15 continuous minutes of downloading without
  byte progress. Waiting in the queue, verification and pauses reset the timer.
  This includes pauses during play and enforced schedule pauses.
  `installInto` waits for the unattended
  installation with `SkipRegister` through `HandleInstallFinished`.
  With non-empty staging and the game stopped, `swapDirectories` journals the
  swap before the first rename. It retains any older rollback, moves the
  current version to `.previous` and installs staging. `resolveExecutable`
  triggers `undoSwapAndClear` if no valid target is available.
  `carryOverExtras` copies missing user files within the two directory roots,
  skipping engine extensions. It syncs regular files and compares both copies
  by size and SHA-256. Any error or skipped data beyond the 4 GiB budget leaves
  the journal and `.previous` for startup recovery. Success goes through
  `registerVersion`, `registerRollback`, `clearJournal` and `settlePrevious`.
  The `off` policy removes the old version only after these steps. Other
  policies keep it until a successful launch or the 24-hour deadline.
- **Patch chain** `applyPatchChain`: `copyInstallAside` (verified copy → `.previous`) → `registerRollback` before the first patch → per patch: download → extract to staging → journal `patch` → `install.MergeDirWithBackup(staging, installDir, <installDir>.patch-backup)` → `resolveExecutable` → `registerVersionAs(ToVersion)` (intermediate version committed before the next patch) → `clearJournal` → drop backup. Failure: `undoPatch` (`RestoreMergeBackup`), error prefixed "патч X → Y".
- **Torrent reuse** `applyTorrentReuse`: `backupInPlace` (verified copy → `.previous`, then journal `inplace`) → `downloadRelease(installDir, inPlace, flat)` with `Verify` (existing files re-hashed, only missing pieces fetched) → `waitDownload` → `resolveExecutable` → `registerVersion` → `clearJournal` → `rememberPrevious`. Failures `stopRepairDownload` (`download.StopAndWait`) then `undoSwapAndClear`.
Outcomes: success → `idle`, `update:completed`, `recheck`, history `updated`; ctx cancelled → `update_available` + "обновление было прервано"; error → `update_failed`, `update:failed`, history `update_failed`.

`Rollback` takes a library hold on the stopped game and records a `JournalRollback`
entry before either rename. `finishRollback` inspects the current directory,
`.previous` and `.replaced`, moves the current version to `.replaced` and installs
`.previous`. `library.ApplyInstalledUpdate` restores the metadata. Once the
rollback record is removed, `clearJournal` persists a cleanup phase before
deleting the displaced tree. A restart resumes the pending phase. Files, links,
unreadable directories and ambiguous copies block recovery and keep the journal.
The normal path releases the hold before rebuilding the manifest, emits
`update:rollback` and records `rolled_back`.

After journal recovery the rollback offer follows the remaining rollback
record. Verification accepts a manifest only for the installed game, release
and version. A patch may have written a newer manifest just before a crash.
Without a matching manifest or torrent, verification is unavailable.

Verify/Repair (`verify.go`): `VerifyGame` → torrent identity (release still matches source+distribution+version with infohash) and/or stored manifest; torrent verdict only for `direct_files` layouts (`InspectReuse` in place), else `hashdir.Verify` against `manifests/<gameID>.json`; `emitVerify` persists `verify.json` before emitting; the end of a check or repair that cannot be saved is the exception (`endUnsavedLocked`, I-3). `RepairGame` needs a repairable torrent verdict → `.previous.repair` verified copy + `inplace` journal → in-place `AddTask(Verify, Purpose=repair)` → completion clears journal and deletes the backup. Stop: `CancelVerify(gameID)` cancels a check or repair job only and returns once the stop is asked, the run ends with its event (an update job or a rollback ⇒ `updates.busy`, nothing running ⇒ `updates.not_tracked`); a stopped check, or a repair stopped before its copy, restores the verify state from before the run (`settleStopped`, persisted, the previous verdict or "never checked"); a repair stopped after the journal stops its download, renames the copy back and only then clears the journal (`putBackRepair`, I-5); a failed put-back (the download will not stop, the copy is missing or cannot be looked at, the rename or the journal clear fails) ⇒ `updates.swap_failed`, journal kept for `recoverInplaceJournal`, and until the next start every new check, repair or update of that game says `updates.busy`. A failed undo of an update or a repair (`undoSwapAndClear`) is also `updates.swap_failed`, joined before the failure it was undoing (`undone`); `restoreSwapFiles` fails on a copy it cannot look at instead of reading it as gone (`present`). The window does not offer Stop yet (frontend stage pending). `verify:completed`/`repair:completed` carry `stopped: true` and no error for a stopped run. When the end of a run cannot be saved, the terminal event is still sent once: memory takes the last saved entry with `Running`/`Repairing` cleared, the payload is what `GetVerifyState` answers for the game (a verdict of another install reads as pending), and its error is `updates.verify_state_unsaved`, after the run's own error when it had one; a start or progress event that cannot be saved is still dropped.

Hold: `StartUpdate`, `RepairGame` and `Rollback` take `holdGameFolder` → `library.BeginUpdate` after the job slot. Until release the library refuses a launch (`library.updating`), a move, a move recovery and a removal of the game (`ErrGameUpdating`; `install` answers a removal with `install.game_busy`, `install/removal.go::reserveRemoval`). `BeginUpdate` refuses a running or starting game in the lock that grants the hold (`ErrRelocateGameRunning`, here `updates.game_running`). `VerifyGame` (a plain check) takes no hold, so a launch during it is allowed.

Invariants: I-5 (journal before the first rename; recovery at startup), I-4 (hash-verified backup copy before any overwrite of a live install), I-14 (`registerVersion` per patch), I-3 (every state change persisted with rollback). Errors: `updates.*` codes → `frontend/src/lib/stores/updates.ts`.

## 11. Migration between disks (relocate)

`MoveGame(gameID, target)` and `MoveLibrary(parent)` enter `internal/relocate/service.go`.
The journal is `moves.json`. A copied item also has a hash manifest at `moves/<jobID>.json`.
The UI maps `relocate.*` through `lib/relocate/moveMessages.ts`.

1. Check that the game is idle and movable and the destination is empty or absent, absolute,
   outside the source and off the volume root. Check size and free space. `reserveGame` coordinates
   with the library and installer. `checkBusy` checks downloads by origin.
   The library holds the game, destination and staging paths against overlapping writers.
   Under that hold, re-read the card and reject a source that changed while measuring it.
   `startJob` checks shutdown
   and conflicts, persists the job and counts the worker under the same lock before `move:started`.
2. `runPipeline` first tries a rename. On success it records `Renamed` and goes to `repoint`.
   The copy path copies to `<target>.staging`, writes a hash manifest of that copy and checks
   the live source against it. Added or changed files detected during verification block the
   move. If the source disappears during verification, staging stays on disk. Cancellation
   during copy or verification leaves the source in place. After a successful check the
   worker journals `commit` before renaming staging to the target.
3. `library.Relocate` rebases the executable, saves and uninstall paths and writes the marker.
   For a copy, `cleanupItem` records `cleanup` before removing the old tree.
   A rename and a completed `download.Repoint` already retired the old path.
   Files that appear there later must survive cleanup. After commit a
   cancellation must not discard the destination. On completion the job leaves the journal.
4. A library move reserves installs and downloads and drains the game queue, then `@downloads`,
   `@screenshots` and `@settings`. `download.Repoint` owns the torrent engines, destination
   rebasing and verified copy through `.repoint-staging`. `writeLibraryPath` changes only
   `LibraryPath` through `settings.Update`. Every retry checks the latest path and later moves
   before writing. The settings service derives the three child paths from that root.

**Startup and retry.** Startup snapshots the jobs under the service lock before accepting new moves.
`recoverJobs` processes only that snapshot. `reserveForRecovery` checks the
journal and the game again under the reservation. A shared folder can block a retry without
spending an attempt. Before repoint, the card must still name the source or target. After
repoint it must name the target. If the game disappeared or moved elsewhere, recovery leaves
the files alone and lists unclaimed copies. `RecoveryPending` protects unfinished work.

| Interrupted stage | What recovery may do |
|---|---|
| `prepare` | A missing source with the target present indicates that the rename landed. Resume at `repoint`. |
| `copy` or `verify` | Reserve staging before cleanup. Preserve it if the source disappeared and staging might be the only copy. |
| `commit` | Target alone leads to repoint. Staging alone allows the rename. Both or neither are ambiguous. |
| `repoint` | Check the manifest for a copied item. After a rename, a newly present source belongs to someone else. `keepReappearedSource` preserves it. |
| `cleanup` | A rename has no source to delete. For a remaining copied source, verify the target again. Allow missing source files from an interrupted delete, retain additions or changes, and retry unreadable files on a later start. |

A failed `@downloads` or `@settings` repoint records the reason even during shutdown.
`download.Repoint` verifies its own data. A refusal by the download manager spends no attempt.
For a copied game the recovery check verifies the target even when the source
is gone. It checks the source last to catch a save written during target verification.
`resumeLibraryQueue` proceeds only if `libraryRoots` can reconstruct the roots and installed
games still agree. A newer library move or a different selected root ends the superseded
operation with `relocate.library_moved_on`. A queued remainder whose roots cannot be recovered
safely stays failed.

**Leftover copies.** `orphans.go::OrphanedCopies` distinguishes staging, target and source.
`MovedOn` requires a current card with files on disk. `OnlyCopy` and `HoldsGame` block removal.
`copy_cleanup.go::RemoveOrphanedCopy` rechecks the journal and live game under reservations,
compares all spare files with the live copy before deleting any, and removes only verified
unchanged names, bottom up. A new save or a replaced directory must survive. See I-4, I-5 and I-10.

## 12. Uninstall / delete

Library-only `library.RemoveGame(id)` archives the record, excludes the directory from discovery
and drops the shortcuts only after saving the library. If the player keeps the
card, the uninstall is saved with its existing shortcut paths before cleanup.
A failed cleanup write leaves those paths available for retry.
Game files stay on disk for a library-only removal. The uninstall dialog uses `install.InspectRemoval`
then `install.RemoveGame` with `DeleteFiles`, `DeleteDownload` and `KeepInLibrary`.

1. `removalPlan` resolves ownership and the available method (vendor uninstaller, owned files or
   record only). Recheck ownership, game activity, folder safety, the removal journal and any
   protected game images. `library.BeginRemoval` guards the game and the affected directory
   against updates, moves, recovery and overlapping cards. Stop seeding from that folder before
   destructive work. Failure to stop it reports `install.remove_seeding`.
2. File removal checks reachability before the uninstaller. `uninstallOnce` records a successful
   vendor command so a retry can skip it. The record ends with removal or a new installation.
   `deleteGameFolder` checks the volume again before staging and after disappearance. On macOS
   the nearest surviving ancestor must have the original filesystem ID. Windows checks the
   drive root or UNC share. An unreachable drive reports `install.drive_missing` and keeps
   the card, even if the path lookup looks like an ordinary missing directory.
3. `stageForRemoval` journals the intent before renaming to `<dir>.removing[-N]`. A locked
   rename reports `install.files_locked`. If deletion fails partway, try to rename the remainder
   back before dropping the entry. Keep the card and report `install.removed_partially`.
   If the rename back fails, the journal still points to the staged directory.
4. Release the runtime when applicable, forget installation records and waiting work, then
   `MarkUninstalled` or `RemoveGame`. Delete the source download only when requested.
   A cleanup error after the game is gone reports `install.removed_with_leftovers`.
5. `sweepRemovals` ignores uninstaller notes, refuses invalid staging names and retains
   entries with inaccessible parents. Only the latest eligible entry for a game decides the
   card. `finishRemoval` re-reads it after reservation and requires the original path to be
   missing. A reinstall or a card pointing elsewhere survives. A newly readable journal can
   trigger `sweepLateRemovals`. The sweep checks service cancellation between
   entries and inside each directory. Shutdown joins the worker. The next
   startup resumes unfinished cleanup from the recorded staging path.

`uninstallSpec` selects the MSI, Inno or NSIS command. `runUninstaller` accepts exit codes
0, 3010 and 1605. Code 1602 means cancellation. Other failures keep the record for retry.

See I-5, I-9 and I-10. Installer-created shortcuts are cleaned by `flow.go::dropShortcuts`
immediately after installation.

## 13. Self-update

Entry: `selfupdate/service.go::periodicCheck` (15 min; failures retry with backoff 30 s → 15 min) or UI `CheckForUpdate` → `DownloadUpdate` → `ApplyUpdate`.

1. `client.go::FetchManifest` (`<BaseURL>/launcher/manifest`, `SignedManifest` verified with the embedded ed25519 key; devmock overrides via `TYPHON_DEVMOCK_MANIFEST_URL`/`_RELEASE_PUBKEY`; with that url set a portable devmock launcher updates as an installed one, `mode_devmock.go`) → artifact for `GOOS/GOARCH` and `Kind` (`installer` on Windows, `bundle` on macOS) → `Status{State=update_available…}`, `launcher:update_status`; release notes merged into `selfupdate/release-notes.json`.
2. `DownloadUpdate`: `selfupdate/<version>/` → `download.go::Download` (`<name>.partial`, `Range` resume, hash mismatch after resume ⇒ restart, stall guard) → `VerifyFile` (SHA-256) → `state.json{ReadyPath, Artifact}` → `StateReady`.
3. `ApplyUpdate`: `stageWorker` copies the running binary to `selfupdate/worker/typhon-update-<pid>.exe` → `update-spec.json{InstallerPath, InstallDir, ParentPID, RelaunchPath, Version}` → `startWorker` (detached) → `application.Quit`.
4. Worker (`worker_run.go::runWorker`): wait for parent exit (90 s) → `apply_windows.go::Apply` (installer silent into `InstallDir`) or `apply_darwin.go::Apply` (`bundle_darwin.go::extractBundle` next to the bundle with `safeJoin`, `swapBundle`, `dropQuarantine`, restore old bundle on failure) → `last-update.json{Version, OK, Error}` → `relaunch`. Progress: Windows native window (`progress_windows.go`), devmock `progress.json`/`worker.log`.
5. Next start: `ServiceStartup` → `takeOutcome` (shown in About via `GetOutcome`), `dropStaleWorker`, stale ready artifact re-verified or removed, `cleanupCache`.
6. Seamless restart (the UI tries it before step 3; `docs/update-handoff.md` locally): the restart dialog's confirmation → `stores/selfupdate.ts::requestHandoff` starts the show at the press (`stores/updateShow.ts`; the press counts as applying until Go answers) → `BeginHandoff(phaseStart)`; an error means nothing changed and the UI calls `ApplyUpdate` at once, except `selfupdate.work_running`. Blocker: before anything is staged, `BeginHandoff` (`prepareHandoff`), `ApplyUpdate` (`applyReady`), `ApplyRollback` (`startRollback`) and `InstallStable` (before its download or its rollback) ask the question `SetHandoffBlocker` gave (`wire_shell.go`: `install.WorkRunning` — a job, a removal, a record in a working status; a pre-elevated broker only through the install job it runs — OR `relocate.WorkRunning` — a running move or the startup's move recovery — OR `updates.WorkRunning` — a repair, a torrent-reuse (in-place) update from its start, or another game update past its download); true refuses with `selfupdate.work_running`, the state stays as it was (`ready` for an update; no error in the status), the update can be applied once the work ends (the rollback's and the stable install's confirmations keep the refusal in their dialog, `stores/selfupdate.ts::requestRollback`/`requestInstallStable` reject with it alone), because quitting under that work would leave the window frozen while the shutdown waits for it. `selfupdate.handoff_unsupported` is kept for a build or platform that cannot hand over. Downloads do not block (they resume after a restart). Old process (`handoff_old.go::runHandoff`): `StateApplying` → journal → swap → start the successor with `--handoff` → wait for its ready marker (20 s) → quit; on failure `failHandoff` undoes the swap and reports `StateReady` + `handoff_failed` (the show goes home, the dialog reopens with Retry / "update with a restart"), or `handoff_undo_failed` when the undo failed too: Go refuses every update (`selfupdate.handoff_pending`) until the next start, so the dialog reopens with its words and one button that closes it, the About banner says it as a failure with no actions, the sidebar row shows the version (`stores/selfupdate.ts::handoffUndoFailed`); `statusReason` says both codes by their own words, never by an OS phrase joined into the error. Successor: started hidden, services held by `handoffgate` (a held one answers as if never started: an empty list, or an error outside its contract); `main.ts` → `stores/handoff.ts::loadHandoff` (`HandoffInfo`) takes the show over on `phaseStart` and paints the handed colour (`index.html` `#boot-bg`, and the show's curtain to the show's end: `takeOverShow(…, background)`); `App.svelte` starts the stores that read a held service through `afterHandoff` (at once in an ordinary start, on `launcher:handoff_done` in a successor, in their usual order, before the show is released), the sign-in, the show's own state, the language, the window and the legal version at mount; `UpdateShow` closes the curtain to the page colour (`updateShowTimeline.ts::curtainClosedAt`) and only then, after two animation frames or a successful WebKit draw of the hidden view (`PaintHiddenHandoff` on macOS), `HandoffRendered` → `windowhandoff.Reveal` → ready marker; `CompleteHandoff` waits for the old pid (without end: an old launcher still shutting down `handoffSlowAfter` (10 s) after the reveal is said once by `launcher:handoff_waiting` and `HandoffInfo.waiting`, and the held show's note says the previous version is finishing its work, `stores/handoff.ts::handoffWaiting`; the player may give up with `QuitWaitingSuccessor`, which quits only this successor (`SetSuccessorQuit` → `wails.Quit`), takes nothing over, leaves the old launcher and the journal for the next start, and answers `selfupdate.not_waiting` in any other state), takes the single instance, runs the work `SetBeforeGateOpens` gave (`main.go`: `library.ReloadBeforeGateOpens`, the library's re-read of its files, which the old launcher may have written after this one was built; the gate releases every held start at once and one may save the library at its first step, so the re-read comes first; the library's own held start then does not read again, and still does when nothing ran it; a failed read is tried again, up to three reads 250 ms apart, a wait the end of the hand-over's context stops; a re-read that failed them all is logged, the library keeps what it read at construction and refuses every save with `library.state_unreadable` until the next start, and the gate opens anyway), opens the gate, shows its window if the page never reported (`HandoffRendered` once, an old launcher that died before the ready marker), settles the journal (`finishHandoff`), waits for the held starts (`handoffgate.Settled`, 30 s) and emits `launcher:handoff_done`; with that and the sign-in settled (`App.svelte` → `setShellReady`) the show finishes and the "updated to" card says the result. Journal: `selfupdate/handoff.json`; one that cannot be parsed is set aside, at a start from the launcher's own name (`RecoverHandoff`) or by a successor (`finishHandoff`), by a rename to `handoff.json.unreadable-<unix ns>` next to it, logged once with its cause and never deleted; updates are allowed again. A journal that parses but cannot be settled keeps refusing updates (`selfupdate.handoff_pending`) until a start that can settle it.
   On macOS, `successor_darwin.go` opens the swapped bundle through `NSWorkspace` in a new instance without activating it. It checks the declared executable, waits up to 15 s for the launch and monitors the returned application until the hand-off succeeds or fails. A workspace launch sets `requireJournal`. Before reveal and on either side of the wait for the old launcher, `checkWorkspaceLaunch` checks the parent, nonce, version and stage of the pending bundle swap. A delayed start after rollback cannot take over a later update. Direct launches and older callers omit this flag.

Invariants: I-7 (signature and hash before apply, re-verified at startup), I-5 for the bundle swap (open finding TYPHON-AUDIT-014: two renames without a journal). Errors: `selfupdate.*` codes.

## 14. Persistence and recovery summary

| Service | Load (constructor / startup) | Recovery at `ServiceStartup` | Journal / marker |
|---|---|---|---|
| settings, library, catalog, sources, history, playlog, theme, compat, account, accountsync, lan | constructor; corrupt ⇒ fatal | — | — |
| download | startup (`loadLocked`); corrupt ⇒ startup fails | demote active → queued, `sweepMetainfo`, `restore` re-adds and re-verifies | `downloads.json`, `meta/piece-completion.json` (quarantined if corrupt) |
| install | startup; corrupt ⇒ fails | resume live/done workers, finalize committed installs, interrupt the rest, `sweepPartial` (move-mode partials recovered), `sweepRemovals` | `installations.json`, `.partial`, `.removing`, worker state files, `removals.json` |
| updates | startup (six files); corrupt ⇒ fails | demote in-flight states, `recoverJournals` (swap/patch/inplace/rollback/cleanup), remove consumed staging, `sweepPrevious` | `journal.json`, `.previous*`, `.staging/`, `.patch-backup`, `.replaced` |
| relocate | constructor | `recoverJobs` per stage (see §11) | `moves.json`, `moves/<jobID>.json`, `<target>.staging` |
| savebackup | scan the backup and legacy roots at startup | worker and later per-game calls recover under the game lock (§17) | `save-backups/<game>/restore.json`, sibling folders of the live saves |
| cloudsaves | load the owner's records on demand | seed conflicts and run a fresh pass after startup | `cloud-saves-<sha256(owner)>.json`, temporary archives in `cloud-saves-tmp/` |
| selfupdate | startup; corrupt ⇒ startup fails (launcher exits) | outcome pickup, stale worker/artifact cleanup | `selfupdate/state.json`, `worker/*` |
| metadata | constructor (`media_assets.json`, `metadata_attempts.json`) | orphan sweep of `media/`, then of `media/sized/` (copies of a gone or replaced picture; a failure only warns) | — |

`theme` also converts themes saved by 1.x in memory at load; the file takes the converted form on the next write, and at startup the only such write is the pending-theme revert in `NewServiceAt`.

Required state semantics and documented cache/background exceptions: INVARIANTS I-2–I-3. Several services roll memory back and emit `*:degraded` after persist failures; inspect the owner rather than assuming uniform handling; `ServiceShutdown` order is closing flag → cancel jobs → cancel ctx → `wg.Wait` → final persist → close external resources.

### Account sync after a lost response

Before the first PUT, `accountsync` saves the device ID and absolute playtime
counters. A retry reuses the ID. Existing devices also persist pending counters
for new, restored and changed games before sending them. A settings conflict
on the first PUT keeps the playtime baseline from the first GET.
An outgoing settings snapshot is stored as
`pendingSettings` so a lost acknowledgement cannot undo a later local edit
when the server echoes that snapshot. If the server advanced by multiple
revisions, fields changed since that snapshot follow the server. A local
re-add can reverse the matching pending deletion. A different deletion
timestamp still belongs to a separate operation.

The account selects its library, collections, exclusions, settings, play log,
achievement cache and sync ledger before sign-in completes, even with sync
disabled. Guest mode has its own selection. The original files stay in place. `library-owner.json`
records their owner key. Further profiles live under `profiles/<key>/`.
During an update, the new launcher waits for the old process to exit before
recording the owner. If several accounts shared the original library, guest
mode keeps it and its local history. An old `unclaimed` marker also selects
the guest. Each signed-in account starts with a fresh ledger and can restore
its games when sync is enabled. An empty library cannot submit deletions
based on the old shared files. Back up the original files and owner marker
together. Startup catalog compaction collects references from all profiles,
including the guest.

Each profile keeps `playlog.json` and `achievements.json` beside its library.
Switching profiles refreshes collections and invalidates outstanding title
and achievement lookups. Existing history without per-entry ownership stays
in its original directory. Games keep their own progress files.

The client sends at most 500 games per request. `GET /me/sync?titles=1`
returns catalog names for bulk restoration. Missing cards with names are
added as uninstalled placeholders in one catalog save and one library save.
Unchanged new placeholders require no upload. Older servers or missing
names use the individual metadata path, capped at 20 successful additions
per pass. For cards already in the library, `ApplySync`
indexes the exact catalog IDs once per batch. It checks redirects and
related editions only if there is no exact match.

## 15. Cancellation and error recovery

- **Cancellation is ctx-based** in every service: UI `Cancel*` → per-job `cancel()`; long loops (`WalkDir`, `copyStream`, `hashdir`, poll loops) check `ctx.Err()`. A job that sees its own ctx cancelled reports "cancelled", not "failed" (download `discard`, install `fail` cancelled branch, updates ctx branch → `update_available` + interrupted text, relocate `failOrCancel`).
- **Child processes**: Windows installer trees die with `TerminateJobObject`; elevated workers get a cancel marker and 30 s; darwin installers get a cancel file consumed by the `installguard.exe` bridge (`wine.ErrTreeNotStopped` when unconfirmed); game processes are never killed on shutdown, only by `StopGame`.
- **Shutdown**: `spawnTrackedLocked`-style guards refuse new goroutines once `closing`; teardowns that would leave half-deleted trees are skipped while closing (download `startTeardownLocked`, install `cleanupPartial`/`discardSilent`).
- **Error surfacing**: every user-visible failure is a `uierr` code; wrapped with `%w` so `uierr.Code` finds the innermost code; the frontend maps codes via per-domain tables. Persist failures are wrapped with a stable prefix (`install.errPersistPrefix`) and reach the UI.
- **Degraded mode**: persist failure ⇒ `*:degraded{degraded:true,message}`; recovery ⇒ `{degraded:false}`; the UI toasts once per subsystem (`frontend/src/lib/stores/degraded.ts`).

## 16. Metadata art: cover, screenshots, artworks and the hero

`titles.CatalogProfile` requires 0.93 and a 0.04 lead over matches of the same kind. A fuzzy result can reach manual review at 0.75. The catalog awards 0.03 for the same year and subtracts 0.08 for another year. `titles.ProviderProfile` requires 0.90 and a 0.05 lead. It awards 0.05 for the same year, tolerates a year either way and subtracts 0.25 for larger gaps. A batch answer in `sameGame` needs the same IGDB ID or the provider threshold on title similarity alone.

Entry, by kind of refresh:
- Full refresh: opening a game page (desktop `GameDetails.svelte` through `gamePageData.svelte.ts`, Big Picture `GamePage.svelte`) calls `EnsureFresh`, which starts one only when the game has no IGDB/Steam id, or is stale (`MetadataUpdatedAt` missing or older than the 7-day TTL, or `MetadataLanguage` differs from the UI language), or is `MetadataPartial`, or lacks its Steam block; per-game backoff and dismissal (`metadata_attempts.json`) can still hold it. The user's `ApplyMatch` and `Refresh` always run one.
- Art refresh: screens that show game art (library, Big Picture home/library, downloads, backdrop and the stage's game) ask through `stores/metadata.ts::requestArt` → `EnsureArt`, which runs one for a game without a cover or with stale metadata (same staleness as above, partial not counted), batched through `/metadata/resolve` first. It writes `UpdatedAt = now` and the request language, so it restarts the TTL clock: a game seen only in the library reaches a full refresh again only while it is partial and its page is opened. That is why the art refresh fetches the hero picture itself (step 2).

1. `typhonapi/client.go::gameMetadata` maps `cover`, and `screenshots` and `artworks` through the same `imageRefs` (entries without a URL are dropped). `setLibraryArt` also accepts optional `libraryHero` and `logo` URLs only for the matched Steam app on the expected CDN paths.
2. `metadata/service.go::buildAssets`: full refresh downloads the cover, up to `maxScreenshots` (8) screenshots and up to `maxArtworks` (2) artworks together (`storeImages` → `fetchImage`: `validateImageURL`, `account.CheckURLScheme` and `account.CheckRedirect`, `netguard.Dial` on every new connection including redirects, 12 MiB cap, jpeg/png only). Stored screenshots or artworks stand in for a kind only when the answer listed that kind, every one of its downloads failed and `sameMatch` holds (the answer's IGDB/Steam id is the one the pictures were stored for); an answer listing none of a kind, or a re-match, leaves none of the old ones. The stored cover (`carryCover`) stands in when the new cover is missing or fails to download, only while `sameMatch` holds, in both refresh kinds. Art refresh downloads the cover and carries the stored screenshots and artworks only while `sameMatch` holds (a batch `/metadata/resolve` answer can carry another id for the same title, accepted by `sameGame`); otherwise it carries none and drops the stored hero choice with them. When neither a Steam background nor the carried pictures give a hero it tries one gallery picture (`heroRef`, within the same caps): the first reference that fits the rule by its reported size (screenshots, then artworks), else the first screenshot reported without a size (Steam sends none), whose stored file then decides. A reference whose URL is among the carried pictures is not fetched again, so a stored URL is not downloaded twice until a full refresh replaces the stored set (a failed download and a previous match's pictures do not count as stored); at most one gallery fallback per art refresh. It keeps the game `MetadataPartial` while it has not had a full refresh or carries no screenshots, so the page still fetches the gallery.
   - Both refreshes can store two separate images in `library_art.go`. The background must be ≥ 1280 px wide with ratio 2.7–3.5. The logo must be a decodable PNG with visible pixels and a transparent or translucent corner. These images stay out of the gallery. The same match and Steam app can reuse a local file within the TTL or retain it when the replacement fails. A failed Steam background request can still fall back to the gallery in that refresh.
3. Hero at apply: full refresh persists `wideHero` (Steam background, then first screenshot ≥ 1280 px wide with ratio 1.5–2.6, else the first artwork under the same rule; `""` when none) as `catalog.Game.HeroAssetID`; art refresh prefers the Steam background, then keeps the stored `HeroAssetID` while it names a carried picture, else persists `wideHero` over the carried pictures and the one it downloaded.
4. A single refresh writes `media_assets.json` through `store.replace`, then calls `catalog.ApplyMetadata`. Batched art refreshes collect successful results in `commitArt`, use `store.replaceMany` and call `catalog.ApplyMetadataBatch`. On a failed catalog write, restore the media index before discarding new files. If restoration fails, keep the files the index might still reference.
5. Readers: `view` (`GetView`, `metadata:updated`), `GetArt` and `ArtFiles` all call `Service.hero`: stored `HeroAssetID` if it names a stored Steam background, screenshot or artwork (so a choice made by the pre-artwork rule stays until the next full refresh), else `wideHero` over stored assets, else the cover with `heroIsPoster: true`, else none. No network on read. `ArtFiles` (Steam grid export via `wire_core.go` → `steamlink.readArt`) returns no hero file for a poster or for a picture missing on disk. On the frontend, `lib/game/view.ts::pickHero(view)` returns Go's hero or `""` for a poster; it has no rule of its own. `GameLogo` uses a local wordmark only on the library and game stages. The text stays visible until load and on error, and stays accessible on success. A late `GetArt` cannot overwrite a `metadata:updated` event, even one clearing the art.
6. Sized copies: a page asks `/media/<rel>?w=N` (`lib/library/artWidth.ts::artAt` through the `width` of `Artwork`; `backdrop/pixels.ts::loadPictureAt` for pixel reads). `handler.go::serveVariant`: `N` must be in `variantWidths`, else the original; a kept `media/sized/<rel>.<stamp>.wN.*` is served; otherwise a picture wider than `N` is scaled once (`variantCache.variant`: one flight per copy, decode and scale outside the lock, `variantSlots` at once, `storage.WriteAtomic`, `dropStale` leaves one copy per picture and width). The stamp is the original's size and mtime, so a replaced file gets a new copy. A picture no wider, or one that cannot be scaled (decode failure, over `maxVariantPixels`, a recovered panic, a cancelled request), is answered with the original; a failure answers `no-cache` and is logged once. Removing an asset removes its copies (`store.go::removeFiles` → `removeVariants`); startup sweeps the rest.

## 17. Save copies and recovery

### Cloud decisions

The game page calls `SyncNow`, `PullRemote`, `ResolveConflict` or `DeleteRemote`. Cloud settings
can also call `Forget`. The service starts a pass and repeats every five minutes. `SessionStopped`
nudges it for that game. Nudges coalesce for three seconds and a retry waits 30 seconds.
Check the session, setting, game identity and eligibility before comparing files. A running
game, duplicate catalog id or Steam entry awaiting consent must not get an automatic transfer.
The launch check in §8 can restore before a process starts. Ordinary restores refuse even
a starting session.

`cloudsaves/sync.go::decide` uses the last successful local and remote digests for the
account and catalog id. In an automatic pass the first applicable row wins.

| Observed copies | Action |
|---|---|
| Both absent | Skip empty saves. |
| Local only | Upload. |
| Remote only | Download. |
| Same digest, or both still match their own last digest | Record the pair as synced. |
| Only local changed | Upload conditionally against the observed remote digest. |
| Only remote changed | Download. |
| Both changed without a common match | Persist a conflict. Keep both copies until the player chooses. |

`SyncNow` clears the exclusion and opts a Steam entry in for its current catalog id. Legacy
consent can pass to a unique eligible entry. `ResolveConflict` requires a recorded conflict.
When both copies exist, a change to the recorded pair requires a fresh choice unless the copies
already agree. Keeping local uses `If-Match` against the cloud digest. A competing upload can
therefore return a new conflict. `PullRemote` needs a cloud copy and can run without a conflict.
Neither choice opts a Steam entry in. `DeleteRemote` excludes the game and revokes its
turn-ons. Before sending DELETE it persists `deletePending` for this account.
After a lost response, an unchanged listing can still precede the deletion.
An absent archive confirms exclusion. Background passes never repeat the
DELETE. `SyncNow` can publish the local saves again by explicit request.
`Forget` also attempts archives absent from the library. With readable state
it records the batch in one write before sending any DELETE and keeps
unconfirmed entries for reconciliation. An unreadable file stays untouched
and blocks sync while manual deletion remains available.

The cloud status store replays events received during a load over that
snapshot. Switching accounts drops the previous account's pending loads and
queued events, including loading indicators and error notifications.

`transfers.go::lockOperation` serializes a pass or a manual request with active transfers.
Only the network request on a private archive releases `opMu` via `startTransfer`. A launch
for a different catalog game of the same owner can proceed in that interval. The transfer
takes the lock back before signalling waiters. `beginManual` pins the credential before
waiting. Upload compares the finished archive's content digest with the scanned files.
On download the service checks the session, catalog identity and configured saves folder
before snapshot and restore. It hashes local files again before restore. Divergent progress
becomes a conflict and blocks a pending launch.
A returning worker must preserve changes to other games in `commitState`. Test both cross-game progress and the
same-game or changed-account refusal.

### Local snapshots

`savebackup` serializes work per library entry. `Create` makes a manual snapshot. Updates
and cloud imports use `SnapshotPath` with a known source. With the corresponding settings
enabled, `SessionStarting` waits up to 20 seconds for a pre-launch copy and `SessionStopped`
schedules an after-session copy. With pre-launch copies switched off, the hook still
settles a restore journal under the game lock. An unresolved journal blocks Play with
`savebackup.recovery_pending`. The timeout path also checks for the journal.
Other copy failures normally allow launch (§8). See `saves:backups` for the result.

A snapshot holds `files/` and `snapshot.json`. Copies over 500 MiB carry a `Large` warning. Capture checks space and verifies the copy
before publishing it. The launch path can skip a tree matching the newest file metadata.
Session, launch, cloud and pre-restore copies can reuse the latest matching digest.
On a restore retry the protected source can also serve as the safety copy
after verifying its files. This preserves the previous progress even with
a limit of one automatic copy.
Manual and update requests retain distinct copies. Rotation keeps at least one automatic
snapshot (`SaveBackupLimit`), skips manual and broken entries and protects a restore source.
A rotation error can accompany an already created snapshot. Deletion renames to `.partial`
before removal. Recovery sweeps unfinished work and migrates legacy `saves/` entries.

### Restoring a snapshot

1. Under the game lock, recover interrupted work, verify the chosen snapshot against its
   digest and check the destination and process. `RestoreBeforeLaunch` is reserved for
   the cloud launch check. `Restore` enforces the ordinary session guard.
2. Protect existing saves with a pre-restore snapshot, check free space and write
   `restore.json` with `copying=true` before staging. Staging and previous paths derive
   from the destination, with suffixes `.typhon-restore` and `.typhon-previous`.
3. Verify staging. If saves exist, persist `copying=false` before the two renames.
   Recheck cancellation and the game, move existing saves aside, then rename staging
   to current. With no original folder, keep `copying=true` through the single rename.
4. `restore.go::resolve` discards staging while `copying=true`, including after a
   late refusal. It restores a previous tree if current is missing and cleans up after
   a completed swap. Older journals with no original and `copying=false` can still
   promote verified staging. Ambiguous states keep the journal for a later retry.
