---
name: typhon-live-smoke
description: Use when a change touches the user journey in Typhon Launcher (sources, download, install, launch, update, remove, settings, Big Picture) and unit tests cannot prove it — to run the scenario in the live app with screenshots.
---

# Live scenario run

Match the screen, log and on-disk state. Use only test data, fixture library paths and the intended
test backend. Check existing processes and ports before starting. Control and stop only your own
instance. Follow the owner's monitor and focus preferences for every test window.

## Windows QA

Build with `wails3 task build:qa`. Check for `portable.txt` beside `bin/typhon.exe` before launching.
It overrides the environment (`internal/settings/portablemode.go`). If present, use a separate clean
QA location. Set `TYPHON_PORTABLE_DIR` for the child process to a clean absolute test directory.
`TYPHON_TEST_DATA_DIR` works only with devmock, which cannot build on Windows. Verify the new PID,
`[qa]` title, isolated log and WebView2 endpoint (`127.0.0.1:9333` by default, configurable with
`TYPHON_QA_CDP_PORT`) before driving the window. See [DEBUGGING](../../../docs/DEBUGGING.md) for
QA settings. Use disposable games and a test feed for the relevant steps below.

## Baseline scenario (devmock, about 10 minutes)

1. Set `TYPHON_TEST_DATA_DIR` to an isolated absolute path; the window opens, `typhon.log` has no `ERROR` at startup.
2. Sources: add a test catalog feed from a fixture file, wait for releases and matching.
3. Download: add a task, pause/resume, progress event in the UI, `downloads.json` updates.
4. Install: completion → plan → install (devmock worker) → the game in the library with a
   `.typhon-install.json` marker.
5. Launch/stop: `game:started`/`game:stopped`, playtime recorded, no false crash classification.
6. Update and rollback if `updates` changed: the journal appears and disappears, `.previous` handled per
   setting.
7. Remove: files deleted only within their boundaries, the record archived, `library-excluded.json`.
8. Settings: a changed setting survives a restart.
9. Big Picture: the same screens for the changed flow (the controller mode is a separate implementation).

## Recording

Before/after screenshots of each affected screen (desktop and Big Picture) in `output/<task>/screens/`;
log excerpts for the key events; file state (`ls`, size, `jq` on keys). The report is a table step →
expectation → observation → match/mismatch, plus what stayed unverified (Windows-only, a real game,
CrossOver).

A browser run that replaces Go's answers (a state devmock cannot reach) proves the frontend only. For
each replaced call name the Go test that proves the real answer in that state, or list the pair as
unverified. Example: a dialog passed such a run while the real `Status()` did not list the conflict
the launch gate had blocked on.
Its fixtures carry Go's real values: full codes (`diskusage.reason.only_copy`), the payload the store
destructures, totals that add up; a wrong fixture reads as a product bug. The test server has no
library folder and no account: patch the setting in the page's `GetSettings` answer (never in Go); a
signed-in scene answers every call of the backend-bound packages in the page. Toasts are drawn by the
live island (`.live-island .head .text`). A choice the page keeps in `localStorage` is stored
JSON-encoded (`JSON.stringify('compact')`): a raw string is dropped and the run shows the defaults.
Scroll keys scroll the nearest scrollable ancestor of the focused region: measure its `scrollTop`.
A probe of a hover-less screen needs a Playwright context with `hasTouch` and `isMobile`: CDP
`Emulation.setEmulatedMedia` accepts `hover: none` without error and changes nothing. Log
`matchMedia('(hover: none)').matches` first, or the frames show the mouse layout. With motion on the
live island shows the toasts and the stack is empty: a probe of the stack sets `reducedMotion: 'reduce'`.

## Do not

Re-download or re-install for one screenshot when the state already exists; mix the user's release
state with test state; treat an SSR snapshot or a green vitest as a substitute for this run; count a
browser run with replaced Go answers as proof of the real Go behaviour.
