import { AppEvents, on } from '../events';
import { derived, get, writable } from 'svelte/store';
import { inWails } from '../services/backend';
import { subscriptions } from './listenFirst';
import { getNetworkStatus, type NetworkState } from '../services/network';
import { networkActionErrorText, networkChecking, networkDownTitle, networkIsDown } from '../network/networkText';
import { msg } from '../i18n';
import { toast } from './toasts';

export const networkState = writable<NetworkState | null>(null);

export const networkDown = derived(networkState, ($state) => networkIsDown($state));

let settled: NetworkState | null = null;

function applyChange(next: NetworkState) {
  const previous = get(networkState);
  networkState.set(next);
  if (networkChecking(next)) return;
  const before = settled ?? previous;
  settled = next;
  if (before === null) return;
  const wasDown = networkIsDown(before);
  const isDown = networkIsDown(next);
  if (isDown && !wasDown) toast(networkDownTitle(next), 'danger');
  if (!isDown && wasDown) toast(msg('ui.networkRestoredToast'), 'success');
}

export async function initNetwork(signal?: AbortSignal) {
  const { track, dispose } = subscriptions(signal);
  let changed = false;
  if (inWails) {
    track(on(AppEvents.DownloadNetwork, (event) => {
      changed = true;
      applyChange(event.data);
    }));
  }
  try {
    const initial = await getNetworkStatus();
    if (!signal?.aborted && !changed) {
      networkState.set(initial);
      if (!networkChecking(initial)) settled = initial;
    }
  } catch (err) {
    if (!signal?.aborted) toast(networkActionErrorText(err, msg('settings.networkFallbackError')), 'danger');
  }
  return dispose;
}
