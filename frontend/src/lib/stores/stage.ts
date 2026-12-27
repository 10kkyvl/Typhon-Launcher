import { derived, get, writable, type Readable } from 'svelte/store';
import { wideArt, type WideArt } from '../backdrop/source';
import type { LibraryGame } from '../services/library';
import type { GameArt } from '../services/metadata';
import { libraryGames } from './library';
import { artAnswered, gameArt } from './metadata';

/**
 * The stage: the focused game's wide art, sharp, across the top of the window behind the top bar, the
 * sidebar island and the screen's own header (ShellBackdrop draws it). A screen puts its game there by a
 * claim, the way it claims the backdrop (stores/ambient.ts); unlike the backdrop the stage has no memory:
 * with no live claim it is empty.
 */

interface Claim {
  id: string;
  fallback: string;
}

let claims: Claim[] = [];
const claimed = writable<Claim | null>(null);

/** The game of the newest live claim; null when no screen stands on the stage. */
export const stageGame: Readable<string | null> = derived(claimed, (claim) => claim?.id ?? null);

/**
 * Puts `gameId` on the stage while the claim is live, the newest live claim winning over older ones. The
 * caller calls the returned release once it stops showing the game, usually as an effect's cleanup:
 * `$effect(() => claimStage(id))`. A release removes only its own claim, in any order and at most once;
 * it is published after the current task, so one screen giving way to the next never empties the stage
 * in between. `null` claims nothing and leaves other claims alone. The page can already have a wide
 * picture from its metadata while the catalog's art requests are still queued.
 */
export function claimStage(gameId: string | null, fallback = ''): () => void {
  if (!gameId) return () => {};
  const claim = { id: gameId, fallback };
  claims = [...claims, claim];
  claimed.set(claim);
  return () => {
    const before = claims.length;
    claims = claims.filter((entry) => entry !== claim);
    if (claims.length === before) return;
    queueMicrotask(() => {
      const next = claims.at(-1) ?? null;
      if (get(claimed) !== next) claimed.set(next);
    });
  };
}

const scrolled = writable(0);

/** How far the page under the stage is scrolled, px, as the page will settle (utils/scrollmemory.ts). */
export const stageScroll: Readable<number> = { subscribe: scrolled.subscribe };

/** The shell's page scroller reports its position here to fade the stage in place. */
export function setStageScroll(top: number): void {
  scrolled.set(top);
}

// Pictures the stage could not load this session: their games have no wide art to stand on.
const failed = writable<ReadonlySet<string>>(new Set());

/** The stage could not load `src`: the game it belongs to is answered "no wide art" from now on. */
export function stagePictureFailed(src: string): void {
  failed.update((set) => (set.has(src) ? set : new Set([...set, src])));
}

function answer(
  id: string,
  games: readonly LibraryGame[],
  art: Readonly<Record<string, GameArt>>,
  heard: ReadonlySet<string>,
  broken: ReadonlySet<string>,
  fallback: string,
): WideArt {
  const wide = wideArt(id, games, art, heard);
  if (wide.state === 'unknown' && fallback) return broken.has(fallback) ? { state: 'no' } : { state: 'yes', src: fallback };
  return wide.state === 'yes' && broken.has(wide.src) ? { state: 'no' } : wide;
}

/**
 * Whether `gameId` has wide art the stage can show: yes (with the picture), no (a poster, no hero, no
 * art in the backend's answer or the request failed, a picture that failed to load) or not known yet
 * (not asked or not answered yet; the stage asks for the art of a game it stands). A screen whose game
 * has none shows its cover itself; its claim still stands and the stage stays empty. A "no" from the
 * backend's answer turns to "yes" if art it went to fetch arrives later.
 */
export function stageWide(gameId: string, fallback = ''): Readable<WideArt> {
  return derived([libraryGames, gameArt, artAnswered, failed], ([games, art, heard, broken]) =>
    answer(gameId, games, art, heard, broken, fallback),
  );
}

/** What the stage draws: the staged game and its wide picture ('' when it has none); null with no claim. */
export const stagePicture: Readable<{ id: string; src: string } | null> = derived(
  [claimed, libraryGames, gameArt, artAnswered, failed],
  ([claim, games, art, heard, broken]) => {
    if (!claim) return null;
    const { id, fallback } = claim;
    const wide = answer(id, games, art, heard, broken, fallback);
    return { id, src: wide.state === 'yes' ? wide.src : '' };
  },
);
