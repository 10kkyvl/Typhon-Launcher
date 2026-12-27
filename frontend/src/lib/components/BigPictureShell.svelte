<script lang="ts">
  import { bpAction } from '../bigpicture/button';
  import { onMount, tick, untrack } from 'svelte';
  import { on } from 'svelte/events';
  import { ArrowLeft, Download, Gamepad2, House, Library, Menu, Monitor, Search, Settings, TriangleAlert, User, Users, WifiOff } from '@lucide/svelte';
  import { startBigPictureInput, type BigPictureCommand, type BigPictureDevice } from '../bigpicture/input';
  import { watchPageToasts } from '../bigpicture/pageToasts';
  import { watchPageFocus } from '../bigpicture/pageFocus';
  import { focusControl, moveFocus } from '../bigpicture/navigation';
  import { layerCommand, layerTakesInput } from '../bigpicture/layers';
  import { exitBigPicture, restoreBigPictureWindow } from '../bigpicture/mode';
  import { createBigPictureSession } from '../bigpicture/session';
  import { createItemFocus, type ItemPlace } from '../bigpicture/itemFocus';
  import { entry, popPage, pushPage, type Page, type Section } from '../bigpicture/router';
  import type { BigPicturePageHandle, RequestText, TextRequest } from '../bigpicture/contracts';
  import { bindPendingLaunchSession } from '../stores/pendingLaunch';
  import { launchGame } from '../services/library';
  import { conflictedGames, openCloudConflict } from '../stores/cloudsaves';
  import { libraryGamesById, runningGames } from '../stores/library';
  import { downloads } from '../stores/downloads';
  import { authState, isOffline, leaveGuest } from '../stores/user';
  import { selfUpdateApplying } from '../stores/selfupdate';
  import { t, locale } from '../i18n';
  import HomePage from '../bigpicture/components/HomePage.svelte';
  import LibraryPage from '../bigpicture/components/LibraryPage.svelte';
  import CatalogPage from '../bigpicture/components/CatalogPage.svelte';
  import GamePage from '../bigpicture/components/GamePage.svelte';
  import DownloadsPage from '../bigpicture/components/DownloadsPage.svelte';
  import SettingsPage from '../bigpicture/components/SettingsPage.svelte';
  import ProfilePage from '../bigpicture/components/ProfilePage.svelte';
  import SocialPage from '../bigpicture/components/SocialPage.svelte';
  import ScreenKeyboard from '../bigpicture/components/ScreenKeyboard.svelte';
  import Toasts from './Toasts.svelte';
  import { topModal } from '../layers';
  import { watchToastRegion } from './toastRegion';
  import type { ToastEnd } from './toastSpot';
  import { bigPictureGame, bigPictureSearch, cancelPendingLink } from '../stores/launchNavigation';
  import { bigPictureStyle } from '../bigpicture/palette';
  import { displayedAccent } from '../theme/apply';
  import { activeTheme } from '../stores/theme';
  import { settings } from '../stores/settings';
  import { initConflictToasts } from '../stores/liveIslandFeed';
  import '../bigpicture/styles.css';

  let shell: HTMLElement;
  let stage = $state<HTMLElement>();
  let pages = $state([entry({ name: 'home' })]);
  let menu = $state(false);
  let textRequest = $state<TextRequest | null>(null);
  let device = $state<BigPictureDevice>('keyboard');
  let exiting = $state(false);
  let failure = $state('');
  let disposed = false;
  let overlayFocus = '';
  let textFocus = '';
  let resolveText: ((value: string | null) => void) | undefined;
  let lastFocused: HTMLElement | undefined;
  let lastFocusKey = '';
  const handles = $state<Record<number, unknown>>({});
  const launchPlaces = new Map<string, { key: number; focus: string }>();
  const active = $derived(pages[pages.length - 1]);
  let toastRegion = $state<HTMLElement>();
  let toastsAt = $state<ToastEnd>('bottom');
  $effect(() => {
    const place = (end: ToastEnd) => (toastsAt = end);
    return $topModal ? watchToastRegion(toastRegion, $topModal, place) : watchPageToasts(shell, toastRegion, place);
  });

  const palette = $derived(bigPictureStyle({ shown: $displayedAccent, theme: $activeTheme, personal: $settings?.accentColor ?? '' }));
  const applyingUpdate = $derived($selfUpdateApplying);
  // A warning toast can expire before the player reaches it. Keep its
  // action in the controller menu while these copies are still unsettled.
  const conflicts = $derived([...$conflictedGames].flatMap((id) => $libraryGamesById.get(id) ?? []));
  const currentDownloads = $derived($downloads.filter((item) => item.status !== 'completed'));
  function activeHandle() { return handles[active.key] as BigPicturePageHandle | undefined; }
  const sections = $derived.by(() => {
    $locale;
    return [
    { name: 'home' as const, title: $t('bp.home'), icon: House },
    { name: 'library' as const, title: $t('bp.library'), icon: Library },
    { name: 'catalog' as const, title: $t('bp.catalogTitle'), icon: Search },
    { name: 'downloads' as const, title: $t('bp.downloads'), icon: Download },
    { name: 'settings' as const, title: $t('bp.settingsTitle'), icon: Settings },
    { name: 'profile' as const, title: $t('bp.profileTitle'), icon: User },
    { name: 'social' as const, title: $t('bp.friendsTitle'), icon: Users },
    ];
  });

  // Buttons, and links with an address (a store page) that A opens through the same click.
  function controls(root: HTMLElement | undefined, pending = false): HTMLElement[] {
    const buttons = pending ? 'button[data-bp-focus]' : 'button[data-bp-focus]:not(:disabled)';
    return root ? [...root.querySelectorAll<HTMLElement>(`${buttons}, a[href][data-bp-focus]`)]
      .filter((node) => node.getClientRects().length > 0 && !node.closest('[inert], [hidden], [aria-hidden="true"]')) : [];
  }
  function scope(): HTMLElement | undefined {
    return [...shell.querySelectorAll<HTMLElement>('[data-bp-scope]')]
      .filter((node) => node.getClientRects().length > 0 && !node.closest('[hidden], [inert]')).at(-1) ?? stage;
  }
  function activePage(root = scope()): HTMLElement | undefined {
    return root === stage ? stage?.querySelector<HTMLElement>(`[data-bp-page="${active.key}"]`) ?? stage : root;
  }
  // Where focus stood in a list, per part of the screen (the stage, each dialog): a dialog that closes
  // after taking an item away hands focus on from the item the page had focused before it opened.
  const items = createItemFocus(() => activePage(), (row) => controls(row.parentElement ?? row, true).filter((node) => row.contains(node)));
  const places = new WeakMap<Element, ItemPlace | null>();
  function remember(node: HTMLElement) {
    lastFocused = node; lastFocusKey = node.dataset.bpFocus ?? '';
    const part = node.closest('[data-bp-scope]') ?? stage;
    if (part) places.set(part, items.placeOf(node));
  }
  function currentFocus(): string { return (document.activeElement as HTMLElement)?.dataset?.bpFocus ?? ''; }
  function focusKey(key: string, root = scope()): boolean {
    const target = controls(root).find((node) => node.dataset.bpFocus === key);
    if (!target) return false;
    focusControl(target); return true;
  }
  async function focusPage(key = active.focus, recoveryRoot?: HTMLElement) {
    await tick();
    if (disposed || applyingUpdate) return;
    const root = scope();
    // A dialog or the on-screen keyboard may already have handed focus on during the tick.
    if (recoveryRoot && (root !== recoveryRoot || controls(root).includes(document.activeElement as HTMLElement))) return;
    if (key && focusKey(key, root)) return;
    const buttons = controls(activePage(root) ?? root);
    focusControl(buttons.find((node) => node.hasAttribute('data-bp-default')) ?? buttons[0] ?? controls(root)[0]);
  }
  async function navigate(page: Page) {
    pages = pushPage(pages, page, currentFocus()); failure = ''; await focusPage();
  }
  $effect(() => {
    const id = $bigPictureGame;
    if (!id) return;
    bigPictureGame.set(null);
    menu = false;
    void navigate({ name: 'game', id });
  });
  $effect(() => {
    const query = $bigPictureSearch;
    if (!query) return;
    bigPictureSearch.set(null);
    menu = false;
    void navigate({ name: 'catalog', query });
  });
  let watchedPage = untrack(() => active.key);
  $effect(() => {
    const key = active.key;
    if (key === watchedPage) return;
    watchedPage = key;
    cancelPendingLink();
  });
  async function section(name: Section) {
    menu = false; pages = [entry({ name })]; failure = ''; await focusPage();
  }
  async function showMenu(show = true) {
    if (show) overlayFocus = currentFocus();
    menu = show; await tick();
    if (show) await focusPage('menu-resume');
    else if (!focusKey(overlayFocus)) await focusPage();
  }
  function back() {
    if (textRequest) { finishText(null); return; }
    if (menu) { void showMenu(false); return; }
    if (activeHandle()?.handleCommand?.('back')) return;
    if (pages.length > 1) { pages = popPage(pages); void focusPage(); }
    else if (active.page.name !== 'home') void section('home');
    else void showMenu();
  }
  const requestText: RequestText = (request) => {
    if (disposed || resolveText) return Promise.resolve(null);
    textFocus = currentFocus(); textRequest = request;
    return new Promise((resolve) => { resolveText = resolve; });
  };
  function finishText(value: string | null) {
    const resolve = resolveText; resolveText = undefined; textRequest = null;
    void tick().then(() => { if (!disposed) focusKey(textFocus); resolve?.(value); });
  }

  const session = createBigPictureSession({
    async launch(id, resume) {
      // Only the call that owns the launch may record or clear its return
      // point. A second press joins the wait without moving that point.
      launchPlaces.set(id, { key: active.key, focus: currentFocus() });
      let accepted = false;
      try {
        accepted = await (resume ? resume() : launchGame(id));
        return accepted;
      } finally {
        if (!accepted) launchPlaces.delete(id);
      }
    },
    async onReturn(id) {
      if (disposed) return;
      const place = launchPlaces.get(id); launchPlaces.delete(id);
      const index = pages.findIndex((page) => page.key === place?.key);
      if (index >= 0) pages = pages.slice(0, index + 1);
      else pages = pushPage(pages, { name: 'game', id }, currentFocus());
      menu = false;
      await restoreBigPictureWindow();
      if (!disposed && !textRequest) await focusPage(place?.focus);
    },
    onReturnError() { failure = $t('bp.returnError'); },
  });
  const play = session.launch;
  async function leave(account = false) {
    if (exiting) return;
    exiting = true; failure = '';
    try {
      await exitBigPicture();
      if (account && $authState === 'guest') await leaveGuest();
    } catch { failure = $t('bp.exitError'); }
    finally { exiting = false; }
  }
  function command(command: BigPictureCommand) {
    if (!shell || layerCommand(command)) return;
    if (command === 'confirm' || command === 'back' || command === 'menu') cancelPendingLink();
    if (command === 'back') { back(); return; }
    const root = scope();
    if (!root) return;
    if (!textRequest && !menu && activeHandle()?.handleCommand?.(command)) return;
    if (command === 'menu') {
      if (textRequest) finishText(null);
      else if (root === stage || menu) void showMenu(!menu);
      return;
    }
    if (command === 'previous' || command === 'next') {
      if (textRequest || menu || root !== stage) return;
      const index = Math.max(0, sections.slice(0, 4).findIndex((item) => item.name === active.page.name));
      void section(sections[(index + (command === 'next' ? 1 : -1) + 4) % 4].name); return;
    }
    if (command === 'confirm') {
      const element = document.activeElement;
      if (element instanceof HTMLElement && controls(root).includes(element)) element.click();
      else void focusPage();
      return;
    }
    if (root === stage) {
      const page = stage.querySelector<HTMLElement>(`[data-bp-page="${active.key}"]`);
      if (page?.contains(document.activeElement)) {
        // The fixed header can appear geometrically closer than the previous
        // off-screen row. Walk the page first and reach the header at its top.
        if (moveFocus(page, command) || command !== 'up') return;
      }
    }
    moveFocus(root, command);
  }
  function trapTab(event: KeyboardEvent) {
    if (event.key !== 'Tab' || event.metaKey || event.ctrlKey || event.altKey || applyingUpdate || layerTakesInput()) return;
    const nodes = controls(scope());
    if (!nodes.length) return;
    event.preventDefault();
    const index = nodes.indexOf(document.activeElement as HTMLElement);
    focusControl(nodes[(index + (event.shiftKey ? -1 : 1) + nodes.length) % nodes.length]);
  }
  // Big Picture has no live island: a save conflict is said in its toast corner.
  $effect(() => initConflictToasts());
  onMount(() => {
    // Dialogs are portalled to body. Older WebKit cannot select html from its descendants.
    document.documentElement.classList.add('big-picture-window');
    return () => document.documentElement.classList.remove('big-picture-window');
  });
  onMount(() => {
    const unbindPending = bindPendingLaunchSession(play);
    const unsubscribe = runningGames.subscribe((ids) => session.observe(ids));
    const stopInput = startBigPictureInput({ onCommand: command, isEnabled: () => !applyingUpdate && !exiting, onDevice: (next) => device = next });
    const rememberFocus = (event: FocusEvent) => {
      if (event.target instanceof HTMLElement && event.target.dataset.bpFocus) remember(event.target);
    };
    // WKWebView can leave focus on the previous control after a pointer click.
    // Page and dialog openers save currentFocus() synchronously in their handlers.
    const focusPressed = (event: MouseEvent) => {
      const button = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button[data-bp-focus]') : null;
      if (!button || button === document.activeElement || button.disabled || button.closest('[hidden], [inert]')) return;
      button.focus({ preventScroll: true });
    };
    shell.addEventListener('focusin', rememberFocus);
    const stopPress = on(shell, 'click', focusPressed, { capture: true });
    void focusPage();
    // A completed request can remove/disable the focused button. Recover only
    // when focus is actually lost, never when live progress changes elsewhere.
    const observer = new MutationObserver(() => {
      if (disposed || applyingUpdate || !document.hasFocus() || textRequest || layerTakesInput()) return;
      const root = scope();
      const focused = document.activeElement as HTMLElement;
      if (controls(root).includes(focused)) { remember(focused); return; }
      // Pending controls are often disabled for one RPC. Wait for that same
      // control to return instead of moving the user back to the page header.
      if (lastFocused instanceof HTMLButtonElement && lastFocused.isConnected && lastFocused.disabled && !lastFocused.closest('[hidden], [inert]')) return;
      if (focusKey(lastFocusKey, root)) return;
      const place = root ? places.get(root) : null;
      const next = place ? items.target(place) : null;
      if (next instanceof HTMLButtonElement && next.disabled) { lastFocused = next; lastFocusKey = next.dataset.bpFocus ?? ''; return; }
      if (next) focusControl(next);
      else void focusPage(active.focus, root);
    });
    observer.observe(shell, { childList: true, subtree: true, attributes: true, attributeFilter: ['disabled', 'hidden', 'inert'] });
    return () => {
      disposed = true; observer.disconnect();
      stopPress();
      shell.removeEventListener('focusin', rememberFocus);
      unsubscribe(); unbindPending(); stopInput(); session.dispose();
      resolveText?.(null); resolveText = undefined;
      for (const key of Object.keys(handles)) delete handles[Number(key)];
    };
  });
