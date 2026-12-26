---
paths:
  - "frontend/src/**"
---

# Svelte 5 / TS: layer rules

- Layers: `lib/services/*` wrap bindings behind the `inWails` guard (reads return an empty value,
  writes throw; one policy per file); `lib/stores/*` subscribe to events and hold state; components
  and `routes/` never import `bindings/` directly.
- Store init: `Events.On(...)` first, then `await list()`. A new `init*` returns a disposer; many older
  stores that `App.svelte` starts once through `afterHandoff` return nothing (`initDownloads`,
  `initSources`, `initLan`, ...). Do not copy that.
- Event names and payloads go through constants and types, not `'x:y'` literals or an unchecked
  `event.data as X`. A new event: Go constant → `RegisterEvent` → TS constant and type → subscription.
- Errors from Go arrive as `typhon:<code>`; the text comes from the domain i18n table. Parsing
  Russian prose from Go is forbidden; if a new code is needed, add it in Go and in the table together.
- All UI strings go through i18n with `ru` as the source of keys. Mirror them in `en`, `pt-BR`, `es` and `de`.
  Confirmations use `ConfirmModal`, not `window.confirm`.
- One game lives in three stores (`downloads`, `installations`, `libraryGames`); join them through
  shared selectors in `lib/`, not a hand-written `.find` in a component. Desktop and Big Picture share
  one behaviour implementation; divergent copies (such as `ownsDownload`) are forbidden.
- A component over ~600 lines or with more than one responsibility is split into a child
  component/controller in a separate, behaviour-free commit before the change that needs it.
- Checks: `npm run check`, `npx vitest run <file>`, the `node` project (last line of this file); for
  screen behaviour, before/after screenshots in the live app (desktop and Big Picture).

## Built to last

The frontend is rebuilt to stay for years and to be extended by themes, later by plugins, in one style.

- A port or rebuild is hunted first (`typhon-hunter` on the old code). The brief lists the defects
  found; the diff closes each or names it as deferred. Defects outside the ported part are reported,
  not fixed (AGENTS.md: no unrelated refactors). Behaviour users rely on is kept (Hard rule 4).
- Interactive components follow the WAI-ARIA pattern of their kind (dialog, menu, tabs, combobox,
  switch, tooltip). Behaviour is proven in `*.dom.test.ts` (jsdom, Testing Library and user-event via
  `lib/testing/dom.ts`): click, typing, Tab order, Escape, focus trap and return, ARIA state. An SSR
  test proves markup only; neither replaces the live run for Wails integration.
- Colours, radii, shadows, fonts, durations and z-index come from tokens (`styles/tokens.css`
  themable, `styles/shell.css` fixed). A literal in a component is a defect; do not add exceptions to
  the guards in `styles/*.test.ts`.
- Theme tokens, `data-part` names and `layout.json` ids are public API for themes. A new one is added
  to every holder (`tokens.css`, `internal/theme/tokens.go` and `presets.go`, `layout.json`, the theme
  skill) in one commit; a rename or removal keeps existing themes working through
  `internal/theme/contract.go` and is documented in `THEMING.md`.
- New routes, nav items, top-bar actions, game-page blocks, settings sections and backdrop claims
  (`lib/stores/ambient.ts`: `claimAmbient` for a screen's game, `restAmbient` for a page's resting
  picture; `lib/stores/stage.ts`: `claimStage` for the sharp art across the top) are one registry entry
  plus one component, never an `if` chain in a shared component. Where no registry exists yet, the
  first such feature creates it.
- Before writing a button, menu, dialog, tab, switch, select, progress bar or notice, look for the base
  component in `lib/components/` (`Page.svelte` is the page container). A missing variant is added to
  the base component; no local copies, no `:global` reach-in.
- `$derived` before `$effect`; every effect and listener cleans up.

## Learned the hard way

Add a line when a mistake repeats; drop one a guard now enforces.

- Anything that opens over the page (menu, list, hint, panel, results) is a layer: `lib/layers`
  decides Escape, outside presses, Tab and focus return; `anchorTo` (`lib/utils/position.ts`) places
  it. No new `clickOutside`, window listener, z-index or keyframes (`utils/clickOutside.ts` remains
  only for components not rebuilt yet; do not copy them).
- jsdom does not prove focus order, held keys (a repeated keydown, `event.repeat`, activates nothing),
  scrolling or placement. Drive those in a real browser before the stage is called done. A
  source-text guard is a tripwire, not proof. jsdom 30's `:focus-visible` is stateful
  (`#lastFocusVisible` in `@asamuzakjp/dom-selector`): a second `matches` on the same focused element
  can differ from the first, so assert it once, right after the real key event.
- A control that reports through `onchange` never writes the value itself: it shows what the caller
  holds, so a refused or failed change does not stay on screen as a guess.
- A hint on a control goes through `Tooltip`, never a native `title`. State is exposed
  (`aria-pressed`, `aria-expanded`), not only coloured.
- New i18n strings (`lib/i18n/catalog/{ru,en,pt-BR,es,de}`) land in a commit before the one that uses them; fold
  fixes of unpublished commits into them.
- A hand-added listener that changes state uses `on` from `svelte/events`, not `addEventListener`:
  Chromium sends `focusout` synchronously while Svelte removes a focused node, and a raw handler
  setting `$state` there throws `state_unsafe_mutation`. jsdom sends none: a test patches
  `Element.prototype.remove` to dispatch `focusout` first.
