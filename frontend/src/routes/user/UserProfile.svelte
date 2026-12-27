<script lang="ts">
  import { onDestroy } from 'svelte';
  import { get } from 'svelte/store';
  import Page from '../../lib/components/Page.svelte';
  import { Ban, Lock, LogIn, UserRound, Users } from '@lucide/svelte';
  import ProfileCanvas from '../../lib/components/ProfileCanvas.svelte';
  import ProfileCover from '../../lib/components/ProfileCover.svelte';
  import Button from '../../lib/components/Button.svelte';
  import Card from '../../lib/components/Card.svelte';
  import ConfirmModal from '../../lib/components/ConfirmModal.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import SocialConsentScreen from '../../lib/components/SocialConsentScreen.svelte';
  import PageHeader from '../../lib/components/PageHeader.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import AboutBlock from '../../lib/components/profile/AboutBlock.svelte';
  import BlockGrid from '../../lib/components/profile/BlockGrid.svelte';
  import { AccountError } from '../../lib/services/account';
  import { accountErrorText, accountMessage } from '../../lib/services/accountMessages';
  import { chatPeerOf, type PublicProfile, type UserCard } from '../../lib/services/social';
  import {
    accept,
    block,
    blocks as fetchBlocks,
    decline,
    profile as fetchProfile,
    refresh,
    sendRequest,
    unblock,
    unfriend,
  } from '../../lib/services/social';
  import { blockPrompt, unfriendPrompt, type ConfirmPrompt } from '../../lib/confirm/prompts';
  import { publicLayout, resolvePublic, type GridBlock } from '../../lib/profile/layoutView';
  import { wideArt } from '../../lib/social/art';
  import { openGameByIGDB } from '../../lib/social/openGame';
  import { navigate } from '../../lib/stores/router';
  import { openChat } from '../../lib/stores/messaging';
  import { needsSocialConsent } from '../../lib/stores/social';
  import { toast } from '../../lib/stores/toasts';
  import { focusHandOff } from '../../lib/utils/focusHandOff';
  import { focusableIn } from '../../lib/layers/focus';
  import { authState, isOffline, leaveGuest, userSession } from '../../lib/stores/user';
  import { msg } from '../../lib/i18n';
  import type { SocialKey } from '../../lib/i18n/catalog/ru/social';
  import HiddenBadge from '../profile/HiddenBadge.svelte';
  import ProfilePlaying from '../profile/ProfilePlaying.svelte';
  import UserActivity from './UserActivity.svelte';
  import { inviteToPlay } from '../../lib/social/invite';
  import UserCommon from './UserCommon.svelte';
  import UserHeader from './UserHeader.svelte';
  import UserMutual from './UserMutual.svelte';
  import UserRecent from './UserRecent.svelte';
  import UserStats from './UserStats.svelte';

  let { username }: { username?: string } = $props();
  const uid = $props.id();

  let data = $state<PublicProfile | null>(null);
  let loading = $state(true);
  let refreshing = $state(false);
  let failure = $state('');
  let missing = $state(false);
  // The player of a "not found" page whom the viewer's own block list has: the page offers to unblock.
  let blockedByViewer = $state<UserCard | null>(null);
  // The player whose unblock runs: another blocked player's page is not held by it.
  let unblocking = $state('');
  let unblockFailure = $state('');
  type Action = 'add' | 'cancel' | 'accept' | 'decline' | 'unfriend' | 'block';
  let busy = $state<Action | ''>('');
  let pending = $state<{ prompt: ConfirmPrompt; action: Action } | null>(null);

  // What failed, when the answer carries no code of its own.
  const FAILED: Record<Action, SocialKey> = {
    add: 'social.friendsSendRequestFailed',
    cancel: 'social.cancelRequestFailed',
    accept: 'social.acceptRequestFailed',
    decline: 'social.declineRequestFailed',
    unfriend: 'social.friendsUnfriendFailed',
    block: 'social.blockFailed',
  };
  const failedText = (action: Action, err: unknown) => accountErrorText(err, msg(FAILED[action]));

  // The same, naming the player: said for a page the player has left, where it could read as being
  // about what is on screen now.
  const FAILED_NAMED: Record<Action, SocialKey> = {
    add: 'social.userSendRequestFailedTo',
    cancel: 'social.userCancelRequestFailedTo',
    accept: 'social.userAcceptRequestFailedFrom',
    decline: 'social.userDeclineRequestFailedFrom',
    unfriend: 'social.userUnfriendFailedNamed',
    block: 'social.userBlockFailedNamed',
  };

  type Outcome = 'sent' | 'friends' | 'cancelled' | 'declined' | 'unfriended' | 'blocked';
  // What a done action says: on the page, and naming the player once the page has left them.
  const DONE: Record<Outcome, [SocialKey, SocialKey]> = {
    sent: ['social.relationOutgoing', 'social.userRequestSentTo'],
    friends: ['social.friendsNowFriends', 'social.userNowFriendsWith'],
    cancelled: ['social.requestCancelled', 'social.userRequestCancelledTo'],
    declined: ['social.requestDeclined', 'social.userRequestDeclinedFrom'],
    unfriended: ['social.friendsUnfriended', 'social.userUnfriendedNamed'],
    blocked: ['social.userBlocked', 'social.userBlockedNamed'],
  };

  const nameOf = (player: PublicProfile) => player.displayName || player.username;

  function withReason(what: string, err: unknown): string {
    const why = err instanceof AccountError ? accountMessage(err.code, '') : '';
    return why ? msg('social.userActionFailedWhy', { what, why }) : what;
  }

  const lateFailure = (action: Action, about: PublicProfile, err: unknown) => withReason(msg(FAILED_NAMED[action], { name: nameOf(about) }), err);

  // An answer is late once the page that asked is gone or shows another player.
  let destroyed = false;
  onDestroy(() => (destroyed = true));
  const left = (about: PublicProfile) => destroyed || about.username !== username;

  const isGuest = $derived($authState === 'guest');
  const mayRead = $derived(($authState === 'authenticated' || $authState === 'offline') && !$needsSocialConsent);
  let lastRead = 0;
  let consentOpen = $state(false);
  const name = $derived(data ? nameOf(data) : '');
  const stranger = $derived(!!data && data.relation !== 'friend' && data.relation !== 'self');
  const closed = $derived(!!data && data.visibility === 'private' && data.relation !== 'self');
  const restricted = $derived(!!data && data.visibility === 'friends' && stranger);
  const common = $derived(data && !closed && data.common && data.common.count > 0 ? data.common : null);
  const recent = $derived(data && !closed ? data.recentlyPlayed : []);
  const activity = $derived(data && !closed ? data.recentActivity : []);
  const mutual = $derived(data && !closed && data.mutualCount > 0 ? data.mutualFriends : []);

  const presenceGame = $derived.by(() => {
    if (!data || closed) return null;
    const gameId = data.presence?.gameId;
    if (gameId == null) return null;
    const known =
      data.recentlyPlayed.find((g) => g.igdbId === gameId) ??
      data.favorites.find((g) => g.igdbId === gameId) ??
      data.common?.games.find((g) => g.igdbId === gameId);
    return {
      igdbId: gameId,
      title: data.presence?.gameTitle ?? '',
      coverUrl: known?.coverUrl ?? '',
      heroUrl: known?.heroUrl ?? '',
    };
  });

  function empty(type: string): boolean {
    if (type === 'playing') return !presenceGame;
    if (type === 'recent') return recent.length === 0;
    if (type === 'activity') return activity.length === 0;
    if (type === 'about') return !data || data.bio.trim() === '';
    return false;
  }

  const gridBlocks = $derived(
    data && !closed
      ? resolvePublic(publicLayout(data), { profile: data, open: (card) => void openGameByIGDB(card.igdbId, card.title), empty })
      : [],
  );
  const autoArt = $derived(wideArt(data?.autoGame) || undefined);

  // A retry keeps the failure on screen, its Retry busy, until the answer replaces it. A quiet read
  // keeps the page as it is and answers its failure, for the caller to say.
  async function load(target: string, quiet = false, retry = false): Promise<unknown> {
    const started = get(userSession);
    const read = ++lastRead;
    const current = () => !destroyed && read === lastRead && started === get(userSession) && target === username;
    if (quiet) {
      refreshing = true;
    } else {
      loading = true;
      if (!retry) failure = '';
      missing = false;
      blockedByViewer = null;
      unblockFailure = '';
    }
    try {
      const loaded = await fetchProfile(target);
      if (!current()) return;
      if (loaded.relation === 'self') {
        navigate('profile');
        return;
      }
      data = loaded;
      failure = '';
      missing = false;
    } catch (err) {
      if (!current()) return;
      if (quiet) return err;
      const notFound = err instanceof AccountError && err.code === 'user_not_found';
      const blocked = notFound ? await findInBlocks(target) : null;
      if (!current()) return;
      data = null;
      missing = notFound;
      blockedByViewer = blocked;
      failure = accountErrorText(err, msg('social.userLoadFailed'));
    } finally {
      if (current()) {
        loading = false;
        refreshing = false;
      }
    }
  }

  // The server answers "not found" also for a block by either side: the viewer's own list tells one of
  // the two. A list that cannot be read leaves the page as it would be without it.
  async function findInBlocks(target: string): Promise<UserCard | null> {
    const name = target.toLowerCase();
    try {
      return (await fetchBlocks()).find((card) => card.username.toLowerCase() === name) ?? null;
    } catch (err) {
      console.error('user page: blocked list', err);
      return null;
    }
  }

  async function unblockPlayer() {
    const about = blockedByViewer;
    const target = username ?? '';
    if (!about || unblocking === about.id || $isOffline) return;
    const started = get(userSession);
    const gone = () => destroyed || target !== username;
    const label = about.displayName || about.username;
    const handOff = focusHandOff();
    unblocking = about.id;
    unblockFailure = '';
    try {
      await unblock(about.id);
    } catch (err) {
      if (started !== get(userSession)) return;
      if (gone()) toast(withReason(msg('social.userUnblockFailedNamed', { name: label }), err), 'danger');
      else unblockFailure = accountErrorText(err, msg('social.unblockFailed'));
      return;
    } finally {
      if (unblocking === about.id) unblocking = '';
    }
    if (started !== get(userSession)) return;
    if (gone()) {
      toast(msg('social.userUnblockedNamed', { name: label }), 'success');
      return;
    }
    toast(msg('social.userUnblocked'), 'success');
    await load(target);
    if (!gone()) void handOff(() => relationControl() ?? missingState ?? retryControl());
  }

  let retrying = $state(false);
  let missingState = $state<HTMLElement>();
  let profileBox = $state<HTMLElement>();
  const loadFailedTitle = msg('social.userLoadFailed');

  // The notice's retry: it worked when the failure is gone, whether a profile came or the answer is
  // that there is no such user. Focus then goes into the profile, or to the "not found" state.
  async function retryLoad(): Promise<boolean> {
    await load(username ?? '', false, true);
    return missing || !failure;
  }

  function act(id: string) {
    const current = data;
    const action = id as Action;
    if (!current || busy || $isOffline || !(action in FAILED)) return;
    if (action !== 'unfriend' && action !== 'block') {
      const handOff = focusHandOff();
      perform(action).then(
        () => {
          if (!left(current)) void handOff(relationControl);
        },
        (err: unknown) => toast(failedText(action, err), 'danger'),
      );
      return;
    }
    const label = nameOf(current);
    pending = {
      prompt: action === 'unfriend' ? unfriendPrompt(label) : blockPrompt(label, current.relation === 'friend'),
      action,
    };
  }

  async function change(action: Action, current: PublicProfile): Promise<Outcome> {
    if (action === 'add') {
      const result = await sendRequest(current.username);
      return result.accepted ? 'friends' : 'sent';
    }
    if (action === 'cancel') {
      await decline(current.id);
      return 'cancelled';
    }
    if (action === 'decline') {
      await decline(current.id);
      return 'declined';
    }
    if (action === 'accept') {
      await accept(current.id);
      return 'friends';
    }
    if (action === 'unfriend') {
      await unfriend(current.id);
      return 'unfriended';
    }
    await block(current.id);
    return 'blocked';
  }

  // Rejects only when the action itself failed on the page that asked: the caller says that where the
  // player looks. Once it is done it is said as done, and a failed re-read after it is said as a failed
  // read. An answer for a page the player has left is said once, naming the player, and nothing is
  // re-read or opened: that would pull the player back or paint a page they are not on.
  async function perform(action: Action): Promise<void> {
    const current = data;
    if (!current || busy) return;
    const started = get(userSession);
    busy = action;
    try {
      let outcome: Outcome;
      try {
        outcome = await change(action, current);
      } catch (err) {
        if (started !== get(userSession)) return;
        if (!left(current)) throw err;
        toast(lateFailure(action, current, err), 'danger');
        return;
      }
      if (started !== get(userSession)) return;
      if (left(current)) {
        toast(msg(DONE[outcome][1], { name: nameOf(current) }), 'success');
        return;
      }
      toast(msg(DONE[outcome][0]), 'success');
      const listFailed = await refresh().then(
        () => null,
        (err: unknown) => err ?? new Error('refresh'),
      );
      if (started !== get(userSession)) return;
      if (action === 'block') {
        if (listFailed) toast(accountErrorText(listFailed, msg('social.friendsRefreshFailed')), 'danger');
        if (!left(current)) navigate('friends', { tab: 'blocked' });
        return;
      }
      const profileFailed = left(current) ? undefined : await load(current.username, true);
      if (started !== get(userSession)) return;
      // Both failing is said once, as the profile's: the page then shows the relation from before.
      if (profileFailed) toast(accountErrorText(profileFailed, msg('social.userRefreshFailed')), 'danger');
      else if (listFailed) toast(accountErrorText(listFailed, msg('social.friendsRefreshFailed')), 'danger');
    } finally {
      busy = '';
    }
  }

  // The load failure's Retry: where focus goes when what it was on went with the read.
  const retryControl = () => {
    const notice = document.getElementById(`${uid}-failure`);
    return notice ? focusableIn(notice)[0] : undefined;
  };

  // UserHeader marks the control that stands for the relation the page now shows.
  const relationControl = () => profileBox?.querySelector<HTMLElement>('[data-relation-control]');

  function signIn(view: 'login' | 'register') {
    leaveGuest(view).catch((err) => toast(accountErrorText(err, msg('social.signInFailed')), 'danger'));
  }

  $effect(() => {
    const target = username ?? '';
    // Losing the session also clears the consent prompt. It must not start another read.
    if (!mayRead) {
      lastRead += 1;
      refreshing = false;
      blockedByViewer = null;
      data = null;
      loading = false;
      missing = false;
      failure = '';
      return;
    }
    if (!target) {
      data = null;
      loading = false;
      missing = true;
      failure = '';
      return;
    }
    void load(target);
  });
