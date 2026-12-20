<script lang="ts">
  import { ChevronLeft, ChevronRight, Gamepad2, Users } from '@lucide/svelte';
  import { canGoBack, canGoForward, goBack, goForward, navigate } from '../stores/router';
  import { incomingCount } from '../stores/social';
  import { toast } from '../stores/toasts';
  import { runWindowAction } from '../stores/window';
  import { msg } from '../i18n';
  import { enterBigPicture } from '../bigpicture/mode';
  import { themeLayout } from '../stores/layout';
  import { activeTheme } from '../stores/theme';
  import AccountMenu from './AccountMenu.svelte';
  import IconButton from './IconButton.svelte';
  import NotificationsPanel from './NotificationsPanel.svelte';
  import TopbarSearch from './TopbarSearch.svelte';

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
  class:centered={$themeLayout.search === 'center'}
  class:left-search={custom && $themeLayout.search === 'left'}
  data-part="topbar"
  style="--wails-draggable: drag"
  ondblclick={onTitlebarDoubleClick}
>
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

  :is(.history, .right, .actions) {
    display: flex;
    flex: none;
    align-items: center;
  }

  .history {
    gap: 0;
    margin-right: auto;
  }

  .left-search .history {
    margin-right: 0;
  }

  .left-search .right {
    margin-left: auto;
  }

  :is(.history, .right) {
    position: relative;
    isolation: isolate;
  }

  :is(.history, .right)::before {
    content: '';
    position: absolute;
    inset: -0.3rem;
    z-index: var(--z-backdrop);
    pointer-events: none;
    background: var(--island-fill);
    border: 1px solid var(--border);
    border-radius: var(--radius-control);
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

  .topbar.centered {
    display: grid;
    grid-template-columns: 1fr minmax(var(--topbar-search-min), var(--topbar-search-max)) 1fr;
  }

  .centered .right {
    justify-self: end;
  }
</style>
