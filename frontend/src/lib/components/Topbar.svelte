<script lang="ts">
  import { ChevronLeft, ChevronRight, Gamepad2, Users } from '@lucide/svelte';
  import { canGoBack, canGoForward, goBack, goForward, navigate, route } from '../stores/router';
  import { incomingCount } from '../stores/social';
  import { toast } from '../stores/toasts';
  import { runWindowAction } from '../stores/window';
  import { msg } from '../i18n';
  import { enterBigPicture } from '../bigpicture/mode';
  import { themeLayout } from '../stores/layout';
  import { activeTheme } from '../stores/theme';
  import { stagePicture } from '../stores/stage';
  import { refuseRepeat } from './refuse';
  import AccountMenu from './AccountMenu.svelte';
  import IconButton from './IconButton.svelte';
  import NotificationsPanel from './NotificationsPanel.svelte';
  import TopbarSearch from './TopbarSearch.svelte';

  const shortcuts = [
    { name: 'library', label: 'ui.library' },
    { name: 'catalog', label: 'ui.allGames' },
    { name: 'downloads', label: 'ui.downloadsNav' },
  ] as const;
  const visible = $derived(shortcuts.filter(({ name }) =>
    $themeLayout.entries.some(entry => entry.kind === 'item' && entry.id === name)));
  // Keep the theme editor's explicit action order. Otherwise Friends already has a badge in the sidebar.
  const custom = $derived($activeTheme?.builtIn === false || Boolean($activeTheme?.layout?.topbar?.order?.length));
  const friendsInSidebar = $derived($themeLayout.entries.some(entry => entry.kind === 'item' && entry.id === 'friends'));
  const actions = $derived($themeLayout.actions.filter(id => custom || id === 'notifications' || (id === 'friends' && !friendsInSidebar)));

  let enteringBigPicture = $state(false);

  async function openBigPicture() {
    if (enteringBigPicture) return;
    enteringBigPicture = true;
    try { await enterBigPicture(); }
    catch { toast(msg('bp.enterError'), 'danger'); }
    finally { enteringBigPicture = false; }
  }

  // Окно без рамки, поэтому поведение нативного заголовка приходится повторять вручную.
  function onTitlebarDoubleClick(event: MouseEvent) {
    const target = event.target as HTMLElement | null;
    if (target?.closest('.no-drag')) return;
    runWindowAction('toggleMaximise');
  }
</script>