</script>

<svelte:window onkeydown={trapTab} />
<div class="big-picture" data-big-picture style={palette} bind:this={shell} {@attach watchPageFocus}>
  <div class="stage" bind:this={stage} inert={menu || !!textRequest || applyingUpdate}>
    <header>
      <div class="brand"><img src="/typhon.png" alt="Typhon" /><span>Big Picture</span></div>
      <nav aria-label={$t('bp.menu')}>
        {#each sections.slice(0, 4) as item}
          <button data-bp-focus={`nav-${item.name}`} data-bp-row="header" class:active={pages[0].page.name === item.name} onclick={() => section(item.name)} aria-label={item.title}><item.icon size="22" /><span>{item.title}</span>{#if item.name === 'downloads' && currentDownloads.length}<b>{currentDownloads.length}</b>{/if}</button>
        {/each}
      </nav>
      <div class="header-actions">
        {#if $isOffline}<span title={$t('bp.offline')}><WifiOff size="22" /></span>{/if}
        <button class="utility" data-bp-focus="menu" data-bp-row="header" onclick={() => showMenu()} aria-label={$t('bp.menu')} aria-describedby={conflicts.length ? 'bp-conflict-count' : undefined}>
          <Menu size="26" />
          {#if conflicts.length}<span id="bp-conflict-count" class="conflict-count" title={$t('ui.liveIslandSaveConflict')}><span class="sr-only">{$t('ui.liveIslandSaveConflict')} </span>{conflicts.length}</span>{/if}
        </button>
      </div>
    </header>
    <main>
      {#each pages as page (page.key)}
        <div class="page-slot" data-bp-page={page.key} hidden={page.key !== active.key} inert={page.key !== active.key}>
          {#if page.page.name === 'home'}
            <HomePage bind:this={handles[page.key]} ongame={(id) => navigate({ name: 'game', id })} oncatalog={() => section('catalog')} onlaunch={play} />
          {:else if page.page.name === 'library'}
            <LibraryPage bind:this={handles[page.key]} onlaunch={play} onback={back} ongame={(id) => navigate({ name: 'game', id })} oncatalog={() => section('catalog')} {requestText} />
          {:else if page.page.name === 'catalog'}
            <CatalogPage bind:this={handles[page.key]} initialQuery={page.page.query} onback={back} ongame={(id) => navigate({ name: 'game', id })} {requestText} />
          {:else if page.page.name === 'game'}
            <GamePage bind:this={handles[page.key]} id={page.page.id} onback={back} ondownloads={() => section('downloads')} onlaunch={play} {requestText} />
          {:else if page.page.name === 'downloads'}
            <DownloadsPage bind:this={handles[page.key]} onback={back} ongame={(id) => navigate({ name: 'game', id })} {requestText} />
          {:else if page.page.name === 'settings'}
            <SettingsPage bind:this={handles[page.key]} onback={back} {requestText} />
          {:else if page.page.name === 'profile'}
            <ProfilePage bind:this={handles[page.key]} onback={back} ongame={(id) => navigate({ name: 'game', id })} onaccount={() => leave(true)} {requestText} />
          {:else if page.page.name === 'social'}
            <SocialPage bind:this={handles[page.key]} onback={back} ongame={(id) => navigate({ name: 'game', id })} onaccount={() => leave(true)} {requestText} />
          {/if}
        </div>
      {/each}
    </main>
  </div>
  <footer>
    <div class="hints">
      <span><kbd>{device === 'keyboard' ? '↔ ↕' : '✥'}</kbd>{$t('bp.navigate')}</span>
      <span><kbd>{device === 'keyboard' ? 'Enter' : device === 'playstation' ? '✕' : device === 'xbox' ? 'A' : '1'}</kbd>{$t('bp.select')}</span>
      <span><kbd>{device === 'keyboard' ? 'Esc' : device === 'playstation' ? '○' : device === 'xbox' ? 'B' : '2'}</kbd>{$t('bp.back')}</span>
      <span class="extra-hint"><kbd>{device === 'keyboard' ? 'Q / E' : device === 'playstation' ? 'L1 / R1' : 'LB / RB'}</kbd>{$t('bp.shelves')}</span>
      <span class="extra-hint"><kbd>{device === 'keyboard' ? 'F10' : '☰'}</kbd>{$t('bp.menu')}</span>
    </div>
    <span class="input-device"><Gamepad2 size="20" />{device === 'keyboard' ? $t('bp.controllerHint') : $t('bp.controller')}</span>
  </footer>
  {#if menu}
    <div class="bp-veil">
      <div class="bp-dialog menu-dialog" role="dialog" aria-modal="true" aria-labelledby="bp-menu-title" tabindex="-1" data-bp-scope inert={!!textRequest || applyingUpdate}>
        <h2 id="bp-menu-title">{$t('bp.menu')}</h2>
        <div class="menu-items">
          {#each conflicts as game (game.id)}
            <button class="bp-button menu-conflict" data-bp-focus={`menu-conflict:${encodeURIComponent(game.id)}`} onclick={() => openCloudConflict(game.id)}>
              <TriangleAlert aria-hidden="true" />
              <span>{$t('ui.liveIslandSaveConflict')} · {game.title}</span>
              <strong>{$t('ui.liveIslandChooseVersion')}</strong>
            </button>
          {/each}
          <button class="bp-button" data-bp-focus="menu-resume" data-bp-default onclick={() => showMenu(false)}><ArrowLeft />{$t('bp.resume')}</button>
          {#each sections as item}<button class="bp-button" data-bp-focus={`menu-${item.name}`} onclick={() => section(item.name)}><item.icon />{item.title}</button>{/each}
          <button class="bp-button" data-bp-focus="menu-exit" {...bpAction(exiting, () => leave())}><Monitor />{$t('bp.exit')}</button>
        </div>
        {#if failure}<p class="bp-error" role="alert">{failure}</p>{/if}
      </div>
    </div>
  {/if}
  {#if textRequest}<ScreenKeyboard request={textRequest} ondone={finishText} />{/if}
  {#if failure && !menu}<p class="bp-error floating" role="alert">{failure}</p>{/if}
</div>
<!-- Outside the shell, which goes inert under a shared dialog: toasts stay above such a dialog and usable. -->
<div class="toast-corner" class:at-top={toastsAt === 'top'} style={palette} data-layer-keep bind:this={toastRegion}>
  <Toasts />
</div>

<style>
  .big-picture { --bp-unit: clamp(16px, 1.25vw, 28px); position: fixed; inset: 0; z-index: var(--z-bigpicture); overflow: hidden; background: var(--bg); color: var(--text); font-size: var(--bp-unit); line-height: 1.45; }
  .stage { position: relative; height: calc(100% - 68px); display: flex; flex-direction: column; }
  header { padding: 18px 3vw 12px; display: flex; gap: 20px; justify-content: space-between; align-items: center; flex: none; border-bottom: 1px solid var(--border); }
  .brand { display: flex; align-items: center; gap: 12px; font-size: 16px; white-space: nowrap; letter-spacing: .04em; }.brand img { width: 34px; height: 34px; }
  nav, .header-actions { display: flex; align-items: center; gap: 12px; }nav button { padding: 10px 14px; display: flex; align-items: center; gap: 9px; font-size: .83em; }.active { background: var(--hover-strong); }nav b { font-size: .75em; padding: 1px 6px; background: var(--accent); color: var(--accent-on); border-radius: 4px; }
  .conflict-count { position: absolute; inset: -4px 0 auto auto; padding: 2px 6px; font-size: .75em; background: var(--accent); color: var(--accent-on); border-radius: 6px; }
  .menu-conflict { grid-column: 1 / -1; overflow-wrap: anywhere; flex-wrap: wrap; }
  .menu-conflict span { flex: 1 1 12em; min-width: 0; }
  .menu-conflict strong { font-weight: 500; }
  .utility { position: relative; display: grid; place-items: center; min-width: 46px; min-height: 46px; }
  main { flex: 1; min-height: 0; position: relative; }.page-slot { height: 100%; overflow-y: auto; overflow-anchor: none; scrollbar-width: thin; scroll-padding: 22px; scroll-behavior: smooth; }.page-slot[hidden] { display: none; }
  footer { position: absolute; bottom: 0; inset-inline: 0; height: 68px; padding: 0 3vw; display: flex; justify-content: space-between; gap: 24px; align-items: center; background: color-mix(in srgb, var(--bg) 96%, transparent); border-top: 1px solid var(--border); font-size: clamp(13px, .86vw, 20px); }
  .hints, .hints > span, .input-device { display: flex; align-items: center; gap: 9px; }.hints { gap: 20px; color: var(--text-2); }kbd { display: inline-flex; justify-content: center; align-items: center; min-width: 26px; padding: 3px 6px; font: inherit; font-weight: 600; border: 1px solid var(--border-strong); border-radius: 6px; color: var(--text); }.input-device { color: var(--text-3); font-size: .9em; max-width: 250px; }.input-device :global(svg) { flex: none; }
  .menu-dialog { width: min(760px, 95vw); }.menu-items { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; margin-top: 20px; }.menu-items button { justify-content: flex-start; text-align: left; }.floating { position: absolute; bottom: 85px; left: 4vw; right: 4vw; }
  .toast-corner {
    position: fixed;
    z-index: var(--z-toast);
    right: 3vw;
    top: var(--space-2);
    bottom: 85px;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    justify-content: flex-end;
    pointer-events: none;
  }
  .toast-corner.at-top { justify-content: flex-start; }
  .toast-corner > :global(*) { pointer-events: auto; }
  @media (max-width: 1150px) { .input-device { display: none; }.brand span { display: none; } }
  @media (max-width: 700px) { nav button span { display: none; }.extra-hint { display: none !important; }.menu-items { grid-template-columns: 1fr; } }
  @media (prefers-reduced-motion: reduce) { .page-slot { scroll-behavior: auto; } }
</style>
