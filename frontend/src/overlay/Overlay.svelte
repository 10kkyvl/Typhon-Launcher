<script lang="ts">
  import * as AppEvents from '../../bindings/events';
  import { Globe, Trophy, X } from '@lucide/svelte';
  import { onMount } from 'svelte';
  import IconButton from '../lib/components/IconButton.svelte';
  import Tabs from '../lib/components/Tabs.svelte';
  import { tabPanel } from '../lib/components/tabs';
  import { msg } from '../lib/i18n';
  import { pinnedSizesStyle } from '../lib/theme/pinnedSizes';
  import type { ChatPeer } from '../lib/services/messaging';
  import { unlockMessage } from '../lib/services/achievements';
  import { DEFAULT_OVERLAY_HOTKEY, hideOverlay, onOverlayEvent, onOverlayStatus } from '../lib/services/overlay';
  import { initAchievements, lastUnlock } from '../lib/stores/achievements';
  import { initMessaging, openChat, unreadCount } from '../lib/stores/messaging';
  import { settings } from '../lib/stores/settings';
  import { needsSocialConsent } from '../lib/stores/social';
  import { currentUser } from '../lib/stores/user';
  import { listenFriends, overlayAccount, refreshOverlay } from './data';
  import OverlayBrowser from './OverlayBrowser.svelte';
  import OverlayChat from './OverlayChat.svelte';
  import OverlayFriends from './OverlayFriends.svelte';
  import OverlayGame from './OverlayGame.svelte';
  import OverlayMusic from './OverlayMusic.svelte';

  let { settingsFailed = false }: { settingsFailed?: boolean } = $props();

  const uid = $props.id();

  let tab = $state('chat');
  let shown = $state(true);
  let focusTick = $state(0);
  let hideFailed = $state(false);
  let browser = $state(false);
  let browserPane = $state<ReturnType<typeof OverlayBrowser>>();
  let globe: HTMLButtonElement | undefined;
  let statusHotkey = $state('');
  let unlockToast = $state('');
  let unlockTimer: ReturnType<typeof setTimeout> | undefined;
  let panel = $state<HTMLElement | undefined>(undefined);
  let root = $state<HTMLElement | undefined>(undefined);

  const hotkey = $derived(statusHotkey || $settings?.overlayHotkey || DEFAULT_OVERLAY_HOTKEY);
  const tabs = $derived([
    { id: 'chat', label: msg('overlay.tabChat'), count: $unreadCount > 0 ? $unreadCount : undefined },
    { id: 'friends', label: msg('overlay.tabFriends') },
  ]);

  async function hide(): Promise<void> {
    try {
      await hideOverlay();
      hideFailed = false;
    } catch (err) {
      console.error('hide overlay', err);
      hideFailed = true;
    }
  }

  function toggleBrowser(event: MouseEvent) {
    globe = event.currentTarget as HTMLButtonElement;
    if (browser) void browserPane?.close();
    else browser = true;
  }

  function browserClosed() {
    browser = false;
    // A slow close must not take focus back from the chat.
    if (!panel?.contains(document.activeElement)) globe?.focus();
  }

  function onKeydown(event: KeyboardEvent): void {
    if (event.key !== 'Escape') return;
    event.preventDefault();
    void hide();
  }

  function onFocus(): void {
    if (!root?.contains(document.activeElement)) panel?.focus();
  }

  function chatWith(peer: ChatPeer): void {
    openChat(peer);
    tab = 'chat';
  }

  function showUnlock(text: string): void {
    unlockToast = text;
    clearTimeout(unlockTimer);
    unlockTimer = setTimeout(() => (unlockToast = ''), 5000);
  }

  onMount(() => {
    initMessaging({ passive: true });
    const offs = [
      initAchievements({ notify: false }),
      lastUnlock.subscribe((event) => {
        if (event) showUnlock(unlockMessage(event));
      }),
      () => clearTimeout(unlockTimer),
      onOverlayEvent(AppEvents.OverlayShown, () => {
        shown = true;
        hideFailed = false;
        focusTick += 1;
        panel?.focus();
        void refreshOverlay();
      }),
      onOverlayEvent(AppEvents.OverlayHidden, () => {
        shown = false;
      }),
      onOverlayStatus((status) => {
        statusHotkey = status.hotkey;
      }),
      listenFriends(),
    ];
    panel?.focus();
    void refreshOverlay();
    return () => offs.forEach((off) => off());
  });
</script>

<svelte:window onkeydown={onKeydown} onfocus={onFocus} />