{#snippet bigPicture()}
  <div class="icon-slot" data-part="topbar-action" data-id="bigpicture">
    <IconButton label={msg('bp.enter')} busy={enteringBigPicture} onclick={openBigPicture}>
      <Gamepad2 size="1.9rem" strokeWidth={1.8} />
    </IconButton>
  </div>
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions (a pointer convenience of the frameless window's caption: double-click toggles maximise; the window buttons are the controls) -->
<header
  class="topbar"
  class:staged={Boolean($stagePicture?.src)}
  class:centered={$themeLayout.search === 'center'}
  class:left-search={custom && $themeLayout.search === 'left'}
  data-part="topbar"
  style="--wails-draggable: drag"
  ondblclick={onTitlebarDoubleClick}
>
  <div class="start">
    {#if visible.length}
      <nav class="no-drag shortcuts" aria-label={msg('ui.quickNavigation')}>
        {#each visible as item (item.name)}
          {@const current = $route.name === item.name || (item.name === 'library' && $route.name === 'game')}
          <button type="button" class="shortcut" aria-current={current ? 'page' : undefined}
            {@attach refuseRepeat} onclick={() => navigate(item.name)}>
            {msg(item.label)}
          </button>
        {/each}
      </nav>
    {/if}
    <div class="no-drag history" data-part="topbar-history">
      <!-- They stay focusable with nowhere to go: pressed on the way to the first or the last page, the
           button turns unavailable while it has focus, and a disabled one would drop it to the page. -->
      <IconButton label={msg('common.back')} disabled={!$canGoBack} reason={$canGoBack ? '' : msg('ui.backNowhere')} onclick={goBack}>
        <ChevronLeft size="1.8rem" strokeWidth={1.8} />
      </IconButton>
      <IconButton label={msg('ui.forward')} disabled={!$canGoForward} reason={$canGoForward ? '' : msg('ui.forwardNowhere')} onclick={goForward}>
        <ChevronRight size="1.8rem" strokeWidth={1.8} />
      </IconButton>
      {#if !custom && $themeLayout.actions.includes('bigpicture')}
        {@render bigPicture()}
      {/if}
    </div>
  </div>

  <TopbarSearch />

  <div class="no-drag right">
    <div class="actions" data-part="topbar-actions">
      {#each actions as id (id)}
        {#if id === 'bigpicture'}
          {@render bigPicture()}
        {:else if id === 'notifications'}
          <div class="icon-slot" data-part="topbar-action" data-id="notifications">
            <NotificationsPanel />
          </div>
        {:else if id === 'friends'}
          <div class="icon-slot" data-part="topbar-action" data-id="friends">
            <IconButton
              label={msg('ui.friends')}
              count={$incomingCount}
              countLabel={msg('ui.friendsIncoming', { count: $incomingCount })}
              onclick={() => navigate('friends')}
            >
              <Users size="1.8rem" strokeWidth={1.8} />
            </IconButton>
          </div>
        {/if}
      {/each}
    </div>
    <AccountMenu />
  </div>
</header>

<style>
  .topbar {
    container: topbar / inline-size;
    position: relative;
    display: flex;
    align-items: center;
    gap: var(--space-3);
    height: var(--topbar-h);
    padding: 0 var(--page-x);
    flex-shrink: 0;
  }

  .no-drag {
    --wails-draggable: no-drag;
  }

  :is(.start, .history, .right, .actions, .shortcuts) {
    display: flex;
    flex: none;
    align-items: center;
  }

  .start {
    gap: var(--space-6);
    margin-right: auto;
  }

  .left-search .start {
    margin-right: 0;
  }

  .left-search .right {
    margin-left: auto;
  }

  .history {
    gap: 0;
  }

  /* The glass extends outside the controls without shrinking the search. Give the shortcuts
     the same contrast protection while a game's sharp artwork sits under the header. */
  :is(.history, .right, .staged .shortcuts) {
    position: relative;
    isolation: isolate;
  }

  :is(.history, .right, .staged .shortcuts)::before {
    content: '';
    position: absolute;
    inset: -0.3rem;
    z-index: var(--z-backdrop);
    pointer-events: none;
    background: var(--island-fill);
    background-image: linear-gradient(165deg, var(--hover), transparent);
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
  }

  .staged .shortcuts::before {
    inset: calc(-1 * var(--space-4)) calc(-1 * var(--space-6));
    background: var(--scrim-copy);
    border: none;
    mask-image:
      linear-gradient(90deg, transparent, var(--mask-solid) var(--space-6), var(--mask-solid) calc(100% - var(--space-6)), transparent),
      linear-gradient(180deg, transparent, var(--mask-solid) 32%, var(--mask-solid) 68%, transparent);
    mask-composite: intersect;
  }

  .shortcuts {
    gap: var(--space-8);
  }

  .shortcuts button {
    position: relative;
    height: var(--control-lg);
    font-size: var(--font-lg);
    font-weight: 500;
    letter-spacing: var(--tracking-heading);
    white-space: nowrap;
    color: var(--text-2);
    transition: color var(--motion-fast) var(--ease-out);
  }

  .shortcuts button:hover,
  .shortcuts button[aria-current] {
    color: var(--text);
  }

  .shortcuts button::after {
    content: '';
    position: absolute;
    inset: auto 0 0;
    height: 0.3rem;
    border-radius: var(--radius-bar);
    background: currentColor;
    transform: scaleX(0);
    transition: transform var(--motion-fast) var(--ease-out);
  }

  .shortcuts button[aria-current]::after {
    transform: scaleX(1);
  }

  .actions {
    gap: var(--space-1);
  }

  .right {
    gap: var(--space-2);
  }

  .icon-slot {
    position: relative;
  }

  /* Symmetric columns where there is room, otherwise centre between the controls. */
  .topbar.centered {
    display: grid;
    grid-template-columns: 1fr minmax(var(--topbar-search-min), var(--topbar-search-max)) 1fr;
  }

  .centered .right {
    justify-self: end;
  }

  @container topbar (width < 90rem) {
    :is(.history, .right)::before {
      inset: 0;
    }

    .start,
    .shortcuts {
      gap: var(--space-2);
    }

    .shortcuts button {
      font-size: var(--font-md);
    }

    .right,
    .actions {
      gap: 0;
    }
  }

  @container page (width < 84rem) {
    .topbar {
      gap: var(--space-1);
    }
  }
</style>
