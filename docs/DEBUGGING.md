# Typhon Launcher — Debugging

Where to look when something misbehaves. Navigation and evidence policy: [INDEX.md](INDEX.md). Paths use `<ConfigDir>` = `os.UserConfigDir()/Typhon` (`%AppData%\Typhon` on Windows, `~/Library/Application Support/Typhon` on macOS) and `<Library>` = the user-chosen `<parent>/TyphonLibrary` with `Games/`, `Downloads/`, `Screenshots/`.

In a `devmock` build, an absolute `TYPHON_TEST_DATA_DIR` overrides `<ConfigDir>` directly (`internal/settings/configdir_devmock.go`). If unset, devmock uses the same default location as the native build. The override is ignored by non-devmock builds. It does not isolate the library root, CrossOver bottles, credentials supplied through env, or backend traffic; choose fixture paths and an explicit test backend for the intended scenario.

## 1. Logs

| Log | Path | Producer | Notes |
|---|---|---|---|
| Main log | `<ConfigDir>/typhon.log`, rotated to `typhon.log.1..5` at 10 MiB (`internal/app/logging.go::InitLogging`, `newRotatingWriter`) | `slog` text handler, level Info; also mirrored to stderr | Wrapped by `diagnostics.NewLogHandler` so Error records are queued for upload when consented. Startup line: `typhon starting version=…`; devmock adds `devmock build: Windows-only subsystems are mocked`. |
| Installer log | `<ConfigDir>/installer-<installID>.log` (Inno `/LOG=`, MSI `/L*v`; UTF-16LE for Inno) | the installer | Deleted after a successful chain (`internal/install/flow.go::dropInstallerLog`); read by `installer_phase.go::installerLogVerifying` to detect the "verifying" phase and by `runSilentChain` to forgive GOG crashes after "Installation process succeeded." |
| CrossOver log | `<ConfigDir>/installer-<id>.log.wine.log` (darwin) | cxstart | not cleaned by the launcher |
| Elevated worker log | `<ConfigDir>/worker-<installID>.log` — **devmock only** (`internal/install/elevate_devmock.go`) | worker stdout/stderr | Windows worker writes only `worker-<id>-state.json` |
| Self-update worker | `<ConfigDir>/selfupdate/worker/worker.log` + `progress.json` (devmock), `last-update.json` (outcome, all platforms) | `internal/selfupdate/worker_run.go` | Outcome is shown in "About" on the next start (`selfupdate.Service.GetOutcome`) |
| Installguard trace | stderr of the bridge / worker when `TYPHON_INSTALLGUARD_TRACE=1` | `internal/installguard`, `internal/wine/run.go` | per-window and per-process decisions |
| Log export | "Settings → export logs" → `app.Service.ExportLogs` builds a zip (`LogBundle`) next to the logs with `scrubLines` redaction; "send logs" → `diagnostics.Service.SendLogs` posts to `/v1/diagnostics/logs` | | |

Test-only helper output: `go test` in `internal/download` runs a package-wide goroutine leak check (`leakcheck_test.go::TestMain`); a leaked goroutine fails the whole package, not the test that leaked.

## 2. Environment variables and flags

Runtime (production binary):

| Variable | Effect | Read in |
|---|---|---|
| `TYPHON_API_URL` | backend base URL; must be `https` unless host is loopback | `internal/account/config.go::BaseURL`, `ValidateBaseURL` |
| `TYPHON_API_TOKEN` | session token instead of the OS credential store (dev) | `internal/account/credential.go::NewCredentialStore` (`envCredentialStore`) |
| `TYPHON_WINE_RUNTIME` | `wine` selects standalone Wine even with CrossOver installed. Otherwise prefer CrossOver. Restart after changing runtimes. | `internal/wine/detect.go::Detect` |
| `TYPHON_STEAM_BOTTLE` | name of the shared Steam prefix under the selected runtime’s bottles directory (default `Steam`) | `internal/wine/shared.go::SharedBottleName` |
| `TYPHON_INSTALLGUARD_TRACE` | verbose installer-guard tracing | `internal/installguard/*_windows.go`, `internal/wine/run.go` |
| `TYPHON_RELEASE_PRIVATE_KEY` | CI only: ed25519 key for `cmd/signrelease` | `cmd/signrelease/main.go` |
| `TORRENT_STORAGE_DEFAULT_FILE_IO` | forced to `classic` by `internal/download/classicio` unless set | anacrolix storage |

devmock build only (`-tags devmock`, never compiled into Windows):

| Variable | Default | Effect |
|---|---|---|
| `TYPHON_TEST_DATA_DIR` | unset | absolute config directory override; no automatic isolation when unset (`internal/settings/configdir_devmock.go`) |
| `TYPHON_DEVMOCK_ELEVATE` | `1` | `0` = fake install directly, otherwise go through the worker spec/state/cancel protocol (`internal/install/runner_devmock.go`) |
| `TYPHON_DEVMOCK_INSTALL_SECONDS` | `2` | duration of the fake install (`0` allowed) |
| `TYPHON_DEVMOCK_GAME_SECONDS` | `60` | lifetime of a fake game process (`internal/devmock/registry.go`) |
| `TYPHON_DEVMOCK_STATE_DIR` | `<ConfigDir>` | where `devmock-processes.json` and the fake `system32/` live |
| `TYPHON_DEVMOCK_AWAY_SECONDS` | 600 | idle threshold for presence "away" (`internal/online/online.go::awayAfterFrom`) |
| `TYPHON_DEVMOCK_MANIFEST_URL`, `TYPHON_DEVMOCK_RELEASE_PUBKEY` | — | point self-update at `tools/devrelease` (`internal/selfupdate/url_devmock.go`, `key_devmock.go`) |
| `TYPHON_DEVMOCK_COMPAT_STATS` | — | path to a ready compat-stats snapshot (`main.go::compatStatsPath`) |

qa build only (`-tags qa`, `wails3 task build:qa`; Windows only, never with `production`: `qa_forbid.go`, `scripts/check-build-tags.sh`):

