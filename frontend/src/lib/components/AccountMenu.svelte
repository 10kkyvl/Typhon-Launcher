<script lang="ts">
  import { navigate, route } from '../stores/router';
  import { accountErrorText } from '../services/accountMessages';
  import type { PresenceStatus } from '../services/online';
  import { libraryGames, runningGames } from '../stores/library';
  import { autoAway, presenceStatus, shownPresence, updatePresenceStatus } from '../stores/presence';
  import { authState, currentUser, isOffline, signOut } from '../stores/user';
  import { ownFrame } from '../profile/frameSources';
  import { toast } from '../stores/toasts';
  import { msg } from '../i18n';
  import Tooltip from './Tooltip.svelte';
  import { signOutPrompt, type ConfirmPrompt } from '../confirm/prompts';
  import Avatar from './Avatar.svelte';
  import ConfirmModal from './ConfirmModal.svelte';
  import DropdownMenu from './DropdownMenu.svelte';
  import { accountMenuItems, chipPresence } from './accountMenu';
  import { signInFromGuest } from './sidebarStatus';

  let pending = $state<{ prompt: ConfirmPrompt; run: () => Promise<void> } | null>(null);

  const isGuest = $derived($authState === 'guest');

  const avatarName = $derived($currentUser ? $currentUser.displayName || $currentUser.username : isGuest ? msg('ui.guest') : '');

  const profileMenu = $derived(accountMenuItems(isGuest, $presenceStatus));

  const presence = $derived(
    chipPresence($currentUser ? 'user' : isGuest ? 'guest' : 'none', $shownPresence, $runningGames, $libraryGames),
  );

  // What the chip's status line does not say: the status went away by itself, the profile is a cached copy.
  const chipHint = $derived(
    [$currentUser && $autoAway ? msg('ui.presenceAutoAwayHint') : '', $currentUser && $isOffline ? msg('ui.offlineProfileTooltip') : '']
      .filter(Boolean)
      .join(' '),
  );

  async function onProfileSelect(id: string) {
    if (id === 'profile') {
      navigate('profile');
      return;
    }
    if (id.startsWith('status:')) {
      try {
        await updatePresenceStatus(id.slice('status:'.length) as PresenceStatus);
      } catch (err) {
        toast(accountErrorText(err, msg('ui.statusChangeFailed')), 'danger');
      }
      return;
    }
    if (id === 'logout') {
      pending = { prompt: signOutPrompt(), run: signOutNow };
      return;
    }
    if (id !== 'login') return;
    await signInFromGuest();
  }

  async function signOutNow() {
    try {
      await signOut();
    } catch (err) {
      toast(accountErrorText(err, msg('ui.signOutFailed')), 'danger');
    }
  }
</script>

<DropdownMenu items={profileMenu} placement="down" align="right" onselect={onProfileSelect}>
  {#snippet trigger({ props })}
    <Tooltip text={[avatarName || msg('ui.notAuthorized'), presence.line, chipHint].filter(Boolean).join(' · ')} placement="bottom" describe={false}>
    <button
      {...props}
      type="button"
      class="chip"
      data-part="topbar-account"
      class:active={$route.name === 'profile'}
    >
      <span class="avatar">
        <Avatar
          size="sm"
          name={avatarName}
          src={$currentUser?.avatarUrl}
          status={presence.dot}
          {...ownFrame($currentUser)}
        />
      </span>
      <span class="chip-text sr-only">
        {#if $currentUser}
          <span class="chip-name">{$currentUser.displayName}</span>
          <span class="chip-status">{presence.line}{#if $isOffline}<span class="offline-mark">{msg('ui.offlineSuffix')}</span>{/if}</span>
        {:else if isGuest}
          <span class="chip-name">{msg('ui.guest')}</span>
          <span class="chip-status">{presence.line}</span>
        {:else}
          <span class="chip-name">{msg('ui.notAuthorized')}</span>
        {/if}
        {#if chipHint}<span>{chipHint}</span>{/if}
      </span>
    </button>
    </Tooltip>
  {/snippet}
</DropdownMenu>

{#if pending}
  <ConfirmModal prompt={pending.prompt} onconfirm={pending.run} onclose={() => (pending = null)} />
{/if}

<style>
  .chip {
    display: flex;
    align-items: center;
    justify-content: center;
    width: var(--control-md);
    height: var(--control-md);
    border-radius: var(--radius-round);
    color: var(--text-3);
    transition: background var(--dur) var(--ease);
  }

  .chip:hover,
  .chip.active,
  .chip[aria-expanded='true'] {
    background: var(--hover-strong);
  }

  .avatar {
    display: block;
    flex-shrink: 0;
    --avatar-ring: var(--bg-sidebar);
  }
</style>
