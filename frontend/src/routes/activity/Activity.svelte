<script lang="ts">
  import Page from '../../lib/components/Page.svelte';
  import { onMount, untrack } from 'svelte';
  import { LogIn, UserPlus, Users } from '@lucide/svelte';
  import Avatar from '../../lib/components/Avatar.svelte';
  import { ownFrame } from '../../lib/profile/frameSources';
  import Button from '../../lib/components/Button.svelte';
  import Card from '../../lib/components/Card.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import FeedRow from '../../lib/components/FeedRow.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import PageHeader from '../../lib/components/PageHeader.svelte';
  import SectionHeader from '../../lib/components/SectionHeader.svelte';
  import SocialConsentScreen from '../../lib/components/SocialConsentScreen.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import StatTile from '../../lib/components/StatTile.svelte';
  import { AccountError } from '../../lib/services/account';
  import { accountErrorText } from '../../lib/services/accountMessages';
  import type { FriendView } from '../../lib/services/social';
  import { weekSummary } from '../../lib/profile/week';
  import { feedDayGroups } from '../../lib/social/feed';
  import { popularGames } from '../../lib/social/popular';
  import { isPlaying, presenceDot, sortFriends, statusDot } from '../../lib/social/presence';
  import {
    feedCursor,
    feedEvents,
    feedLoadError,
    feedLoading,
    feedMoreError,
    feedReady,
    feedResets,
    loadFeed,
    moreFeed,
    noteEvent,
    reactToEvent,
    reloadFeed,
  } from '../../lib/stores/feed';
  import { loadArt } from '../../lib/stores/metadata';
  import { shownPresence } from '../../lib/stores/presence';
  import { initProfile, profileFailed, profileLoaded, profileSnapshot } from '../../lib/stores/profile';
  import { navigate } from '../../lib/stores/router';
  import { friendsPage, needsSocialConsent } from '../../lib/stores/social';
  import { toast } from '../../lib/stores/toasts';
  import { authState, currentUser, leaveGuest } from '../../lib/stores/user';
  import { focusableIn } from '../../lib/layers/focus';
  import { focusHandOff } from '../../lib/utils/focusHandOff';
  import { formatCount } from '../../lib/utils/format';
  import { msg } from '../../lib/i18n';
  import FriendRow from '../friends/FriendRow.svelte';
  import { playerFrame } from '../../lib/profile/appearanceCard';
  import { frameReserve } from '../../lib/profile/frameLook';
  import PopularGames from './PopularGames.svelte';
  import WeekActivity from './WeekActivity.svelte';

  const PLAYING_LIMIT = 6;

  const uid = $props.id();

  let consentOpen = $state(false);

  const isGuest = $derived($authState === 'guest');
  const feedGroups = $derived(feedDayGroups($feedEvents));
  const feedFailed = $derived(!$feedReady && $feedLoadError != null);
  let feedRetrying = $state(false);
  let feedColumn = $state<HTMLElement>();

  const user = $derived($currentUser);
  const displayName = $derived(user?.displayName || user?.username || '');
  const stats = $derived($profileSnapshot.stats);
  const ownDot = $derived(statusDot($shownPresence));

  const playingFriends = $derived(
    sortFriends($friendsPage.friends).filter((friend) => isPlaying(friend.presence)),
  );
  const playingShown = $derived(playingFriends.slice(0, PLAYING_LIMIT));
  const playingReserve = $derived(frameReserve(playingShown.map((friend) => playerFrame(friend.card))));
  const popular = $derived(popularGames($feedEvents, $friendsPage.friends, user?.id ?? ''));
  const week = $derived(weekSummary($profileSnapshot.activity));

  function report(err: unknown, fallback: string) {
    if (err instanceof AccountError && err.code === 'unauthenticated') return;
    toast(accountErrorText(err, fallback), 'danger');
  }

  function signIn(view: 'login' | 'register') {
    leaveGuest(view).catch((err) => report(err, msg('transfers.activityOpenSignInError')));
  }

  function openUser(friend: FriendView) {
    navigate('user', { username: friend.username });
  }

  function playingGame(friend: FriendView): { igdbId: number; title: string } | null {
    const gameId = friend.presence?.gameId;
    if (!gameId) return null;
    return { igdbId: gameId, title: friend.presence?.gameTitle ?? '' };
  }

  const pageHeading = () => document.querySelector<HTMLElement>('h1[tabindex="-1"]');

  // On entry and after every reset under the open screen (a reconnect, another account) the first page
  // is read again.
  $effect(() => {
    void $feedResets;
    if (!isGuest && !$needsSocialConsent) void loadFeed(true);
  });

  // Before the DOM drops what a reset took: focus that was in the column (a Retry whose notice goes)
  // moves to the column's first control, else to the page heading, not to the body.
  $effect.pre(() => {
    void $feedResets;
    const handOff = untrack(() => (feedColumn?.contains(document.activeElement) ? focusHandOff() : null));
    void handOff?.(() => (feedColumn ? focusableIn(feedColumn)[0] : undefined) ?? pageHeading());
  });

  $effect(() => {
    const ids = week.games.map((item) => item.game.canonicalGameId).filter((id): id is string => Boolean(id));
    if (ids.length > 0) void loadArt(ids);
  });

  onMount(initProfile);
