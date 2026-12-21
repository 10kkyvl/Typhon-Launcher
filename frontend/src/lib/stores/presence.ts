import * as AppEvents from '../../../bindings/events';
import { get, writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { inWails } from '../services/backend';
import { subscriptions } from './listenFirst';
import {
  DEFAULT_PRESENCE,
  kick,
  setStatus,
  status as fetchStatus,
  toPresenceStatus,
  type PresenceStatus,
} from '../services/online';
import { authState } from './user';

export const presenceStatus = writable<PresenceStatus>(DEFAULT_PRESENCE);
export const shownPresence = writable<PresenceStatus>(DEFAULT_PRESENCE);
export const autoAway = writable(false);

let started = false;

export async function initPresence(signal?: AbortSignal) {
  if (started || signal?.aborted) return () => {};
  started = true;
  const { track, dispose } = subscriptions(signal);
  let observed = false;
  track(() => {
    started = false;
  });

  if (inWails) {
    let previous: string | undefined;
    track(authState.subscribe((state) => {
      const changed = previous !== state;
      previous = state;
      if (!changed || state !== 'authenticated') return;
      kick().catch((err) => console.warn('presence kick failed', err));
    }));
    track(Events.On(AppEvents.PresenceStatus, (event) => {
      observed = true;
      const data = event.data ?? {};
      presenceStatus.set(toPresenceStatus(data.chosen ?? get(presenceStatus)));
      shownPresence.set(toPresenceStatus(data.status ?? get(presenceStatus)));
      autoAway.set(data.auto === true);
    }));
  }

  try {
    const current = await fetchStatus();
    if (!signal?.aborted && !observed) {
      presenceStatus.set(current);
      shownPresence.set(current);
      autoAway.set(false);
    }
  } catch (err) {
    if (!signal?.aborted) console.warn('presence status request failed', err);
  }
  return dispose;
}

export async function updatePresenceStatus(next: PresenceStatus): Promise<void> {
  const previous = get(presenceStatus);
  const previousShown = get(shownPresence);
  const previousAuto = get(autoAway);
  if (previous === next && !previousAuto) return;
  presenceStatus.set(next);
  shownPresence.set(next);
  autoAway.set(false);
  try {
    await setStatus(next);
  } catch (err) {
    presenceStatus.set(previous);
    shownPresence.set(previousShown);
    autoAway.set(previousAuto);
    throw err;
  }
}
