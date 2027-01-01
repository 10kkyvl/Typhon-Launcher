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
type StatusSnapshot = [chosen: PresenceStatus, shown: PresenceStatus, auto: boolean];
const choices = new Map<number, PresenceStatus>();
let confirmed: StatusSnapshot = [DEFAULT_PRESENCE, DEFAULT_PRESENCE, false];

function applyStatus(chosen: PresenceStatus, shown = chosen, auto = false) {
  presenceStatus.set(chosen);
  shownPresence.set(shown);
  autoAway.set(auto);
}

async function refreshStatus() {
  choices.clear();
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
    choices.clear();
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
      choices.clear();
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
  if (!choices.size) confirmed = [previous, previousShown, previousAuto];
  const write = ++revision;
  choices.set(write, next);
  applyStatus(next);
  try {
    await setStatus(next);
    if (!choices.has(write)) return;
    confirmed = [next, next, false];
    // A successful save supersedes every earlier choice, even if its
    // response is still in flight.
    for (const id of choices.keys()) {
      if (id <= write) choices.delete(id);
    }
  } catch (err) {
    if (!choices.delete(write)) return;
    const latest = [...choices].at(-1);
    if (latest && latest[0] > write) return;
    if (latest) applyStatus(latest[1]);
    else applyStatus(...confirmed);
    throw err;
  }
}
