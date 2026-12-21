import { toCatalogGame } from '../catalog/wire';
import * as AppEvents from '../../../bindings/events';
import { get, writable, type Readable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import { ensureArt, getGameArt, isMetadataAvailable, type GameArt } from '../services/metadata';
import type { CatalogGame } from '../services/sources';
import { msg } from '../i18n';
import { metadataErrorText } from '../metadata/metadataErrors';
import { updateLibraryGenres } from './genres';
import { toast } from './toasts';

export const metadataAvailable = writable(false);
export const gameArt = writable<Record<string, GameArt>>({});
export const gameInfo = writable<Record<string, CatalogGame>>({});

// The backend leaves a game without art out of its answer, so `gameArt` alone cannot tell "no art" from
// "not asked yet". These are the ids a request has come back for (or failed for) and the ids an update
// event named; one without an entry in `gameArt` has no art for now. Updated after `gameArt`, so a game
// whose art arrives is never seen as answered without it.
const answered = writable<ReadonlySet<string>>(new Set());
export const artAnswered: Readable<ReadonlySet<string>> = { subscribe: answered.subscribe };

function markAnswered(ids: Iterable<string>) {
  answered.update((set) => {
    const fresh = [...ids].filter((id) => id && !set.has(id));
    return fresh.length === 0 ? set : new Set([...set, ...fresh]);
  });
}

const chunkSize = 48;
const retryDelay = 3000;
const retryAfter = 45000;
const maxIdleRounds = 5;

const pending = new Set<string>();
const taken = new Map<string, number>();
let pumping = false;

let artFailureShown = false;

export async function initMetadata(signal?: AbortSignal) {
  const { on, loadInto, dispose } = listenFirst(signal);
  const probe = async () => {
    try {
      await loadInto(isMetadataAvailable, metadataAvailable.set);
    } catch (err) {
      if (signal?.aborted) return;
      metadataAvailable.set(false);
      toast(metadataErrorText(err, msg('state.metadataCheckFailed')), 'danger');
    }
  };
  if (!inWails) {
    await probe();
    return dispose;
  }

  on(AppEvents.MetadataUpdated, (event) => {
    const view = event.data;
    const id = view.game?.id;
    if (!id) return;
    const game = toCatalogGame(view.game);
    updateLibraryGenres(game);
    gameInfo.update((map) => ({ ...map, [id]: game }));
    gameArt.update((map) => {
      if (!view.cover && !view.hero && !view.logo) {
        if (!(id in map)) return map;
        const next = { ...map };
        delete next[id];
        return next;
      }
      const art: GameArt = { cover: view.cover, hero: view.hero, heroIsPoster: view.heroIsPoster };
      if (view.logo) art.logo = view.logo;
      return { ...map, [id]: art };
    });
    markAnswered([id]);
    if (pending.size > 0) pump();
  });
  await probe();
  return dispose;
}

async function fetchArt(ids: string[]) {
  const known = get(gameArt);
  const missing = [...new Set(ids)].filter((id) => id && !(id in known));
  if (missing.length === 0) return;
  // Each metadata event replaces that game's info, even when it clears the
  // art. An older GetArt must not restore a previous match over the event.
  const before = get(gameInfo);
  const art = await getGameArt(missing);
  artFailureShown = false;
  const current = get(gameInfo);
  const fresh = Object.entries(art).filter(([id]) => before[id] === current[id]);
  if (fresh.length > 0) gameArt.update((map) => ({ ...map, ...Object.fromEntries(fresh) }));
  markAnswered(missing);
}

export async function loadArt(ids: string[]) {
  try {
    await fetchArt(ids);
  } catch (err) {
    // Nothing more comes for these games until they are asked again: a screen waiting on their art stops waiting.
    markAnswered(ids);
    if (artFailureShown) return;
    artFailureShown = true;
    toast(metadataErrorText(err, msg('state.metadataLoadFailed')), 'danger');
  }
}

export function requestArt(ids: string[]) {
  const known = get(gameArt);
  const now = Date.now();
  let added = false;
  for (const id of ids) {
    if (!id || pending.has(id)) continue;
    const attempt = taken.get(id);
    if (attempt !== undefined && (id in known || now - attempt < retryAfter)) continue;
    pending.add(id);
    added = true;
  }
  if (added || pending.size > 0) pump();
}

const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function pump() {
  if (pumping) return;
  pumping = true;
  let idleRounds = 0;
  try {
    while (pending.size > 0 && idleRounds < maxIdleRounds) {
      const chunk = [...pending].slice(0, chunkSize);
      await fetchArt(chunk);
      const accepted = await ensureArt(chunk);
      const now = Date.now();
      for (const id of accepted) {
        pending.delete(id);
        taken.set(id, now);
      }
      if (accepted.length === chunk.length) {
        idleRounds = 0;
        continue;
      }
      idleRounds += 1;
      await wait(retryDelay);
    }
  } catch (err) {
    const now = Date.now();
    for (const id of pending) taken.set(id, now);
    markAnswered(pending);
    pending.clear();
    if (!artFailureShown) {
      artFailureShown = true;
      toast(metadataErrorText(err, msg('state.metadataLoadFailed')), 'danger');
    }
  } finally {
    pumping = false;
  }
}