| Variable | Default | Effect |
|---|---|---|
| `TYPHON_QA_CDP_PORT` | `9333` | WebView2 DevTools port on 127.0.0.1 (`qa_on.go`) |
| `TYPHON_QA_MANIFEST_URL`, `TYPHON_QA_RELEASE_PUBKEY` | — | point self-update at `tools/devrelease -windows` (§4.2). Both or neither; the URL is accepted only as `http://127.0.0.1:<port>` or `http://localhost:<port>`, the key as base64 of 32 bytes; anything else fails the selfupdate service at construction and the launcher exits at start with the reason in its log (no window), never falls back. The source is accepted only in portable mode (`TYPHON_PORTABLE_DIR` or `portable.txt`): there the launcher updates the portable way (zip, file swap); without it the start fails the same way, because the update record, cache and worker would sit in the `%APPDATA%\Typhon` of the installed launcher (`mode_qa.go`). The check is on the variable only: a local listener can redirect, and what it serves is trusted through the key and the signed hashes. A `slog.Warn` names the URL when the source is active (`internal/selfupdate/qa_source.go`, `url_qa.go`, `key_qa.go`, `mode_qa.go`). The `TYPHON_DEVMOCK_*` pair is never read by a qa build |

Profile intro experiment (`experiment/red-profile` only). Set `VITE_LOCAL_PROFILE_EFFECTS=1` for
the frontend build of an isolated QA launcher. This is a Vite build switch independent of Go tags.
From the repository root, run `node tools/profile-effects/server.mjs` on a free loopback port 19737.
With motion enabled, opening a desktop profile sends its lowercased username to this local server.
Use fixture accounts only. Edit `tools/profile-effects/profiles.json` and reopen the profile to
reload its assignment. The sample `red` plays `red.webm` after 500 ms for five seconds. A missing
assignment or unavailable server leaves the profile usable. Builds without the switch send no request.

Test gates (all skip by default): `TYPHON_WINE_LIVE=1` (+ `TYPHON_WINE_LIVE_INSTALLER`, `TYPHON_GUARD_FIXTURE_EXE`, `TYPHON_GUARD_X86_FIXTURE_EXE`, `TYPHON_INNO_COMPILER_INSTALLER`, `TYPHON_GUARD_REAL_INSTALLER`, `TYPHON_GUARD_FULL_INSTALL`, `TYPHON_GUARD_VISIBLE_INSTALL`), `TYPHON_KEYCHAIN_LIVE=1`, `TYPHON_PE_LIVE`, `TYPHON_LIVE_PICKER_DIR`/`_FILE`, `TYPHON_METADATA_API`/`TYPHON_METADATA_TOKEN` (`internal/metadata/live_test.go`), `TYPHON_STEAM_E2E_URL` (`typhonapi/steam_e2e_test.go`). See `TEST_MAP.md`.

CLI arguments of the launcher binary: `--play <libraryGameID>`, `--install-worker <spec.json>`, `--install-broker <dir>`, `--selfupdate-worker <spec.json>` (`bootstrap_modes.go::runHelperMode`). Wails: `--disable-gpu` is passed to WebView2 when `HardwareAcceleration` is off (`main.go::browserArgs`).

## 3. Commands

```bash
# build / run (Windows target on Windows; native on macOS)
wails3 task build            # bin/typhon(.exe)
wails3 task run
wails3 task dev              # hot reload, vite on 127.0.0.1:9245
wails3 task package          # NSIS installer / .app; darwin:package:zip for the update bundle

# macOS/Linux development with Windows-only subsystems mocked
wails3 task build:devmock
wails3 task run:devmock
wails3 task dev:devmock
wails3 task test:devmock
wails3 task devrelease VERSION=0.9.9      # mock self-update source on 127.0.0.1:8099 (§4.1); prints the two TYPHON_DEVMOCK_* vars; on Windows it passes -windows (§4.2)

# Go checks: select those relevant to the change; this is not a mandatory sequence.
# Main/internal scope avoids unrelated generated build/ios packages.
gofmt -l . && go vet . ./internal/... && go build . ./internal/... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build . ./internal/...
go test ./internal/... && CGO_ENABLED=1 go test -race ./internal/... && CGO_ENABLED=1 go test -race -tags devmock ./internal/...
golangci-lint run --new-from-rev=origin/dev --whole-files=false ./...    # pinned v2.13.1, `wails3 task lint:install`
go run ./tools/lintbaseline
go run ./tools/lintbaseline -tags devmock
# Baseline changes: use the typhon-lint-baseline skill; -update writes the file.

# frontend (from frontend/)
npm run check && npm run test && npm run build          # bindings: wails3 task common:generate:bindings
npx vitest run --project dom                            # only the *.dom.test.ts behaviour tests (jsdom); --project node for the rest
```

Live-window verification on macOS (screenshots, clicks, single instance): [typhon-live-check](../../.agents/skills/typhon-live-check/SKILL.md). Never use the user's real `<ConfigDir>` as a test fixture; tests use `t.TempDir()` and `NewServiceAt(...)` constructors.

The build/run examples above are separate commands. Before running the app, set an isolated absolute `TYPHON_TEST_DATA_DIR` for devmock and configure fixture library paths and the intended `TYPHON_API_URL`. Do not copy the whole command block as a workflow.

The Wails development build (`common:build:frontend DEV=true`, also `build:devmock`) runs
`vite build --mode development`, so `import.meta.env.DEV` is false there; dev-only code is gated on
`import.meta.env.MODE === 'development'` (`lib/navigation/showcase.ts`, guard `devGate.test.ts`). The
"Component showcase" sidebar entry exists only in such builds; a release build folds it out.

## 4. Reproducing the main flows (devmock on macOS unless stated)

