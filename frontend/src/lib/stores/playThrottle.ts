import * as AppEvents from '../../../bindings/events';
import { writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { inWails } from '../services/backend';
import { subscriptions } from './listenFirst';
import { fetchPlayThrottle, idlePlayThrottle, type PlayThrottle } from '../services/playThrottle';
import { msg } from '../i18n';
import { toast } from './toasts';

export const playThrottle = writable<PlayThrottle>(idlePlayThrottle);

export async function initPlayThrottle(signal?: AbortSignal) {
  if (!inWails) return () => {};
  const { track, dispose } = subscriptions(signal);
  let eventSeen = false;
  track(Events.On(AppEvents.DownloadsPlayThrottle, (event) => {
    const { mode } = event.data;
    if (mode !== 'limit' && mode !== 'pause' && mode !== 'off') return;
    eventSeen = true;
    playThrottle.set({ ...event.data, mode });
  }));
  try {
    const state = await fetchPlayThrottle();
    if (!signal?.aborted && !eventSeen) playThrottle.set(state);
  } catch (err) {
    if (signal?.aborted) return dispose;
    console.error('play throttle: the first read failed', err);
    toast(msg('transfers.playStateUnknown'), 'danger');
  }
  return dispose;
}
