<script lang="ts">
  import { Activity, ChartColumn, ChevronDown, ChevronUp, Database, Download, HardDrive, Gamepad2, History, LayoutGrid, LifeBuoy, MonitorDown, Settings, SwatchBook, Users, Wifi } from '@lucide/svelte';
  import { navigate, route, type RouteName } from '../stores/router';
  import { incomingCount } from '../stores/social';
  import { unreadReplies } from '../stores/support';
  import { settings } from '../stores/settings';
  import { navBlocks, themeLayout } from '../stores/layout';
  import type { SidebarItem } from '../theme/layout';
  import { msg } from '../i18n';
  import { SHOWCASE, SHOWCASE_LABEL } from '../navigation/showcase';
  import { Plate, partsThatMove, scrollToShow } from '../motion/plate';
  import ActivityWidget from './ActivityWidget.svelte';
  import BetaBadge from './BetaBadge.svelte';
  import CountBadge from './CountBadge.svelte';
  import LogoMark from './LogoMark.svelte';
  import SidebarStatus from './SidebarStatus.svelte';
  import Tooltip from './Tooltip.svelte';
  import { refuseRepeat } from './refuse';

  let { mode = $bindable('auto') }: { mode?: 'auto' | 'rail' | 'full' } = $props();
  let wordmark = $state<HTMLElement>();
  let autoRail = $state(false);
  const rail = $derived(mode === 'auto' ? autoRail : mode === 'rail');
  const toggleLabel = $derived(rail ? msg('ui.expandSidebar') : msg('ui.collapseSidebar'));

  // The wordmark disappears at the CSS breakpoint, including when only the UI scale changes.
  $effect(() => {
    if (!sidebar || !wordmark || mode !== 'auto' || typeof ResizeObserver !== 'function') return;
    const label = wordmark;
    // Enabling the focused button's tooltip during resize delivery can resize its layer again.
    let frame = 0;
    const observer = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => { autoRail = getComputedStyle(label).display === 'none'; });
    });
    observer.observe(sidebar);
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  });

  let sidebar = $state<HTMLElement>();
  let plateEl = $state<HTMLElement>();
  let nav = $state<HTMLElement>();
  let plate: Plate | undefined;

  type NavItem = { name: RouteName; label: string; icon: typeof LayoutGrid };

  const navItems: Record<SidebarItem, NavItem> = {
    library: { name: 'library', label: msg('ui.library'), icon: LayoutGrid },
    catalog: { name: 'catalog', label: msg('ui.allGames'), icon: Gamepad2 },
    installed: { name: 'installed', label: msg('ui.installed'), icon: MonitorDown },
    diskusage: { name: 'diskusage', label: msg('diskusage.nav'), icon: HardDrive },
    downloads: { name: 'downloads', label: msg('ui.downloadsNav'), icon: Download },
    sources: { name: 'sources', label: msg('ui.sourcesNav'), icon: Database },
    friends: { name: 'friends', label: msg('ui.friends'), icon: Users },
    activity: { name: 'activity', label: msg('ui.activity'), icon: Activity },
    stats: { name: 'stats', label: msg('stats.nav'), icon: ChartColumn },
    history: { name: 'history', label: msg('ui.history'), icon: History },
    lan: { name: 'lan', label: msg('ui.localNetwork'), icon: Wifi },
  };

  const blocks = $derived(navBlocks($themeLayout.entries, Boolean($settings?.lanSharing)));

  const supportItem: NavItem = { name: 'support', label: msg('tickets.nav'), icon: LifeBuoy };

  const settingsItem: NavItem = { name: 'settings', label: msg('ui.settingsNav'), icon: Settings };

  const showcaseItem: NavItem = { name: 'showcase', label: SHOWCASE_LABEL, icon: SwatchBook };

  const isActive = (name: RouteName) =>
    $route.name === name ||
    (name === 'library' && $route.name === 'game') ||
    (name === 'friends' && $route.name === 'user');

  const activeItem = () => sidebar?.querySelector<HTMLElement>('.nav-item.active') ?? null;

  // One plate in the island for the nav and the bottom block alike: it measures nav items through the
  // nav's scroll (motion/plate.ts measure) and follows that scroll.
  $effect(() => {
    if (!plateEl || !nav) return;
    const current = new Plate(plateEl);
    current.follow(nav, activeItem);
    plate = current;
    return () => {
      current.destroy();
      plate = undefined;
    };
  });

  // Every part whose size can move the active item, again when the nav's groups change.
  $effect(() => {
    void blocks;
    if (sidebar) plate?.observe(partsThatMove(sidebar), activeItem);
  });

  // In a short window the nav's ends fade, and its scroll-padding-block is the fade: the active item is
  // brought clear of both, not merely inside the view.
  function reveal(active: HTMLElement | null) {
    if (!nav || active?.offsetParent !== nav) return;
    const style = getComputedStyle(nav);
    const top = parseFloat(style.scrollPaddingTop) || 0;
    const bottom = parseFloat(style.scrollPaddingBottom) || 0;
    const to = scrollToShow(active.offsetTop - top, active.offsetHeight + top + bottom, nav.scrollTop, nav.clientHeight);
    if (to !== nav.scrollTop) nav.scrollTop = Math.max(0, to);
  }

  $effect(() => {
    void $route.name;
    void $settings?.lanSharing;
    void $themeLayout;
    // After the active class lands in the DOM.
    queueMicrotask(() => {
      const active = activeItem();
      reveal(active);
      plate?.to(active);
    });
  });

  // The OS may hide the scrollbar and the crop can fall in a gap between groups.
  // Keep these hints outside the scroller so they never change its measurements.
  let moreAbove = $state(false);
  let moreBelow = $state(false);

  function updateHints() {
    if (!nav) return;
    moreAbove = nav.scrollTop > 1;
    moreBelow = nav.scrollHeight - nav.clientHeight - nav.scrollTop > 1;
  }

  // A shorter window shrinks the nav's view under the active item. Only a shorter one: a taller nav or a
  // change of width (rail and full) leaves a nav the player scrolled by hand where it is.
  $effect(() => {
    void blocks;
    if (!nav || typeof ResizeObserver !== 'function') return;
    const view = nav;
    let seen = view.clientHeight;
    const ro = new ResizeObserver(() => {
      const height = view.clientHeight;
      if (height < seen) reveal(activeItem());
      seen = height;
      updateHints();
    });
    ro.observe(view);
    for (const group of view.children) ro.observe(group);
    return () => ro.disconnect();
  });