- A pressed control never turns `disabled` or vanishes while it holds focus: Chromium drops focus to
  `<body>`, jsdom does not. `busy` keeps it; when it has to go, hand focus on
  (`utils/focusHandOff.ts`), and only if it held focus at the press (WebKit does not focus a clicked
  button). Assert the focus target in the test.
- A `reason` that is `''` while `disabled` leaves the button natively disabled (the guard in
  `heldControls.guard.test.ts` reads the attribute, not its value): an own running action is `busy`;
  every state that disables gives words.
- A Retry in a load-error notice goes through `Notice`'s `retry` (`bind:retrying` is guarded); its
  "fails again" test must go red when `run` answers `true`.
- The Wails dev build is `vite build --mode development`, so `import.meta.env.DEV` is false there:
  gate dev-only code on `import.meta.env.MODE === 'development'`, inline (see
  `lib/navigation/showcase.ts`).
- A `$state` object does not track `Object.hasOwn(obj, key)`; ask with `key in obj`.
- Focus moved by script (`focusQuietly`, `focusHandOff`) does not scroll: on a scrolling page bring the
  target into view (`routes/library/roving.ts::revealFocus`). A Tab stop and a hand-off target are kept
  by item id, not index: a re-sort or a leaving item shifts the index.
- A component that stays mounted between openings (a dialog that reads its target from a store) starts
  every opening from scratch: reset per-opening state, bound flags such as `retrying` included, in an
  effect keyed on the target object, and ignore an answer that arrives from the previous opening.
- Words on the stage (`.stage-copy`) bring a plate that eases out past their block: the block and its
  parents clip nothing (a guard pins only the carousel), and the class is on only while the stage
  shows the picture. Shoot such screens with wide art, without it (cover look) and in a light preset;
  jsdom sees none of the three.
- After a split, a negative whole-screen claim ("never shows a raw error", "nothing sends without
  asking") keeps reading the whole screen: glob the folder and pin the file list. A positive claim
  follows its part.
- State moved into a factory object with getters and setters: a field a part writes or binds needs a
  setter, and neither svelte-check nor `bind:` notices a missing one: pin it with a source test; where
  the outside only resets, expose a method.
- A modifier class on a component's root must not reuse the class of one of its inner parts
  (`class:fill` against the track's `.fill`): the part's rule paints the root, and only a headless
  frame shows it. A layout fix made for one control is measured on the others it touches first.
- `Intl.ListFormat(..., { type: 'unit' })` joins Russian items with bare spaces: use a catalogued
  separator and assert the whole string in ru and en.
- `inert` on a disabled region removes the control's value from the accessibility tree: keep the
  native `disabled` there and guard that callers pass it.
- Test a fix inside a screen through the gate that mounts it (`App.svelte` shows the splash while
  `bootstrapping`; a test of the sign-in screen alone never ran in the app).
- "Not known yet" is not "no": `facts?.portable ?? false` left a switch live while the read was pending
  or had failed. A control whose safety depends on a read waits for it and says so.
- "Not lost" / "back in the form" must hold across leaving the screen and under every order of
  answers, or it is not said: every text the screen can hold has a named place, and the last resort is
  a Copy action.
- A toast that carries the player's text or an action is dismissed, and refuses, when the signed-in
  account changes.
- A store's page is cleared on every session change before the new session's first read; an event
  heard while signed out is dropped.
- A read dropped as "never used" is probed on the parent commit first (the startup friends read fed
  every screen that does not check `friendsLoaded`).
- A desktop width or height step is an `@container` query in rem (`docs/PATTERNS.md` F11; guard
  `styles/windowQueries.test.ts`): the interface scale changes rem, and the full sidebar narrows the
  page at the same window width. Check a frame in a browser at the least window of every scale, not
  only at 100 %.
- A screen's dom test speaks the language its settings fixture resolves (`language: 'system'` is
  English in jsdom, though the setup file sets `ru`): ask a claim about words in ru and en through the
  fixture, or a lower-case Russian clause passes unseen.
- Guards read sources from other folders (`styles/theme-contrast.test.ts`,
  `lib/components/pageHeadings.test.ts`, `lib/library/errors.composed.test.ts`), so a change in one
  folder can fail a test in another. All are in the `node` project: before reporting a frontend change
  run `npx vitest run --project node --maxWorkers=2` (about a minute), whatever folders it touched.
- A dom test of a rule that must hold after pointer and focus have left (`.open` beside `:hover` and
  `:focus-within`) first calls `user.hover(document.body)` and `blur()` and asserts both left: after
  `user.click` jsdom keeps `:hover` on the target, so the test stays green without the rule.
- A stored picture (`/media/…`) drawn small passes `width` to `Artwork`, and a pixel read goes through `backdrop/pixels.ts::loadPictureAt`: without
  it Go sends the original. A new width goes into Go's `variantWidths` and
  `lib/library/artWidth.ts::ART_WIDTHS` together (`artWidth.test.ts`).
- A window action the OS only queues (fullscreen on macOS) is sent once per turn
  (`stores/window.ts::runWindowAction`), and its state is read at start as well as from events: a
  second toggle undoes the first, and a reloaded page gets no event for a state it is already in.
