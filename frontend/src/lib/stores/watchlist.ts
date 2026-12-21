import * as AppEvents from '../../../bindings/events';
import { derived, get, writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import {
  dismissWatchAlert,
  dismissWatchAlerts,
  getWatchlistStatus,
  listAlerts,
  listWatched,
  unwatchGame,
  watchGame,
  type Alert,
  type Entry,
  type Status,
} from '../services/watchlist';
import { msg } from '../i18n';
import { lateErrorText, lateGameErrorText } from '../library/errors';
import { toast } from './toasts';

export const watchlist = writable<Entry[]>([]);
export const watchAlerts = writable<Alert[]>([]);
export const watchAlertsLoaded = writable(false);
export const watchlistStatus = writable<Status>({ degraded: false, message: '' });

export const watchedIds = derived(watchlist, ($watchlist) => new Set($watchlist.map((entry) => entry.gameId)));

// A failure is said wherever the player is when Go answers: the operation, naming its game when the list or
// the caller knows the title, then the reason.
const titleOf = (gameId: string) => get(watchlist).find((entry) => entry.gameId === gameId)?.title ?? get(watchAlerts).find((alert) => alert.gameId === gameId)?.title;

function mergeAlerts(current: Alert[], fresh: Alert[]): Alert[] {
  const known = new Set(current.map((alert) => alert.id));
  return [...current, ...fresh.filter((alert) => !known.has(alert.id))];
}

export async function initWatchlist() {
  const { on, load } = listenFirst();
  const snapshot = async () => {
    try {
      watchlist.set(await load(listWatched));
      watchAlerts.set(await load(listAlerts));
      watchAlertsLoaded.set(true);
      watchlistStatus.set(await load(getWatchlistStatus));
    } catch (err) {
      toast(lateErrorText(err, msg('games.watchlistLoadFailed')), 'danger');
    }
  };
  if (!inWails) {
    await snapshot();
    return;
  }

  on(AppEvents.WatchlistAlert, (event) => {
    const fresh = event.data as Alert[];
    watchAlerts.update((list) => mergeAlerts(list, fresh));
    for (const alert of fresh) toast(msg('games.watchAlertToast', { title: alert.title }));
  });
  on(AppEvents.WatchlistUpdated, (event) => {
    watchlist.set(event.data as Entry[]);
    watchlistStatus.set({ degraded: false, message: '' });
  });
  on(AppEvents.WatchlistDegraded, (event) => {
    const status = event.data as Status;
    watchlistStatus.set(status);
    if (status.degraded) toast(msg('games.watchDegraded', { message: status.message }), 'danger');
  });
  await snapshot();
}

/** Watches the game or stops watching it; `title` names it in a failure when the list does not know it yet. */
export async function toggleWatch(gameId: string, title?: string) {
  const watched = get(watchedIds).has(gameId);
  const name = titleOf(gameId) || title;
  try {
    if (watched) {
      await unwatchGame(gameId);
      watchlist.update((list) => list.filter((entry) => entry.gameId !== gameId));
      watchAlerts.update((list) => list.filter((alert) => alert.gameId !== gameId));
    } else {
      const entry = await watchGame(gameId);
      watchlist.update((list) => (list.some((e) => e.gameId === entry.gameId) ? list : [...list, entry]));
    }
  } catch (err) {
    const text = watched
      ? lateGameErrorText(err, name, 'games.unwatchFailedFor', 'games.unwatchFailed')
      : lateGameErrorText(err, name, 'games.watchFailedFor', 'games.watchFailed');
    toast(text, 'danger');
  }
}

export async function dismissAlert(id: string) {
  const title = get(watchAlerts).find((alert) => alert.id === id)?.title;
  try {
    await dismissWatchAlert(id);
    watchAlerts.update((list) => list.filter((alert) => alert.id !== id));
  } catch (err) {
    toast(lateGameErrorText(err, title, 'games.watchAlertDismissFailedFor', 'games.watchAlertDismissFailed'), 'danger');
  }
}

export async function dismissAlerts(gameId: string) {
  const title = titleOf(gameId);
  try {
    await dismissWatchAlerts(gameId);
    watchAlerts.update((list) => list.filter((alert) => alert.gameId !== gameId));
  } catch (err) {
    toast(lateGameErrorText(err, title, 'games.watchAlertsDismissFailedFor', 'games.watchAlertsDismissFailed'), 'danger');
  }
}
