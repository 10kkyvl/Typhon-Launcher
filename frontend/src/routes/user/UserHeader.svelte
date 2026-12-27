<script lang="ts">
  import { Calendar, EllipsisVertical, Gamepad2 } from '@lucide/svelte';
  import ProfileName from '../../lib/components/profile/ProfileName.svelte';
  import Avatar from '../../lib/components/Avatar.svelte';
  import { publicFrame } from '../../lib/profile/frameSources';
  import Button from '../../lib/components/Button.svelte';
  import DropdownMenu from '../../lib/components/DropdownMenu.svelte';
  import type { MenuItem } from '../../lib/components/menu';
  import IconButton from '../../lib/components/IconButton.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import StyledName from '../../lib/components/StyledName.svelte';
  import { appearanceOf } from '../../lib/profile/appearance';
  import type { PublicProfile } from '../../lib/services/social';
  import { presenceDot } from '../../lib/social/presence';
  import { memberSince, relationLabel } from '../../lib/social/view';
  import { msg } from '../../lib/i18n';
  import UserStats from './UserStats.svelte';

  let {
    profile,
    busy,
    offline = false,
    onaction,
    onmessage,
  }: {
    profile: PublicProfile;
    /** The action that is running: its control is busy and the others wait. */
    busy: string;
    /** The launcher is offline: the actions that need the server (Write too: the chat does) say so and wait. */
    offline?: boolean;
    onaction: (id: string) => void;
    onmessage?: () => void;
  } = $props();

  const name = $derived(profile.displayName || profile.username);
  const look = $derived(appearanceOf(profile.appearance));
  const since = $derived(memberSince(profile.createdAt));
  const presence = $derived(presenceDot(profile.presence));
  const playing = $derived(presence !== 'offline' && profile.presence?.gameId != null);
  const playingLine = $derived(
    playing ? (profile.presence?.gameTitle ? msg('social.playingIn', { name: profile.presence.gameTitle }) : msg('social.playing')) : '',
  );
  const pending = $derived(profile.relation === 'none' || profile.relation === 'outgoing' || profile.relation === 'incoming');

  // The control that stands for the relation, where focus lands when an action changes the set of
  // buttons: a sent request → Cancel request, an accepted one → Write (else the friend menu), a declined
  // or cancelled request and an unfriend → Add; an incoming request → Accept.
  const standsFor = $derived.by(() => {
    if (profile.relation === 'none') return 'add';
    if (profile.relation === 'outgoing') return 'cancel';
    if (profile.relation === 'incoming') return 'accept';
    if (profile.relation === 'friend') return onmessage ? 'write' : 'menu';
    return '';
  });
  const anchor = (control: string) => (standsFor === control ? '' : undefined);
  const waits = (action: string) => offline || (!!busy && busy !== action);
  // '' while online, so a control whose reason comes and goes stays one element and keeps focus.
  const held = $derived(offline ? msg('social.userActionsNeedConnection') : '');
  // A menu button can hold focus while another control's action runs (a pointer press in WebKit does
  // not move it), so it is held with a reason rather than disabled, which would drop focus to the page.
  const menuHeld = $derived(held || (busy ? msg('social.userActionRunning') : ''));

  const friendMenu: MenuItem[] = [
    { id: 'unfriend', label: msg('social.unfriendLabel'), danger: true },
    { id: 'block', label: msg('social.blockLabel'), danger: true },
  ];

  const blockMenu: MenuItem[] = [{ id: 'block', label: msg('social.blockLabel'), danger: true }];
</script>