</script>

<Page>
  <PageHeader title={msg('transfers.activityTitle')} subtitle={msg('transfers.activitySubtitle')} />

  {#if $profileFailed}
    <div class="load-error"><Notice tone="danger">{msg('profile.loadFailed')}</Notice></div>
  {/if}

  {#if isGuest}
    <EmptyState level={2}
      title={msg('transfers.activityGuestTitle')}
      description={msg('transfers.activityGuestDescription')}
    >
      {#snippet icon()}
        <Users size="2.2rem" strokeWidth={1.6} />
      {/snippet}
      {#snippet actions()}
        <Button variant="primary" onclick={() => signIn('login')}>
          <LogIn size="1.5rem" strokeWidth={1.8} />
          {msg('transfers.activitySignIn')}
        </Button>
        <Button onclick={() => signIn('register')}>{msg('transfers.activityCreateAccount')}</Button>
      {/snippet}
    </EmptyState>
  {:else if $needsSocialConsent}
    <EmptyState level={2}
      title={msg('transfers.activityConsentTitle')}
      description={msg('transfers.activityConsentDescription')}
    >
      {#snippet icon()}
        <Users size="2.2rem" strokeWidth={1.6} />
      {/snippet}
      {#snippet actions()}
        <Button variant="primary" onclick={() => (consentOpen = true)}>{msg('transfers.activityEnableSync')}</Button>
      {/snippet}
    </EmptyState>
  {:else}
    <div class="layout">
      <div class="left">
        <Card>
          <div class="profile">
            <Avatar size="lg" name={displayName} src={user?.avatarUrl} status={ownDot} {...ownFrame(user)} />
            <h3 class="name">{displayName}</h3>
            {#if user}<span class="handle">@{user.username}</span>{/if}
            {#if user?.bio}<p class="bio">{user.bio}</p>{/if}
          </div>
          {#if $profileLoaded}
            <div class="stats">
              <StatTile align="center" value={formatCount(stats.games)} label={msg('transfers.activityStatGames')} />
              <StatTile align="center" value={formatCount(stats.hours)} label={msg('transfers.activityStatHours')} />
              <StatTile align="center" value={formatCount(stats.completed)} label={msg('transfers.activityStatCompleted')} />
            </div>
          {:else if !$profileFailed}
            <Spinner label={msg('profile.loadingStats')} />
          {/if}
        </Card>

        {#if $profileLoaded}<WeekActivity {week} />{/if}
      </div>

      <div class="center" bind:this={feedColumn}>
        {#if feedFailed || feedRetrying}
          <Notice
            tone="danger"
            bind:retrying={feedRetrying}
            retry={{ label: msg('common.retry'), run: reloadFeed, within: () => feedColumn }}
          >
            {accountErrorText($feedLoadError, msg('state.feedLoadFailed'))}
          </Notice>
        {:else if $feedEvents.length === 0}
          {#if !$feedReady || $feedLoading}
            <Spinner label={msg('transfers.activityLoading')} />
          {:else}
            <EmptyState level={2}
              title={msg('transfers.activityFeedEmptyTitle')}
              description={msg('transfers.activityFeedEmptyDescription')}
            >
              {#snippet icon()}
                <Users size="2.2rem" strokeWidth={1.6} />
              {/snippet}
              {#snippet actions()}
                <Button variant="primary" onclick={() => navigate('friends')}>
                  <UserPlus size="1.5rem" strokeWidth={1.8} />
                  {msg('social.friendsAddFriend')}
                </Button>
              {/snippet}
            </EmptyState>
          {/if}
        {:else}
          {#each feedGroups as group (group.key)}
            <section class="day" aria-labelledby="{uid}-day-{group.key}">
              <SectionHeader id="{uid}-day-{group.key}" title={group.label} count={group.events.length} />
              <div class="events">
                {#each group.events as event (event.id)}
                  <Card>
                    <FeedRow
                      {event}
                      own={event.user.id === user?.id}
                      onreact={(emoji) => reactToEvent(event.id, emoji)}
                      onnote={(note) => noteEvent(event.id, note)}
                    />
                  </Card>
                {/each}
              </div>
            </section>
          {/each}
          {#if $feedCursor > 0}
            <div class="more">
              {#if $feedMoreError}
                <Notice tone="danger" compact>{accountErrorText($feedMoreError, msg('transfers.activityMoreFailed'))}</Notice>
              {/if}
              <Button busy={$feedLoading} onclick={() => moreFeed()}>{msg('transfers.activityShowMore')}</Button>
            </div>
          {/if}
        {/if}
      </div>

      <div class="right">
        <Card title={msg('transfers.activityPlayingTitle')}>
          {#if playingFriends.length === 0}
            <EmptyState size="inline" title={msg('transfers.activityNoOnePlaying')} />
          {:else}
            <div class="friends">
              {#each playingShown as friend (friend.id)}
                <FriendRow compact user={friend} reserve={playingReserve} status={presenceDot(friend.presence)} game={playingGame(friend)} onopen={() => openUser(friend)} />
              {/each}
            </div>
          {/if}
        </Card>

        <PopularGames games={popular} />
      </div>
    </div>
  {/if}

  <SocialConsentScreen bind:open={consentOpen} />
</Page>

<style>
  .load-error {
    margin: 0 0 var(--space-4);
  }

  .layout {
    display: grid;
    grid-template-columns: 30rem minmax(0, 92rem) 30rem;
    justify-content: space-between;
    gap: var(--space-6);
    align-items: start;
  }

  .left,
  .right {
    position: sticky;
    top: var(--space-4);
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    min-width: 0;
    max-height: calc(100vh - var(--titlebar-h) - var(--topbar-h) - var(--space-8));
    overflow-y: auto;
    overflow-x: hidden;
    scrollbar-width: none;
  }

  .left::-webkit-scrollbar,
  .right::-webkit-scrollbar {
    display: none;
  }

  .center {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    min-width: 0;
  }

  .profile {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-1);
    text-align: center;
  }

  .name {
    margin-top: var(--space-2);
    font-size: var(--font-lg);
    font-weight: 600;
  }

  .handle {
    font-size: var(--font-sm);
    color: var(--text-3);
  }

  .bio {
    margin-top: var(--space-1);
    font-size: var(--font-sm);
    line-height: 1.5;
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .stats {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: var(--space-3);
    margin-top: var(--space-5);
    padding-top: var(--space-5);
    border-top: 1px solid var(--border);
  }

  .friends {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .more {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-5) 0;
  }

  .events {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  /* By the page column's width (AppShell.svelte), in rem: at the default scale the right column goes at
     1400 px and below, the left at 1100 px and below with the rail (1268 px with the full sidebar). */
  @container page (width <= 116rem) {
    .layout {
      grid-template-columns: 30rem minmax(0, 1fr);
    }

    .right {
      display: none;
    }
  }

  @container page (width <= 102.8rem) {
    .layout {
      grid-template-columns: minmax(0, 1fr);
    }

    .left {
      display: none;
    }
  }
</style>
