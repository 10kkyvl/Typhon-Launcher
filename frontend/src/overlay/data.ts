import { AppEvents, on } from '../lib/events';
import { get, writable } from 'svelte/store';
import { AccountError, fetchCurrentUser, onSessionRejected } from '../lib/services/account';
import { inWails } from '../lib/services/backend';
import { emptyFriendsPage, friends as fetchFriends, toFriendsPage } from '../lib/services/social';
import { activePeer, loadMessages, refreshConversations } from '../lib/stores/messaging';
import { friendsPage } from '../lib/stores/social';
import { authState, currentUser } from '../lib/stores/user';

export type OverlayAccount = 'loading' | 'ready' | 'signedOut' | 'error';

export const overlayAccount = writable<OverlayAccount>('loading');
export const overlayFriendsFailed = writable(false);

let loading: Promise<void> | null = null;

let revision = 0;

async function loadAccount(started: number): Promise<boolean> {
  try {
    const user = await fetchCurrentUser();
    if (started !== revision) return false;
    currentUser.set(user);
    authState.set('authenticated');
    overlayAccount.set('ready');
    return true;
  } catch (err) {
    if (started !== revision) return false;
    if (err instanceof AccountError && err.code === 'unauthenticated') {
      currentUser.set(null);
      authState.set('unauthenticated');
      friendsPage.set(emptyFriendsPage());
      overlayFriendsFailed.set(false);
      overlayAccount.set('signedOut');
      return false;
    }
    console.warn('overlay account failed', err);
    overlayAccount.set('error');
    return false;
  }
}

async function loadFriendsList(started: number): Promise<void> {
  try {
    const page = await fetchFriends();
    if (started !== revision) return;
    friendsPage.set(page);
    overlayFriendsFailed.set(false);
  } catch (err) {
    if (started !== revision) return;
    console.warn('overlay friends failed', err);
    overlayFriendsFailed.set(true);
  }
}

async function loadAll(started: number): Promise<void> {
  if (!(await loadAccount(started)) || started !== revision) return;
  const peer = get(activePeer);
  await Promise.all([
    loadFriendsList(started),
    refreshConversations(),
    peer ? loadMessages(peer.id, '', false, true).catch(() => undefined) : Promise.resolve(),
  ]);
}

export function refreshOverlay(): Promise<void> {
  if (loading) return loading;
  const request = loadAll(++revision).finally(() => {
    if (loading === request) loading = null;
  });
  loading = request;
  return request;
}

export function retryFriends(): Promise<void> {
  return loadFriendsList(revision);
}

export function listenFriends(): () => void {
  if (!inWails) return () => {};
  const offRejected = onSessionRejected(() => {
    // A stale /me or friends reply must not undo a confirmed sign-out.
    loading = null;
    void refreshOverlay();
  });
  const offFriends = on(AppEvents.SocialFriends, (event) => {
    if (get(overlayAccount) !== 'ready') return;
    friendsPage.set(toFriendsPage(event.data));
    overlayFriendsFailed.set(false);
  });
  return () => {
    offRejected();
    offFriends();
  };
}

export interface RunningRow {
  id: string;
  title: string;
}

// runningRows names the games the launcher runs, in the order it reports them.
// A game the list does not know yet keeps a row: closing it must stay possible.
export function runningRows(ids: readonly string[], games: readonly { id: string; title: string }[]): RunningRow[] {
  const titles = new Map(games.map((game) => [game.id, game.title]));
  return [...new Set(ids)].map((id) => ({ id, title: titles.get(id) ?? '' }));
}
