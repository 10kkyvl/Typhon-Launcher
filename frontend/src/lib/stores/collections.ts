import { get, writable } from 'svelte/store';
import { msg } from '../i18n';
import { actionErrorText } from '../library/errors';
import { inWails } from '../services/backend';
import { getCollections, onCollectionsChanged, type LibraryCollection } from '../services/library';
import { subscriptions } from './listenFirst';
import { toast } from './toasts';

/** 'failed': the list could not be read; it is not the same as having no collections. */
export type CollectionsState = 'loading' | 'ready' | 'failed';

export const collections = writable<LibraryCollection[]>([]);
export const collectionsState = writable<CollectionsState>('loading');
export const collectionsLoadError = writable<unknown>(null);

// An event carries the newest list; an answer that started before it must not replace it.
let generation = 0;

export async function loadCollections(signal?: AbortSignal): Promise<boolean> {
  const started = generation;
  try {
    const loaded = await getCollections();
    if (!signal?.aborted && started === generation) {
      collections.set(loaded);
      collectionsState.set('ready');
      collectionsLoadError.set(null);
    }
    return true;
  } catch (err) {
    if (signal?.aborted || started !== generation) return true;
    collectionsState.set('failed');
    collectionsLoadError.set(err);
    return false;
  }
}

/** Subscribes first, then loads; never rejects. The answer is the disposer of the subscription. */
export async function initCollections(signal?: AbortSignal): Promise<() => void> {
  if (!inWails) {
    collectionsState.set('ready');
    return () => {};
  }
  const { track, dispose } = subscriptions(signal);
  track(onCollectionsChanged((list) => {
    generation += 1;
    collections.set(list);
    collectionsState.set('ready');
    collectionsLoadError.set(null);
  }));
  // Said once to the player wherever they are (Big Picture and the random pickers read collections
  // too); the desktop library row keeps the failure on screen with its Retry.
  if (!(await loadCollections(signal))) {
    toast(actionErrorText(get(collectionsLoadError), msg('games.collectionsLoadFailed')), 'danger');
  }
  return dispose;
}