<section class="user-header">
  <div class="header-surface">
    <div class="head">
      <Avatar size="lg" name={name} src={profile.avatarUrl} status={presence} {...publicFrame(profile)} />

      <div class="identity">
        <ProfileName badges={profile.badgeDetails}>
          <h2 class="display-name"><StyledName {name} styleName={look.nameStyle} nameColor={look.nameColor} /></h2>
        </ProfileName>
        <span class="username">@{profile.username}</span>
        {#if profile.statusEmoji || profile.statusText}
          <p class="status">{#if profile.statusEmoji}<span class="status-emoji">{profile.statusEmoji}</span>{/if}{#if profile.statusText}<span>{profile.statusText}</span>{/if}</p>
        {/if}
        {#if profile.bio}<p class="bio">{profile.bio}</p>{/if}
        <div class="meta">
          {#if playingLine}
            <span class="meta-item now">
              <Gamepad2 size="1.5rem" strokeWidth={1.8} />
              {playingLine}
            </span>
          {/if}
          {#if since}
            <span class="meta-item">
              <Calendar size="1.5rem" strokeWidth={1.8} />
              {since}
            </span>
          {/if}
        </div>
      </div>

      <div class="right">
        <div class="head-actions">
          {#if profile.relation === 'friend'}
            <StatusBadge kind="success" label={relationLabel('friend')} />
            {#if onmessage}<Button variant="primary" disabled={offline} reason={held} data-relation-control={anchor('write')} onclick={onmessage}>{msg('social.chatWrite')}</Button>{/if}
            <DropdownMenu items={friendMenu} onselect={onaction}>
              {#snippet trigger({ props })}
                <IconButton {...props} label={msg('social.moreLabel')} disabled={!!menuHeld} reason={menuHeld} data-relation-control={anchor('menu')}>
                  <EllipsisVertical size="1.8rem" strokeWidth={1.8} />
                </IconButton>
              {/snippet}
            </DropdownMenu>
          {:else if pending}
            {#if profile.relation === 'none'}
              <Button variant="primary" busy={busy === 'add'} disabled={waits('add')} reason={held} data-relation-control={anchor('add')} onclick={() => onaction('add')}>
                {relationLabel('none')}
              </Button>
            {:else if profile.relation === 'outgoing'}
              <StatusBadge kind="neutral" label={relationLabel('outgoing')} />
              <Button once variant="ghost" busy={busy === 'cancel'} disabled={waits('cancel')} reason={held} data-relation-control={anchor('cancel')} onclick={() => onaction('cancel')}>
                {msg('social.cancelRequestButton')}
              </Button>
            {:else}
              <Button variant="primary" busy={busy === 'accept'} disabled={waits('accept')} reason={held} data-relation-control={anchor('accept')} onclick={() => onaction('accept')}>
                {relationLabel('incoming')}
              </Button>
              <Button once busy={busy === 'decline'} disabled={waits('decline')} reason={held} onclick={() => onaction('decline')}>{msg('social.declineButton')}</Button>
            {/if}
            <DropdownMenu items={blockMenu} onselect={onaction}>
              {#snippet trigger({ props })}
                <IconButton {...props} label={msg('social.moreLabel')} disabled={!!menuHeld} reason={menuHeld}>
                  <EllipsisVertical size="1.8rem" strokeWidth={1.8} />
                </IconButton>
              {/snippet}
            </DropdownMenu>
          {/if}
        </div>
        <div class="stats">
          <UserStats stats={profile.stats} />
        </div>
      </div>
    </div>
  </div>
</section>

<style>
  .header-surface {
    position: relative;
    padding-bottom: var(--space-5);
  }
  .user-header {
    container-type: inline-size;
    display: block;
    margin-bottom: var(--space-6);
  }

  .head {
    display: flex;
    align-items: flex-start;
    gap: var(--space-5);
  }

  .identity {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .display-name {
    font-size: var(--font-title);
    font-weight: 600;
    letter-spacing: var(--tracking-title);
    line-height: 1.1;
    overflow-wrap: anywhere;
  }

  .username {
    font-size: var(--font-md);
    color: var(--text-3);
  }

  .status {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
    font-size: var(--font-sm);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .bio {
    max-width: 60rem;
    margin-top: var(--space-1);
    font-size: var(--font-sm);
    line-height: 1.5;
    color: var(--text-2);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
    display: -webkit-box;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-4);
    margin-top: var(--space-1);
  }

  .meta-item {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--font-sm);
    color: var(--text-2);
  }

  .meta-item :global(svg) {
    color: var(--text-3);
    flex-shrink: 0;
  }

  .meta-item.now {
    min-width: 0;
    padding: var(--space-1) var(--space-3);
    border-radius: var(--radius-xl);
    background: var(--accent-subtle);
    color: var(--accent-text);
    font-weight: 500;
  }

  .meta-item.now :global(svg) {
    color: inherit;
  }

  .identity,
  .right {
    animation: rise-in var(--dur-panel) var(--ease) backwards;
  }

  .right {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: var(--space-4);
    flex-shrink: 0;
  }

  .head-actions {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-shrink: 0;
  }

  @container (max-width: 900px) {
    .head {
      flex-wrap: wrap;
    }

    .right {
      align-items: flex-start;
      width: 100%;
    }
  }
</style>
