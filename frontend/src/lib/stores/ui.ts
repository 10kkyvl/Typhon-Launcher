import { derived, writable, type Readable } from 'svelte/store';
import { DENSITY_PAGE, DENSITY_SPACE } from '../theme/validate';
import { oneOf, storedValue } from '../utils/storedValue';

export const libraryView = storedValue<'grid' | 'list'>('localStorage', 'typhon:library:view', (raw) => (raw === 'list' ? 'list' : 'grid'));
export const catalogView = writable<'grid' | 'list'>('grid');
export const installedView = writable<'list' | 'grid'>('list');
export const friendsView = writable<'list' | 'grid'>('list');

export const COVER_SIZES = ['small', 'medium', 'large'] as const;
export type CoverSize = (typeof COVER_SIZES)[number];

/**
 * The narrowest card of a cover grid against the launcher's own ("medium"), at each of the grid's width
 * steps: as the prototype's 15.2, 17.2 and 20rem relate. The grids read it as `--cover-scale`.
 */
export const COVER_SCALE: Readonly<Record<CoverSize, number>> = { small: 0.884, medium: 1, large: 1.163 };

export const DENSITIES = ['comfortable', 'compact'] as const;
export type Density = (typeof DENSITIES)[number];

/**
 * The factors a density puts on the theme's spaces and page edge (theme/apply.ts `densityScaled`).
 * Compact gives the built-in values the prototype's numbers: spaces at 0.85, the page edge 3.2 to 2.4rem.
 */
export const DENSITY_FACTORS: Readonly<Record<Density, { space: number; page: number }>> = {
  comfortable: { space: 1, page: 1 },
  compact: { space: 0.85, page: 0.75 },
};

// This device's view choices, as the grid or list of the library: no settings file, no Go.
export const coverSize = storedValue<CoverSize>('localStorage', 'typhon:view:covers', (raw) => oneOf(COVER_SIZES, raw, 'medium'));
export const density = storedValue<Density>('localStorage', 'typhon:view:density', (raw) => oneOf(DENSITIES, raw, 'comfortable'));

function setFactor(root: HTMLElement, name: string, value: number) {
  if (value === 1) root.style.removeProperty(name);
  else root.style.setProperty(name, String(value));
}

/**
 * Puts the view choices on the document and keeps them there until the disposer runs (main.ts, before
 * the first paint). Density rests while Big Picture is on: its own sizes are pinned on its root, and
 * what it mounts beside that root or portals onto the page reads the root's.
 */
export function initViewChoices(bigPicture: Readable<boolean>): () => void {
  const root = document.documentElement;
  const offs = [
    coverSize.subscribe((size) => root.style.setProperty('--cover-scale', String(COVER_SCALE[size]))),
    derived([density, bigPicture], ([chosen, big]) => DENSITY_FACTORS[big ? 'comfortable' : chosen]).subscribe((factors) => {
      setFactor(root, DENSITY_SPACE, factors.space);
      setFactor(root, DENSITY_PAGE, factors.page);
    }),
  ];
  return () => {
    offs.forEach((off) => off());
    for (const name of ['--cover-scale', DENSITY_SPACE, DENSITY_PAGE]) root.style.removeProperty(name);
  };
}