</script>

{#snippet navButton(item: NavItem)}
  <Tooltip text={rail ? item.label : ''} placement={$themeLayout.side === 'right' ? 'left' : 'right'} describe={false}>
    <button
      class="nav-item"
      data-part="sidebar-item"
      data-id={item.name}
      class:active={isActive(item.name)}
      aria-current={isActive(item.name) ? 'page' : undefined}
      onclick={() => navigate(item.name)}
    >
      <item.icon size="2rem" strokeWidth={1.8} />
      <span class="nav-label">{item.label}</span>
      {#if item.name === 'friends' && $incomingCount > 0}
        <span class="count"><CountBadge count={$incomingCount} label={msg('social.requestsCount', { count: $incomingCount })} /></span>
      {:else if item.name === 'support' && $unreadReplies > 0}
        <span class="count"><CountBadge count={$unreadReplies} label={msg('tickets.unreadCount', { count: $unreadReplies })} /></span>
      {/if}
    </button>
  </Tooltip>
{/snippet}

<aside class="sidebar" class:rail={mode === 'rail'} class:full={mode === 'full'} class:right={$themeLayout.side === 'right'} data-part="sidebar" bind:this={sidebar}>
  <span class="plate" bind:this={plateEl} aria-hidden="true"></span>
  <div class="logo">
    <Tooltip text={toggleLabel} placement={$themeLayout.side === 'right' ? 'left' : 'right'} describe={false}>
      <button type="button" class="brand" aria-label={toggleLabel} aria-expanded={!rail}
        {@attach refuseRepeat} onclick={() => mode = rail ? 'full' : 'rail'}>
        <LogoMark />
        <span class="wordmark" bind:this={wordmark}>Typhon</span>
      </button>
    </Tooltip>
    <BetaBadge />
  </div>

  {#if moreAbove}
    <span class="scroll-hint" data-end="top" aria-hidden="true"><ChevronUp size="1.6rem" /></span>
  {/if}
  <nav data-part="sidebar-nav" bind:this={nav} onscroll={updateHints}>
    {#each blocks as block (block.kind === 'group' ? block.ids[0] : block.key)}
      {#if block.kind === 'group'}
        <div class="group">
          {#each block.ids as id (id)}
            {@render navButton(navItems[id])}
          {/each}
        </div>
      {:else}
        <div class="separator" data-part="sidebar-separator"></div>
      {/if}
    {/each}
  </nav>
  {#if moreBelow}
    <span class="scroll-hint" data-end="bottom" aria-hidden="true"><ChevronDown size="1.6rem" /></span>
  {/if}

  <div class="bottom" data-part="sidebar-bottom">
    {#if SHOWCASE}
      {@render navButton(showcaseItem)}
    {/if}
    {#if !$themeLayout.supportHidden}
      {@render navButton(supportItem)}
    {/if}
    {@render navButton(settingsItem)}
  </div>

  <div class="activity-zone" data-part="sidebar-activity">
    <ActivityWidget away={() => sidebar?.querySelector<HTMLElement>('.bottom .nav-item[data-id="settings"]')} />
  </div>

  <SidebarStatus />
</aside>

<style>
  .sidebar {
    container: sidebar / inline-size;
    position: relative;
    display: flex;
    flex-direction: column;
    width: var(--sidebar-w);
    flex-shrink: 0;
    height: calc(100% - 2 * var(--island-gap));
    margin: var(--island-gap) 0 var(--island-gap) var(--island-gap);
    padding: 1.8rem 1.2rem 1.2rem;
    background: var(--island-fill);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-xl);
  }

  .sidebar.rail .nav-label,
  .sidebar.rail .wordmark {
    opacity: 0;
  }

  .sidebar.right {
    margin: var(--island-gap) var(--island-gap) var(--island-gap) 0;
  }

  .logo {
    display: flex;
    flex: none;
    align-items: center;
    gap: var(--space-2);
    padding: 0.2rem var(--space-1) 0;
    margin-bottom: var(--space-8);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    border-radius: var(--radius-md);
    transition: background var(--motion-fast) var(--ease-out);
  }

  .brand:hover {
    background: var(--hover);
  }

  .wordmark {
    font-family: var(--font-wordmark);
    font-size: var(--font-lg);
    font-weight: 500;
    letter-spacing: 0.2em;
    text-transform: uppercase;
    color: var(--text);
  }

  /* The one part that gives way in a short window. The gutter is always there (scroll, not auto), so a
     scrollbar appearing moves nothing; it sits in the island's right padding. */
  nav {
    position: relative;
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 0;
    margin-right: -0.6rem;
    overflow-x: hidden;
    overflow-y: scroll;
  }

  nav::-webkit-scrollbar {
    width: 0.6rem;
  }

  nav::-webkit-scrollbar-thumb {
    border-width: 0.1rem;
  }

  .scroll-hint {
    position: relative;
    top: 0.4rem;
    display: grid;
    place-content: center;
    flex: none;
    height: 0;
    color: var(--text-2);
    pointer-events: none;
  }

  .scroll-hint[data-end="top"] {
    /* The logo's 32px margin has 16px left above the nav's top fade. */
    top: calc(-1 * var(--space-6));
  }

  .group {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .separator {
    border-top: 1px solid var(--border);
  }

  /* Positioned after the plate (the aside's first child), so items paint over it without a z-index. */
  .nav-item {
    position: relative;
    display: flex;
    align-items: center;
    gap: 1.2rem;
    height: 4rem;
    padding: 0 1rem;
    border-radius: var(--radius-md);
    font-size: var(--font-lg);
    letter-spacing: var(--tracking-heading);
    font-weight: 500;
    color: var(--text-2);
    transition:
      background var(--motion-fast) var(--ease-out),
      color var(--motion-fast) var(--ease-out);
  }

  .nav-item :global(svg) {
    flex-shrink: 0;
    color: var(--text-3);
    transition: color var(--motion-fast) var(--ease-out);
  }

  .nav-item:hover {
    background: var(--hover);
    color: var(--text);
  }

  /* Inset: the nav scrolls and would clip an outer ring. */
  .nav-item:focus-visible {
    outline-offset: -2px;
  }

  .nav-item:hover :global(svg) {
    color: var(--text-2);
  }

  .nav-item.active {
    color: var(--text);
    font-weight: 600;
  }

  .nav-item.active:hover {
    background: transparent;
  }

  .nav-item.active :global(svg) {
    color: var(--text);
  }

  .plate {
    position: absolute;
    left: 0;
    top: 0;
    transform-origin: 0 0;
    pointer-events: none;
    border-radius: var(--radius-md);
    background: var(--hover-strong);
    transition: opacity var(--motion-fast) var(--ease-out);
  }

  .plate::before {
    content: '';
    position: absolute;
    left: 0.4rem;
    top: 1.1rem;
    bottom: 1.1rem;
    width: 0.3rem;
    border-radius: var(--cut);
    background: var(--text);
  }

  .nav-label,
  .wordmark {
    transition: opacity var(--motion-fast) var(--ease-out);
  }

  .nav-label {
    white-space: nowrap;
  }

  .count {
    display: flex;
    margin-left: auto;
  }

  .bottom {
    flex: none;
    margin-top: var(--space-3);
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  /* Always there at its own height (shell.css), empty or not: Settings above and the status line below
     stay put whatever goes on. */
  .activity-zone {
    display: flex;
    flex: none;
    flex-direction: column;
    justify-content: flex-end;
    height: var(--activity-zone-h);
  }

  /* Keep the automatic step until the player chooses a width with the logo. */
  @container window (width <= 114rem) {
    .sidebar {
      width: var(--sidebar-rail-w);
    }
  }

  .sidebar.full {
    width: var(--sidebar-w);
  }

  .sidebar.rail {
    width: var(--sidebar-rail-w);
  }

  .sidebar.rail,
  .sidebar.full {
    overflow: clip;
    transition: width var(--motion-fast) var(--ease-out);
  }

  /* Keep the icon column still while the labels give way. */
  .sidebar .nav-item {
    min-width: 0;
    overflow: clip;
    justify-content: flex-start;
    padding-inline-start: calc((var(--sidebar-rail-w) - 2.4rem - 2px - 2rem) / 2);
  }

  @container sidebar (width < 10rem) {
    .logo {
      flex-direction: column;
      align-items: flex-start;
      gap: 0.4rem;
    }

    .wordmark {
      display: none;
    }

    /* Out of sight, still the item's name: hidden as the shared .sr-only hides text (a class cannot
       be given by a media query), on one line so a multi-word label is read as one. */
    .nav-label {
      position: absolute;
      width: 1px;
      height: 1px;
      margin: -1px;
      padding: 0;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
      border: 0;
    }

    nav {
      align-self: stretch;
    }

    .bottom,
    .activity-zone {
      width: 100%;
    }

    .nav-item {
      justify-content: center;
      padding: 0;
      width: 100%;
    }

    .count {
      position: absolute;
      top: 0.2rem;
      right: 0.2rem;
      margin-left: 0;
    }
  }

  /* Under 75rem of window height (750 px at the default scale) the default list no longer fits the
     island and the nav scrolls (shellFloor.test.ts): its ends fade where items go on. The top fade lies over the brand's margin,
     the padding keeping the first item where it was, and the last item scrolls clear of the bottom one,
     so at either end nothing is dimmed. */
  @container window (height < 75rem) {
    nav {
      --nav-fade: var(--space-4);
      margin-top: calc(-1 * var(--nav-fade));
      padding-top: var(--nav-fade);
      padding-bottom: var(--nav-fade);
      scroll-padding-block: var(--nav-fade);
      -webkit-mask-image: linear-gradient(180deg, transparent 0, var(--mask-some) calc(var(--nav-fade) * 0.34), var(--mask-most) calc(var(--nav-fade) * 0.7), var(--mask-solid) var(--nav-fade), var(--mask-solid) calc(100% - var(--nav-fade)), var(--mask-most) calc(100% - var(--nav-fade) * 0.7), var(--mask-some) calc(100% - var(--nav-fade) * 0.34), transparent 100%);
      mask-image: linear-gradient(180deg, transparent 0, var(--mask-some) calc(var(--nav-fade) * 0.34), var(--mask-most) calc(var(--nav-fade) * 0.7), var(--mask-solid) var(--nav-fade), var(--mask-solid) calc(100% - var(--nav-fade)), var(--mask-most) calc(100% - var(--nav-fade) * 0.7), var(--mask-some) calc(100% - var(--nav-fade) * 0.34), transparent 100%);
    }
  }
</style>