| Flow | How | Watch |
|---|---|---|
| Startup | `wails3 task run:devmock`; window title `Typhon [devmock]` | `typhon.log` startup lines, every `ServiceStartup` logs its recovery decisions |
| Source refresh | Sources → add a URL or a local feed file (`sources.Service.AddSourceFile`; feed JSON format in `internal/sources/feed/feed.go::Entry`, limits in `limits.go`); manual `RefreshSource` | `source refresh started`, `source:updated`, `release:*` events; `<ConfigDir>/releases/<sourceID>.json` |
| Search | search bar → `search.Service.Search` (library + catalog + releases) | pure in-memory, no state |
| Download | release → download → `download.Manager.FetchMetadata` → `StartDownloadFrom` | `download started/completed`, `<ConfigDir>/downloads.json`, `<Library>/Downloads/<name>` |
| Install | `AutoInstall` setting or Downloads → install → `install.Service.InspectDownload` + `Start`; devmock runs the fake installer (`TYPHON_DEVMOCK_INSTALL_SECONDS`) | `install started/completed`, `installations.json`, `<Library>/Games/<name>[.partial]`, `worker-<id>-*` files when `TYPHON_DEVMOCK_ELEVATE≠0` |
| Executable detection | after install with several `.exe` the record goes `waiting_for_user`; `install executable chosen` / `install waiting for user` log lines list scored candidates | `internal/exepicker/detect.go::FindExecutables`, `HighConfidence` |
| Launch | Library → Play → `library.Service.PlayGame`; devmock spawns a fake process registered in `devmock-processes.json` for `TYPHON_DEVMOCK_GAME_SECONDS` | `game started/stopped`, `game:started/stopped` events, playtime in `library.json` |
| Update detection | edit the feed file: same `distributionId`, higher `version`, refresh the source | `update available`, `<ConfigDir>/updates.json`; rules in `internal/updates/resolver.go::ResolveUpdate` |
| Update install | game page → update → `updates.Service.PreparePlan` → `StartUpdate` | `<Library>/Games/.staging/<gameID>`, `<installDir>.previous`, `journal.json`, `update:*` events |
| Self-update | mock source of §4.1, start devmock with its `update.env`; About → check | `selfupdate/state.json`, `selfupdate/<version>/<artifact>[.partial]`, `selfupdate/worker/*`, `launcher:update_status` |
| Move between disks | game page → move → `relocate.Service.MoveGame` (or Settings → library folder → `MoveLibrary`) | `moves.json`, `<target>.staging`, `move:*` events |
| Uninstall / delete | game page → remove → `install.Service.InspectRemoval` + `RemoveGame` | `<installDir>.removing[-N]`, `removals.json`, `install:removed`, `library-excluded.json` |
| Crash recovery | kill the process (`kill -9`) mid-flow, restart | `ServiceStartup` log lines listed in §7 |

Windows-only paths (UAC worker, `.lnk`, registry uninstall, Credential Manager) cannot be reproduced on macOS; the devmock protocol tests are the closest stand-in, and `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build . ./internal/...` proves compilation only.

### 4.1 Self-update against the mock source

`tools/devrelease` builds devmock launchers of consecutive versions (only `-X typhon/internal/app.Version`
differs), signs a manifest for each with `Notes` and `Releases` and serves them on 127.0.0.1. Run it from
the tree the test app is built from, after the frontend build, so the new versions carry the same UI.

```bash
go run ./tools/devrelease -version 1.4.2 -count 3 -seconds 20 -state <dir>   # or wails3 task devrelease VERSION=1.4.2 -- -state <dir>
source <dir>/update.env    # in the launcher wrapper, before exec: TYPHON_DEVMOCK_MANIFEST_URL and _RELEASE_PUBKEY
curl -s 127.0.0.1:8099/control                     # mode, pace, chain, what the last launcher was offered
curl -s -X POST '127.0.0.1:8099/control?fail=hash'  # switch a failure on; fail= switches back to normal
curl -s -X POST '127.0.0.1:8099/control?seconds=60' # pace of downloads that start afterwards
```

- `-state <dir>` keeps the signing key (`release-key`) between runs and writes `update.env`; `-notes <file>`
  takes a JSON array of `{summary, changes:[{kind,text}]}` (entry i for version i, a built-in Russian
  sample otherwise); `-seconds N` makes one whole artifact take about N s (0: full speed); `-artifact
  <binary>` serves one pre-built version (`-count 1`).
- The manifest offers the oldest version newer than the request's `X-Typhon-Version`, so after each
  update the next one of the chain is offered; past the last one the launcher is up to date. Replay
  from the start needs the original binary back and a launcher restart.