<div class="overlay" style={pinnedSizesStyle} data-controls="1x" bind:this={root}>
  <button class="backdrop" type="button" tabindex="-1" aria-label={msg('common.close')} onclick={hide}></button>
  {#if browser}
    <OverlayBrowser bind:this={browserPane} {shown} onclose={browserClosed} />
  {/if}
  <aside class="panel" bind:this={panel} tabindex="-1" aria-label={msg('overlay.panelLabel')}>
    <header class="head">
      <div class="brand">
        <strong>Typhon</strong>
        <span>{msg('overlay.hint', { key: hotkey })}</span>
      </div>
      <div class="actions">
        <IconButton tooltip={false} label={msg('overlay.browserOpen')} lit={browser} aria-expanded={browser} onclick={toggleBrowser}>
          <Globe size="1.98rem" strokeWidth={1.8} />
        </IconButton>
        <IconButton tooltip={false} label={msg('common.close')} onclick={hide}><X size="1.98rem" strokeWidth={1.8} /></IconButton>
      </div>
    </header>

    <OverlayGame active={shown} />

    <OverlayMusic active={shown} />

    {#if hideFailed}
      <div class="banner">{msg('overlay.hideError')}</div>
    {/if}
    {#if settingsFailed}
      <div class="banner">{msg('state.settingsNotLoaded')}</div>
    {/if}
    {#if $overlayAccount === 'error'}
      <div class="banner">
        {msg('overlay.accountError')}
        <button type="button" onclick={() => refreshOverlay()}>{msg('common.retry')}</button>
      </div>
    {/if}

    {#if !$currentUser}
      {#if $overlayAccount === 'loading'}
        <div class="state">{msg('common.loading')}</div>
      {:else if $overlayAccount === 'signedOut'}
        <div class="state">{msg('overlay.signIn')}</div>
      {/if}
    {:else if $needsSocialConsent}
      <div class="state">{msg('overlay.consentNeeded')}</div>
    {:else}
      <div class="tabs">
        <Tabs {tabs} idPrefix={uid} label={msg('overlay.panelLabel')} bind:value={tab} />
      </div>
      <div class="pane" class:off={tab !== 'chat'} {...tabPanel(uid, 'chat')}>
        <OverlayChat active={shown && tab === 'chat'} {focusTick} />
      </div>
      <div class="pane" class:off={tab !== 'friends'} {...tabPanel(uid, 'friends')}>
        <OverlayFriends onchat={chatWith} />
      </div>
    {/if}
  </aside>
  {#if unlockToast}
    <div class="unlock" role="status" aria-label={msg('overlay.achievementLabel')}>
      <Trophy size="1.98rem" strokeWidth={1.8} />
      <span>{unlockToast}</span>
    </div>
  {/if}
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    background: color-mix(in srgb, var(--bg) 55%, transparent);
    font-size: var(--font-md);
  }

  .backdrop {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    background: transparent;
    cursor: default;
  }

  .panel {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    display: flex;
    flex-direction: column;
    width: min(44rem, 100vw);
    background: var(--surface);
    border-left: 1px solid var(--border-strong);
    box-shadow: var(--shadow-pop);
    outline: none;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-4) var(--space-4) var(--space-3);
  }

  .actions {
    display: flex;
    gap: var(--space-1);
  }

  .brand {
    display: flex;
    flex-direction: column;
    min-width: 0;
    gap: 0.22rem;
  }

  .brand strong {
    font-size: var(--font-lg);
    font-weight: 600;
  }

  .brand span {
    color: var(--text-3);
    font-size: var(--font-xs);
  }

  .tabs {
    padding: 0 var(--space-4);
  }

  .pane {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }

  .pane.off {
    display: none;
  }

  .banner {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-4);
    color: var(--danger);
    font-size: var(--font-xs);
  }

  .banner button {
    color: var(--accent-text);
    font: inherit;
    text-decoration: underline;
  }

  .unlock {
    position: absolute;
    left: var(--space-6);
    bottom: var(--space-6);
    display: flex;
    align-items: center;
    gap: var(--space-3);
    max-width: 41.8rem;
    padding: var(--space-3) var(--space-4);
    background: var(--surface-4);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-pop);
    color: var(--text);
    font-size: var(--font-sm);
    pointer-events: none;
    animation: unlock-in var(--dur-panel) var(--ease);
  }

  .unlock :global(svg) {
    flex-shrink: 0;
    color: var(--success);
  }

  @keyframes unlock-in {
    from {
      opacity: 0;
      transform: translateY(0.66rem);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .state {
    display: grid;
    flex: 1;
    place-items: center;
    padding: var(--space-5);
    color: var(--text-3);
    font-size: var(--font-sm);
    text-align: center;
  }
</style>
