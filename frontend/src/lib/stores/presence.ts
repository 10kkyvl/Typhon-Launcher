import { AppEvents, on } from '../events';
import { get, writable } from 'svelte/store';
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
import { authState, userSession } from './user';

export const presenceStatus = writable<PresenceStatus>(DEFAULT_PRESENCE);
export const shownPresence = writable<PresenceStatus>(DEFAULT_PRESENCE);
export const autoAway = writable(false);

let started = false;
// Reads and optimistic writes share the same ordering as live status events.
let revision = 0;

function applyStatus(chosen: PresenceStatus, shown = chosen, auto = false) {
  presenceStatus.set(chosen);
  shownPresence.set(shown);
  autoAway.set(auto);
}

async function refreshStatus() {
  const read = ++revision;
  try {
    const current = await fetchStatus();
    if (read === revision) applyStatus(current);
  } catch (err) {
    if (read === revision) console.warn('presence status request failed', err);
  }
}

export async function initPresence(signal?: AbortSignal) {
  if (started || signal?.aborted) return () => {};
  started = true;
  const { track, dispose } = subscriptions(signal);
  track(() => {
    revision++;
    started = false;
  });

  if (inWails) {
    let owner = get(userSession);
    track(userSession.subscribe((session) => {
      if (owner === session) return;
      owner = session;
      applyStatus(DEFAULT_PRESENCE);
      void refreshStatus();
    }));
    let previous: string | undefined;
    track(authState.subscribe((state) => {
      const changed = previous !== state;
      previous = state;
      if (!changed || state !== 'authenticated') return;
      kick().catch((err) => console.warn('presence kick failed', err));
    }));
    track(on(AppEvents.PresenceStatus, (event) => {
      revision++;
      const data = event.data ?? {};
      const chosen = toPresenceStatus(data.chosen ?? get(presenceStatus));
      applyStatus(chosen, toPresenceStatus(data.status ?? chosen), data.auto === true);
    }));
  }

  await refreshStatus();
  return dispose;
}

export async function updatePresenceStatus(next: PresenceStatus): Promise<void> {
  const previous = get(presenceStatus);
  const previousShown = get(shownPresence);
  const previousAuto = get(autoAway);
  if (previous === next && !previousAuto) return;
  const write = ++revision;
  applyStatus(next);
  try {
    await setStatus(next);
  } catch (err) {
    if (write !== revision) return;
    applyStatus(previous, previousShown, previousAuto);
    throw err;
  }
}