- With `TYPHON_DEVMOCK_MANIFEST_URL` set a devmock launcher updates as an installed one even in portable
  mode (`selfupdate/mode_devmock.go`): plain artifact, rename over the running binary. The worker and the
  relaunched launcher inherit the environment, so `TYPHON_PORTABLE_DIR`, `TYPHON_TEST_DATA_DIR` and the
  `TYPHON_DEVMOCK_*` switches still apply; the relaunched process's stdout/stderr are not the wrapper's
  (its log is `<ConfigDir>/typhon.log`, the worker's `<ConfigDir>/selfupdate/worker/worker.log`).
- The startup check runs at once, then every 15 min (failed quiet checks retry from 30 s); a quiet check
  does not show its error. About → "check for updates" asks at once and shows the code.

| `fail=` | What the source does | Code in the launcher |
|---|---|---|
| `manifest-500` | manifest answers 500 | `selfupdate.manifest_status` |
| `bad-signature` | manifest signed with a stranger key | `selfupdate.bad_signature` |
| `unknown-key` | manifest names an unknown key id | `selfupdate.unknown_key` |
| `artifact-500` | artifact answers 500 | `selfupdate.artifact_status` after 3 tries (about 7 s) |
| `stall` | no byte past the middle (or past the current position) until cleared or the client leaves | `selfupdate.stalled` after the 60 s guard × 3 tries; clearing the mode in time lets the same transfer carry on |
| `hash` | right length, last byte flipped | `selfupdate.hash_mismatch` at the end of the download |
| `size` | one byte short | `selfupdate.size_mismatch` |

The listener binds 127.0.0.1 and refuses any non-loopback peer; `POST /control` with an `Origin` header
(a web page) is refused.

### 4.2 Self-update on Windows against the mock source (qa build, portable)

This path has never been run by the people who wrote it: on macOS it is proven to compile
(`GOOS=windows go vet -tags qa`, a real cross-build) and by the tests of `tools/devrelease` and
`internal/selfupdate`, nothing more.

This is the one mechanism for fake launcher updates on Windows: a qa build reads only
`TYPHON_QA_MANIFEST_URL` and `TYPHON_QA_RELEASE_PUBKEY` (§2), loopback only, and only in portable mode;
started without `TYPHON_PORTABLE_DIR` or `portable.txt` it refuses the source at start instead of
writing test updates into the installed launcher's `%APPDATA%\Typhon`.

`tools/devrelease -windows` serves the chain of §4.1 to a qa `typhon.exe` in portable mode. For each
version it cross-builds `typhon.exe` with the flags of `build:qa` (`-tags qa`, windows/amd64), zips it
as `typhon-<v>-portable.zip` with one top-level `typhon.exe` (checked with `selfupdate.CheckPortableZip`
before publishing) and signs a windows/amd64 manifest whose installer entry carries the portable fields.
No installer is built: the installer entry names `typhon-<v>-not-an-installer.txt`, so only a portable
launcher can walk the chain (zip, file swap, hand-over method `exe-zip`). The Windows resource (icon,
DPI awareness) is generated with `wails3 generate syso` when `wails3` is on PATH and removed after the
builds; without it the builds go without and the tool says so. `frontend/dist` must already be built.
With `-state <dir>` it writes `update.ps1` next to `update.env`; `/control`, `-seconds` and `fail=` work
as in §4.1. It runs from macOS or from Windows; on a Windows host `-windows` is the only mode (without it
the tool stops with a sentence, devmock does not compile there), and `wails3 task devrelease
VERSION=x.y.z` adds it there.

On the Windows machine, from the repository root, after the usual frontend install:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\qa-updates.ps1
```

The script rebuilds the frontend (a `frontend\dist` left by another branch would otherwise be embedded),
builds `bin\typhon.exe` at `VERSION` with `go run ./tools/devrelease -windows -build-only -version
<version>` and starts `go run ./tools/devrelease -windows -version
<next patch> -count 10 -seconds 5 -state %LOCALAPPDATA%\TyphonQAUpdates\devrelease` in a second window,
waits for `http://127.0.0.1:8099/control`, dot-sources `update.ps1`, points `TYPHON_PORTABLE_DIR` at a
fresh `%LOCALAPPDATA%\TyphonQAUpdates\portable-<time>` folder and starts the launcher. It never runs
`npm ci`. Each run rebuilds `bin\typhon.exe`, which the chain replaces in place, and leaves its
`portable-<time>` folder behind. If devrelease stops before it serves, the second window keeps its
output and the script stops with a sentence instead of waiting.

Both the initial build and the update chain reuse an existing `wails_windows_amd64.syso`. When they
generate the resource, they remove it after the build, including on failure. The build environment
(`GOOS`, `GOARCH`, `CGO_ENABLED`) applies only to the Go compiler process.

## 5. State on disk

Everything under `<ConfigDir>` unless noted. Format: **E** = `storage.Save` envelope `{"version":N,"data":…}`, **R** = raw JSON via `storage.WriteAtomic`. Corrupt (non-`ErrNotExist`) load → the owning constructor or `ServiceStartup` fails and the launcher exits (`main.go::fatal`), except where noted.

| File | Owner | Format | Contents |
|---|---|---|---|
| `settings.json` | `internal/settings` | R | `Settings` struct; consent keys re-read via `consentProbe` |
| `library.json`, `library-excluded.json` | `internal/library` | R | games incl. archived (`Archived: true`); dirs the user removed (discovery ignores them) |
| `<installDir>/.typhon-install.json` | `internal/library/marker.go` | E | install marker (gameId, release ids, executable rel path) — lets discovery re-adopt a folder after a move |
| `installations.json`, `removals.json` | `internal/install` | R | `[]Installation` and the removal journal. A staged entry records the path, game, original directory and library choice. Legacy entries contain only a path. Uninstaller notes prevent a second vendor run. See [FLOWS §12](FLOWS.md#12-uninstall--delete). |
| `installer-<id>.log`, `worker-<id>-{spec.json,state.json,discover.ini,cancel}`, `broker-<downloadID>/{pin.json,spec.json,alive,abort}` | `internal/install` | R / markers | worker files are never deleted; `alive` mtime is the broker heartbeat |
| `downloads.json`, `torrents/<infohash>.torrent`, `meta/piece-completion.json` (+`.broken-<ts>`), `meta/` payloads | `internal/download` | R | records (no progress), cached metainfo, piece bitsets |
| `updates.json`, `update_history.json`, `rollbacks.json`, `journal.json`, `verify.json`, `manifests/<gameID>.json`, `saves/<gameID>[.partial\|.replaced]` | `internal/updates` | E | offers/plans, history (200), `.previous` entries, in-flight swap/patch/inplace journals, verify verdicts, SHA-256 manifests, saves snapshots |
| `moves.json`, `moves/<jobID>.json` | `internal/relocate` | E | Move jobs with recovery stage, remaining queue and references to leftover copies. Hash manifest per copied item. See [FLOWS §11](FLOWS.md#11-migration-between-disks-relocate). |
| `sources.json`, `releases/<sourceID>.json` | `internal/sources` | E | sources; releases per source (a parser change is invisible until the source is refreshed) |
| `catalog.json`, `catalog-changes.json`, `match_overrides.json`, `catalog-redirects.json`, `catalog-pages/<sha256>.json` | `internal/catalog` | E | games and pending page edits (back up and restore together), learned matches, id redirects, cached remote browse pages |
| `media_assets.json`, `metadata_attempts.json`, `media/` | `internal/metadata` | E / files | asset index, retry backoff per game, cover/screenshot/artwork files served at `/media/<rel>`; `media/sized/<rel>.<size>-<mtime>.w<N>.{jpg,png}` are resized copies made on demand for `/media/<rel>?w=N` (N in 128/256/384/640/960), rebuildable: swept at start and removed with their asset, safe to delete by hand |
| `history.json`, `playlog.json`, `compat.json`, `compat-stats.json`, `compat-client.json`, `installation.json` | history, playlog, compat, clientid | E / R | operation journal; 90-day sessions; launch outcomes; shared stats; two anonymous ids |
| `account.json`, `profile.json`, `devmock-credential.json` | account | E / R | guest flag, cached profile, devmock token. Real token in Credential Manager / Keychain |
| `sync.json`, `sync-<sha256(owner)>.json` | accountsync | E | Constructor reads the old unscoped file. A signed-in sync uses the owner's file. `lastSettings` holds the comparison base for independent edits. `removed` tracks unconfirmed deletions, `tombstones` the removals seen, `pending` a device counter to retry and `retained` a local installation kept after a cloud removal. |
| `cloud-saves-<sha256(owner)>.json`, `cloud-saves-tmp/` | `internal/cloudsaves` | E | per account and catalog game id: digests, `syncedAt`, recorded conflict, `excluded` (cloud copy deleted by hand), `steamOn` (library entry id → catalog id of the Steam entry the player turned sync on for), `steamHandOver` (catalog id → true: a version 1 turn-on waiting for its entry); file version 2 |
| `save-backups/<game>/<snapshot>/{snapshot.json,files/}`, `save-backups/<game>/restore.json` | `internal/savebackup` | R | Metadata and restore journal. Live saves, `.typhon-restore` and `.typhon-previous` are siblings at the restore destination. Legacy copies come from `saves/`. See FLOWS §17. |
| `lanshares.json`, `lan/` | `internal/lan` | E / files | shares and their torrents |
| `themes.json`, `titles-dict.json`, `titles-dict-remote.json` | theme, titlesdict | E / R | user themes (each carries `"contract": 2` once written by 2.0; a theme without it is converted in memory on read and reaches the file on the next write, the envelope version stays 1); title dictionary |
| `selfupdate/state.json`, `selfupdate/release-notes.json`, `selfupdate/<version>/<artifact>[.partial]`, `selfupdate/worker/{update-spec.json,last-update.json,typhon-update-<pid>.exe}` | `internal/selfupdate` | E / R | status, notes, resumable artifact, worker hand-off |
| `diagnostics/pending/<unix>.json`, `diagnostics/pending/rejected/` | `internal/diagnostics` | E | unsent error batches; batches the server rejected |
| `devmock-processes.json` | `internal/devmock` | R | fake process registry (devmock) |
| `~/Library/Application Support/Typhon/Wine/Bottles/<name>/typhon-bottle.json` | `internal/wine/bottle.go` | R | Typhon-owned Wine prefix. The optional shared Steam prefix is user-managed and carries no marker. |
| `~/Library/Application Support/CrossOver/Bottles/<name>/typhon-bottle.json` | `internal/wine/bottle.go` | R | marker that Typhon created this bottle (the shared Steam bottle has none) |
| `~/Library/LaunchAgents/<label>.plist` | `internal/autostart/autostart_darwin.go` | plist | autostart |

A `ServiceStartup` error is also fatal: Wails returns `error starting service '<name>': …` from `Run` and `main.go::fatal("run application")` exits. A documented exception is `download`, which quarantines a corrupt `meta/piece-completion.json` (renamed `.broken-<unix>`) and starts empty instead of failing.

## 6. Temporary directories and markers

| Marker | Owner | Meaning / who cleans |
|---|---|---|
| `.tmp-*` next to any state file | `storage.WriteAtomic` | leftover temp of an interrupted atomic write; harmless |
| `<Library>/Games/<name>.partial` | `internal/install` | portable/archive staging; `sweepPartial` at startup (move-mode partials are *recovered*, not deleted) |
| `<installDir>.removing[-N]` | `internal/install/removal.go` | renamed before `RemoveAll`; `sweepRemovals` at startup |
| `<Library>/Games/.staging/<gameID>` | `internal/updates` | new version before the swap; removed at startup for games left Failed |
| `<installDir>.previous`, `.previous.repair`, `.replaced`, `.patch-backup` | `internal/updates` | rollback copy (kept per `KeepPreviousVersion`), repair backup, parked bad install, per-patch merge backup |
| `<file>.typhon-tmp`, `<backup>/added.list` | `internal/platform/fsops.go::MergeDirWithBackup` | patch merge staging |
| `<target>.staging` | `internal/relocate` | verified copy before commit |
| `<newRoot>.repoint-staging` | `internal/download/repoint.go` | cross-volume downloads move |
| `<file>.part` | anacrolix | incomplete torrent file (disabled for in-place downloads) |
| `<bottle>/drive_c/typhon-installguard-*/` | `internal/installguard/asset` | extracted bridge; kept on purpose when the installer tree could not be confirmed stopped |
| `catalog-migration-backups/` | `internal/catalogmigration` (untracked WIP) | offline migration backups |

## 7. Failure signatures

Symptom → first suspects. Log lines are `slog` messages to grep in `typhon.log`.

| Symptom | Look at | Log anchors |
|---|---|---|
| Launcher exits at start | `main.go::fatal("<stage>")`; the named constructor's load. Usually a corrupt state file — do **not** delete it blindly, read it | `startup failed stage=… err=…`, `read <file>` / `parse <file>` |
| A subsystem keeps working but shows a red banner | `*:degraded` — persist failed, memory rolled back (`download/manager.go::persistLocked`, `updates/service.go::markDegradedLocked`, `relocate/service.go::transition`, `sources`, `history`, `playlog`) | `persist installations`, `save sources`, `persist moves journal` |
| Download stuck in `verifying` / never completes | `download/manager.go::sample` (needs `selectedHashed`), `verify.go::verifyFilesOnDisk` (`.part` left ⇒ `download.file_incomplete`), AV on Windows (`download.blocked_by_av`) | `torrent write error`, `metadata timeout`, `torrent already attached elsewhere` |
| Two downloads of the same torrent / "hash busy" | `download/reuse.go::reserveHash` family; a torrent reused by verify/repair/update holds the hash | `download.hash_busy` |
| The downloads screen says the list could not be read, with Retry | `frontend/src/lib/stores/downloads.ts::downloadsLoadError`: the first `List` rejected (later failed reads keep the list); Retry = `reloadDownloads`. A list Go itself could not load at startup is fatal there (`download/manager.go::loadLocked`), not this notice | `downloads.json`, `typhon.log` at start |
| Start answers `download.metadata_required` | `download/fetch.go::handBack` / `giveUpLocked`: nothing waits for the torrent (no fetch, the client stopped or replaced, the probe refused). The window fetches the same source once (`AddDownloadModal`; Big Picture `gameDownload.ts::nothingWaiting`); after a `DiscardMetadata` during the start the cause comes alone | `hand back fetched torrent`, `add torrent` |
| `download.save_failed` / `download.state_unread` | `download/manager.go::persistLocked`: the write failed (`download.save_failed`, with the red banner through `download:degraded`), or the stored list was never read so every write is refused (`download.state_unread`) | `persist downloads` |
| `download.metainfo_not_saved`, `download.selection_lost`, `download.root_unknown` | the `.torrent` could not be kept (`keepMetainfo`; the fetched torrent waits again); the choice of files is gone (`applySelection`); the folder of the data could not be told apart, nothing deleted (`DeleteData`) | `torrents/<hash>.torrent`, `downloads.json` |
| Install fails with no user text | error lacks a `uierr` code → check `frontend/src/lib/install/installErrors.ts` table and `internal/install/uicodes_test.go` | `install failed` |
| Install `interrupted` after restart | `install/service.go::ServiceStartup` and `install/recovery.go`: worker alive/done → resume; `crashFinalizable` → finalize; else interrupted | `installation worker still running, resuming`, `installation committed before crash, finalizing`, `installation interrupted` |
| A console image shows as a failed install with no Retry | the record's `error` is `install.image_release_mismatch`: the download's `origin.{gameId,platform}` differ from what the sources hold for `origin.releaseId`; final by design (`installErrors.ts::canRetryInstall`), `downloads.json` `imageAttempted` stops the attempt at the next start; the image file stays in the download | `image install refused` |
| The catalog is not trimmed at start | `catalog_trim.go`: downloads or installs did not read their list, or the launcher was closed first | `catalog not compacted: a reference list is not read`, `catalog compaction stopped by shutdown`, `compact catalog` |
| Install dir kept after cancel | by design when the installer tree was not confirmed stopped (`install.installer_not_confirmed_stopped`) | `keep install dir, installer not confirmed stopped`, `job object kill-on-close unavailable, falling back` |
| Wrong `.exe` chosen / game does not launch | `exepicker/detect.go::scoreExe`; `library.PlayGame` errors `library.executable_missing`, `library.runtime_failed`, `library.launch_failed`; compat journal `compat.json` | `install executable chosen offered=…`, `launch game`, `prepare game runtime` |
| Play reports a saves hold | `cloud.syncing` means a download is running or proved necessary. A different game's archive request for this player allows a launch to proceed. `cloud.conflict_unresolved` asks which version to keep, including recorded conflicts offline. `savebackup.recovery_pending` means the pre-launch backup could not settle an interrupted restore. A launch URI skips both hooks. | `pre-launch hook stopped the launch` (WARN, `error=`). Tray or shortcut also logs `play held back by saves` and hands the launch to the window through `launch:pending` (FLOWS §8). Check `find the game of a held-back launch` if nothing resumes. |
| A local backup seems absent after Play | Check the before-launch and after-session settings, the resolved saves folder, the newest snapshot and the 20 s launch limit. An unchanged tree can reuse an existing copy. Rotation leaves manual and broken entries alone. | Check `saves:backups` and the game page. A rotation failure can leave the new copy intact. For interrupted restores preserve the journal, live saves and both siblings until their state is understood (FLOWS §17). |
| The game starts although the cloud holds a newer copy | the cloud check let it start: cloud error, no answer within `launchTimeout` (10 s) before anything was proved, a saves folder a pass would skip, a Steam game the player has not turned sync on for (`cloud.steam_off`), a game excluded by deleting its cloud copy, cloud saves off, signed out, two library entries of the game, no catalog id, unreadable state file; with a recorded conflict, the player chose "play with the saves on this computer" in the conflict dialog within the last 30 s (`AllowLaunchOnce`, memory only, one launch, no log line) | `pre-launch hook failed, launching anyway` (WARN, `error=cloud saves check before launch: …`); `cloud saves check finished after the launch stopped waiting` (WARN: the background check failed after its launch gave up waiting) |
| Session not detected / playtime not counted | `library/watch.go::detectTick` (3 s idle, 1 s during confirmation or play), `processMatch.confirm` (directory matches only), `procs.List` per OS (Darwin uses `wine.relativeGames` for relative child commands), `PathUnknown` processes | `scan running processes` warnings |
| No update offered although the feed has a newer version | `updates/resolver.go`: `sameDistribution` (same `SourceID` + `DistributionID`, legacy: exact `ReleaseID`), `usable` (available, URIs, canonical game), `Compatible` (edition), confidence < 0.6 ⇒ `new_release`; `UpdateCheckAutomatically` off ⇒ only manual `CheckUpdates` | `update available`, `bind legacy installation to distribution` |
| Update failed "прервано" after restart | `updates/apply.go::recoverJournals` per journal kind; a journal that cannot be recovered stays in `journal.json` | `recover swap journal`, `restore previous version`, `unknown swap journal kind` |
| `.previous` folders piling up | `KeepPreviousVersion` (`off`/`first_launch`/`day`), `HandleSessionEnded` (session ≥ 60 s), `sweepPrevious` every 15 min | `previous version removed after a successful launch`, `previous version expired` |
| Move left `<target>.staging` | `relocate/recover.go` by stage; `ErrAmbiguousRecovery` when both source and target exist at commit | `remove move staging`, `mark move failed on recovery`, `unknown move stage on recovery` |
| Source refresh silently does nothing | conditional GET returned 304 (`result.NotModified`), source disabled, backoff after failures (`retryDelay`, up to 1 h), `SourceRefreshInterval=manual` | `source refresh started`, `source feed served from the preview cache` |
| Feed rejected | `sources/feed/guard.go` (loopback/private host, redirect to private), Cloudflare challenge, `limits.go` caps, content-type not JSON | `source:error` payload (URL hidden) |
| Covers missing | `metadata/service.go` budget/backoff (`metadata_attempts.json`), rate limit `RateLimitError`, provider nil when `typhonapi.New` failed (`metadata provider disabled`), media served from `/media/<rel>` | `metadata provider disabled` |
| A picture is drawn at full size, or a `?w=` picture looks soft | `lib/library/artWidth.ts::artAt` (the `width` prop of `Artwork`; no width ⇒ the original), `metadata/handler.go::serveVariant` (a width not listed, a picture no wider, over `maxVariantPixels` or a failed decode ⇒ the original, a failure with `Cache-Control: no-cache`), `metadata/variants.go::variantCache` (2 scales at once) | `media variant failed, serving the original` (WARN, once per file and content), `media variant made` (DEBUG), `sweep media variants` (WARN) |
| A game shows its cover (or generated art) instead of a wide picture | `metadata/service.go::hero`: stored `HeroAssetID` → `wideHero` (Steam background ≥ 1280 px wide, ratio 2.7–3.5, else first stored screenshot or artwork, width ≥ 1280, ratio 1.5–2.6) → the cover with `heroIsPoster`; a poster gives no wide hero (`lib/game/view.ts::pickHero`, `lib/library/entries.ts::entryHeroArt`) and `ArtFiles` gives the Steam grid none. Check the game's Steam background and screenshot/artwork entries in `media_assets.json` (width, height, `sourceUrl`): none fits ⇒ the poster is right. A game seen only in the library can get a Steam background and logo plus at most one gallery fallback from the art refresh (`heroRef`: sized fit, else the first unsized screenshot; a stored URL is not fetched again, so a stored picture that does not fit stays until the next full refresh); backoff in `metadata_attempts.json`. On the stage and the game page the answer is `stores/stage.ts::stageWide`: "no" once `metadata.ts::artAnswered` holds the id with no wide art in `gameArt` (an answer, an update or a failed request) or once the picture failed to load (`stagePictureFailed`); "unknown" until then | `download hero image`, `download image`, `download cover` (WARN, with url) |
| A game shows another game's picture after a re-match | `metadata/service.go::buildAssets`: the Steam background and logo require the same app id. Stored cover, screenshots and artworks carry over only while `sameMatch` (the answer's IGDB/Steam id equals the game's) and, for a kind, only when every download of it failed; the art refresh drops a previous match's pictures and its `HeroAssetID`. Compare `gameId`/`sourceUrl` in `media_assets.json` with the game's `ExternalIDs` in `catalog.json`. The UI keeps art in `stores/metadata.ts::gameArt` until `metadata:updated` replaces it | `batch metadata rejected` (INFO), `download cover` (WARN) |
| The library page says it is empty or that nothing matches | `frontend/src/lib/library/empty.ts::emptyReason`: loading (first list not here), failed (`stores/library.ts::libraryLoadError`, notice with Retry), empty, all-hidden, no-match with what narrows it (search text, a filter other than All, a source, a status, a collection). "Watched" lists only watched games and ignores source and status; a hidden game shows only under "Hidden" (not in the carousel, the row, the source menu or the genres). Choices persist: filter/source/status/collection/search (a `heroHidden` an earlier build stored is dropped when read: the carousel cannot be put away) in sessionStorage `typhon:library:choices`, sort `typhon:library:sort` and grid/list `typhon:library:view` in localStorage (`stores/libraryPrefs.ts`, `stores/ui.ts`). A collections load failure is `stores/collections.ts::collectionsState` = failed (one toast, Retry in the collections row). The page says the count, or why it is empty, once in a polite status (`[data-library-status]`, `Library.svelte::ANNOUNCE_MS`) after a filter, search, source, status, collection or sort settles; nothing at open or on a game update | none: read `libraryLoadError` and the stored choices |
| Self-update never applies | `selfupdate/service.go::ApplyUpdate` needs `StateReady`; signature/hash (`VerifyFile`) re-checked at startup; worker outcome in `selfupdate/worker/last-update.json` | `selfupdate: …`, worker `progress.json` stages |
| macOS: game will not start, Wine or CrossOver installed | `wine.Detect` roots, bottle `EnsureContext`/`SharedBottle`, `RequiresSteam` tri-state (`nil`/`true` ⇒ shared Steam bottle), drive letter re-pinning (`wine/drive.go`) | `installing into shared bottle`, `shared bottle covers install`, `prepare game runtime` |
| Tray icon missing on macOS | check via Accessibility (`osascript … count of menu bars` = 2), not `CGWindowListCopyWindowInfo`; macOS 26 "Allow in menu bar" setting | `apply tray` |
| Telemetry/social requests absent | consent: `UsageStatsAllowed`/`DiagnosticsAllowed` require `TelemetryConsentVersion == 2`; `AccountSync`; `clientid.Load` failure disables heartbeat/usagestats/diagnostics entirely | `load client identity` |
| Custom theme changed size or lost a value after an upgrade, or its import is refused | `internal/theme/contract.go::toCurrentContract`: a theme without `contract` is read as 1.x (values equal to the released preset follow the current preset, the user's rem lengths are multiplied by 1.1, a user `--accent` also fills the new `--accent-bright`; rem inside custom CSS is not touched, but `data-part` selectors on a renamed part are rewritten through `renamedParts`, unless the CSS is refused by the current rules); a stored theme whose id equals a built-in id is renamed at load (`service.go::unshadowStored`); `contract` above 2 ⇒ `theme.unsupported_version` (`service.go::decodeTheme`); a 1.x launcher importing a 2.0 file ⇒ `theme.invalid_format`; after a downgrade a 1.x write drops the marker, see `lostContractMarker` | the conversion is not logged; `stored theme css refused by current rules`, `theme source reload failed`, `theme source is missing` |
| A toast or a "download failed" message is not in the corner | With animations on it is in the live island at the top centre (`LiveIsland`; `liveIslandOn` empties the stack); with animations off, system reduced motion or in Big Picture it is in the corner stack (`Toasts`). A screenshot without the top edge looks like "no message". | — |
| A save conflict is found but no dialog opens by itself | Only a launch held back by `cloud.conflict_unresolved` opens `CloudConflictModal`. The conflict is also in the bell and marked on the game's cards and rows: none of that shows while the status is not `enabled` and `signedIn` (`cloudsaves.ts::unsettledConflicts`), and the bell skips a game the library lacks. A conflict found in the background is said once: in the live island (`save-conflict:<gameId>` message, 12 s, action "choose a version"), with animations off or in Big Picture as a toast with the same action (`liveIslandFeed.ts::trackConflicts`, FLOWS §8 2c). It is not said again for the same recorded copies, while its dialog is open, or while a launch of that game waits on Go (`library.ts::launchesInFlight`). The sidebar line leaves the game out while the island holds it. With that game's page open it is said by the page's banner under the hero (`CloudConflictBanner`) and the island, toast and sidebar line stay silent for it; if neither shows, check `cloudStatus.games` for `state: conflict` and whether the banner is waiting for the status load (`cloudStatusLoading`). | — |
| A PS3 game is hard to close on macOS | By [default](https://github.com/RPCS3/rpcs3/blob/b2e52d63/rpcs3/rpcs3qt/shortcut_settings.cpp#L69-L80) Esc leaves fullscreen. Assign **Stop/Exit Game** under **Configuration → Keyboard Shortcuts → Game Window Shortcuts** in RPCS3. Save first if you need to force a stop in Typhon. For a windowed start remove any explicit `--fullscreen` and check [RPCS3's own fullscreen and saved window settings](https://github.com/RPCS3/rpcs3/blob/b2e52d63/rpcs3/rpcs3qt/gs_frame.cpp#L716-L732), including **Emulator → Start games in fullscreen mode**. | `internal/emulators/platforms.go` and the game's launch arguments |
| A Vita game stays in a window despite `-F` | Check the Vita3K build. The SDL frontend gained [fullscreen support](https://github.com/Vita3K/Vita3K/pull/4390) after build 4259. Build 4713 responds to `-F` for packages, folders and installed IDs. Use the official emulator build with this change | `Vita3K --version` and the swapchain size in its log on macOS |
| A console image is registered under another game (the page of a PC game offers Play for another game's image, the image's own page does not find it) | `downloads.json` `origin.{gameId,title,cover,platform}` of the download, then its `library.json` entry (the catalog id, title and cover); an `origin.gameId` equal to the page's game for a release taken from "Other versions" means a build before `lib/game/releases.ts::relatedOwner` (v1.4.0 and v1.4.1 have the defect); an existing entry is not repaired by an update; from 2.0 such a request is refused (`install.image_release_mismatch`) and an equal title no longer brings back a card linked to another game | — |
| A note appears in another game, or text is lost after switching games | `library.json` `notes` of both entries; `routes/game/GameNotes.svelte` fixes its game id when the block is created and flushes to the old game when it is handed another; older builds read the page's current id at save time | — |
| Play is missing on the game page | `lib/game/view.ts::primaryAction`: Update in its place (`updateAvailable`), "Choose executable" when `lib/library/launch.ts::canPlay` is false (the entry has no `executable` and no `external.launchUri`: check it in `library.json`), a progress button while the game's files are installed, updated, repaired or moved or a launch is in flight, Stop while running; a download of an installed game no longer hides Play; Big Picture offers no Launch when `canPlay` is false and shows a note | — |
| Test hangs ~10 min | forged `worker-<id>-state.json` without the `Run` token (`install/elevated.go::runElevated`), `t.Skip`/`t.Fatal` while holding a mutex whose cleanup needs it, real Wine prefix or CrossOver bottle created because `prepareRuntime` was not stubbed | — |

Error text reaching the UI is `typhon:<code>: <detail>` (`internal/uierr`); the code is what the frontend translates (`frontend/src/lib/i18n/errors.ts::errorCode`); where a code says so the detail is data, not prose (`errorDetail`: for `install.dest_not_empty` it is only the suggested folder). An error without a code renders as generic text — that is a bug in the Go side, not in i18n.

## 8. Where to look first, by area

- **Persistence / "my data disappeared"**: `internal/storage/doc.go`, the owner's `load`/`persist` pair, then `INVARIANTS.md` I-1–I-3. Check for `.tmp-*` leftovers and `*.broken-*` quarantines.
- **Anything with two renames** (update swap, rollback, move, repoint, self-update bundle swap): `FLOWS.md` §14, the journal file, the `ServiceStartup` recovery function of the owner.
- **Process/child ownership**: `internal/install/elevated.go`, `runner_*.go`, `internal/library/sessions.go` (`sessionWG` is not waited on shutdown by design — games outlive the launcher), `internal/wine/run.go`.
- **Frontend shows stale state**: the store's `init*()` in `frontend/src/lib/stores/*.ts` and whether the Go side emitted under the lock (it must not) — `emit` sites are listed per package in `CODEMAP.md`.
- **Windows-only behaviour on a Mac**: cannot be run; read `*_windows.go`, cross-compile with `GOOS=windows`, and check the corresponding `*_windows_test.go` exists (`TEST_MAP.md`).

Historical findings from 2026-09-10 are catalogued in the untracked `AUDIT_FABLE_5_1.md` (TYPHON-AUDIT-001…016: cloud `Owned` flag, sync removals never applied, provenance inheritance on reinstall, `MoveGame` into an existing empty dir on Windows, unjournaled `Rollback` renames, broker spec trust, and more). Treat them as suspects when a symptom matches; re-check their current status before calling them open or fixed.