</script>

{#snippet external(block: GridBlock)}
  {#if data}
    {#if block.type === 'playing' && presenceGame}
      <ProfilePlaying
        title={presenceGame.title}
        art={wideArt(presenceGame)}
        onopen={() => openGameByIGDB(presenceGame.igdbId, presenceGame.title)}
      />
    {:else if block.type === 'recent'}
      <UserRecent games={recent} />
    {:else if block.type === 'activity'}
      <UserActivity items={activity} />
    {:else if block.type === 'stats'}
      <Card title={msg('profile.blockStats')}>
        <UserStats stats={data.stats} />
      </Card>
    {:else if block.type === 'about'}
      <AboutBlock bio={data.bio} />
    {/if}
  {/if}
{/snippet}

{#snippet masked()}
  <HiddenBadge text={msg('social.statsHiddenHint')} />
{/snippet}

<Page>
  <PageHeader title={username ? `@${username}` : msg('social.profileLabel')} />

  {#if isGuest}
    <EmptyState level={2}
      title={msg('social.userGuestTitle')}
      description={msg('social.userGuestDesc')}
    >
      {#snippet icon()}
        <UserRound size="2.2rem" strokeWidth={1.6} />
      {/snippet}
      {#snippet actions()}
        <Button variant="primary" onclick={() => signIn('login')}>
          <LogIn size="1.5rem" strokeWidth={1.8} />
          {msg('social.signInButton')}
        </Button>
        <Button onclick={() => signIn('register')}>{msg('social.createAccountButton')}</Button>
      {/snippet}
    </EmptyState>
  {:else if $needsSocialConsent}
    <EmptyState level={2} title={msg('social.friendsConsentTitle')} description={msg('social.friendsConsentDesc')}>
      {#snippet icon()}
        <Users size="2.2rem" strokeWidth={1.6} />
      {/snippet}
      {#snippet actions()}
        <Button variant="primary" onclick={() => (consentOpen = true)}>{msg('social.friendsEnableSync')}</Button>
      {/snippet}
    </EmptyState>
  {:else if loading && !failure}
    <Spinner label={msg('social.loadingEllipsis')} />
  {:else if missing}
    <!-- Takes the focus when a retry ends here: the heading of an empty state cannot. -->
    <div class="missing" tabindex="-1" bind:this={missingState}>
      {#if blockedByViewer}
        <EmptyState level={2} title={msg('social.userBlockedByYouTitle')} description={msg('social.userBlockedByYouDesc')}>
          {#snippet icon()}
            <Ban size="2.2rem" strokeWidth={1.6} />
          {/snippet}
          {#snippet actions()}
            <Button
              once
              busy={unblocking !== '' && unblocking === blockedByViewer?.id}
              disabled={$isOffline}
              reason={$isOffline ? msg('social.userActionsNeedConnection') : ''}
              onclick={unblockPlayer}
            >
              {msg('social.unblockButton')}
            </Button>
          {/snippet}
        </EmptyState>
        {#if unblockFailure}
          <Notice tone="danger">{unblockFailure}</Notice>
        {/if}
      {:else}
        <!-- Either of the two may have blocked the other: from the other side the page cannot tell. -->
        <EmptyState
          level={2}
          title={msg('social.userNotFoundTitle')}
          description={username ? msg('social.userNotFoundHiddenDesc') : msg('social.userNotFoundDesc')}
        >
          {#snippet icon()}
            <UserRound size="2.2rem" strokeWidth={1.6} />
          {/snippet}
        </EmptyState>
      {/if}
    </div>
  {:else if failure || retrying}
    <!-- A failure without a reason of its own is the one sentence, not a title and the same text. -->
    <Notice
      id="{uid}-failure"
      tone="danger"
      title={failure !== loadFailedTitle ? loadFailedTitle : undefined}
      level={failure !== loadFailedTitle ? 2 : undefined}
      bind:retrying
      retry={{ label: msg('common.retry'), run: retryLoad, focus: () => missingState, within: () => profileBox }}
    >
      {failure}
    </Notice>
  {:else if data}
    <div class="profile" class:refreshing bind:this={profileBox}>
      <ProfileCanvas appearance={data.appearance} {autoArt} owner={data.username}>
      <ProfileCover appearance={data.appearance} {autoArt} />
      <UserHeader profile={data} {busy} offline={$isOffline} onaction={act} onmessage={() => data && openChat(chatPeerOf(data))} />
      {#if closed}
        <Notice tone="info" announce={false}>
          {#snippet icon()}<Lock size="1.6rem" strokeWidth={1.8} />{/snippet}
          {msg('social.userProfileClosed')}
        </Notice>
      {:else if restricted}
        <Notice tone="info" announce={false}>
          {#snippet icon()}<Lock size="1.6rem" strokeWidth={1.8} />{/snippet}
          {msg('social.userRestToFriends')}
        </Notice>
      {:else}
        <div class="columns">
          <div class="main">
            <BlockGrid blocks={gridBlocks} {external} {masked} />
            {#if common}
              <UserCommon
                {common}
                {name}
                username={data.username}
                offline={$isOffline}
                oninvite={data.relation === 'friend' ? (game) => data && inviteToPlay(chatPeerOf(data), game.title) : undefined}
              />
            {/if}
            {#if mutual.length > 0}
              <UserMutual friends={mutual} count={data.mutualCount} />
            {/if}
          </div>
        </div>
      {/if}
      </ProfileCanvas>
    </div>
  {/if}

  <SocialConsentScreen bind:open={consentOpen} />

  {#if pending}
    {@const action = pending.action}
    <ConfirmModal
      prompt={pending.prompt}
      onconfirm={() => perform(action)}
      onclose={() => (pending = null)}
      errorText={(err) => failedText(action, err)}
      returnFocus={relationControl}
    />
  {/if}
</Page>

<style>
  .missing {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .profile {
    display: flex;
    flex-direction: column;
    transition: opacity var(--dur) var(--ease);
  }

  .profile.refreshing {
    opacity: 0.6;
  }

  .columns {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
  }

  .main {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    min-width: 0;
  }
</style>
