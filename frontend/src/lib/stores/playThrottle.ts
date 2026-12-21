import * as AppEvents from '../../../bindings/events';
import { writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { inWails } from '../services/backend';
import { fetchPlayThrottle, idlePlayThrottle, type PlayThrottle } from '../services/playThrottle';
import { msg } from '../i18n';
import { toast } from './toasts';

export const playThrottle = writable<PlayThrottle>(idlePlayThrottle);

export async function initPlayThrottle() {
  if (!inWails) return;
  let eventSeen = false;
  Events.On(AppEvents.DownloadsPlayThrottle, (event) => {
    eventSeen = true;
    playThrottle.set(event.data as PlayThrottle);
  });
  try {
    const state = await fetchPlayThrottle();
    if (!eventSeen) playThrottle.set(state);
  } catch (err) {
    console.error('play throttle: the first read failed', err);
    toast(msg('transfers.playStateUnknown'), 'danger');
  }
}
