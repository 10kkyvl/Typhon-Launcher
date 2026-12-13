/**
 * The library's view choices. Grid or list and the sort stay across restarts (localStorage); the
 * filter, source, status, collection and search stay for the session (sessionStorage), so opening a
 * game and coming back finds them as they were. A field this build does not know (an earlier build's
 * `heroHidden`) is dropped when read. Browser storage holds
 * these per-viewer conveniences only: it may throw or be missing, and then the choices live in memory.
 */
import type { LibraryFilter } from '../library/filters';
import { LIBRARY_SORTS, type LibrarySort } from '../library/query';
import { sourceOrder, type GameSource } from '../library/source';
import { STATUS_FILTERS, type StatusFilter } from '../library/statuses';
import { oneOf, storedValue } from '../utils/storedValue';

export interface LibraryChoices {
  filter: LibraryFilter;
  source: GameSource | 'all';
  status: StatusFilter;
  /** The id of the selected collection, '' for none. */
  collection: string;
  search: string;
}

export const DEFAULT_CHOICES: Readonly<LibraryChoices> = Object.freeze({
  filter: 'all',
  source: 'all',
  status: 'all',
  collection: '',
  search: '',
});

/** The filters the desktop page offers; a stored one it does not offer falls back to "All". */
const FILTERS: readonly LibraryFilter[] = ['all', 'installed', 'recent', 'favorites', 'hidden', 'watched'];
const MAX_TEXT = 200;

function text(value: unknown): string {
  return typeof value === 'string' && value.length <= MAX_TEXT ? value : '';
}

function parseChoices(raw: unknown): LibraryChoices {
  const stored = raw !== null && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  return {
    filter: oneOf(FILTERS, stored.filter, DEFAULT_CHOICES.filter),
    source: oneOf<GameSource | 'all'>(['all', ...sourceOrder], stored.source, DEFAULT_CHOICES.source),
    status: oneOf(STATUS_FILTERS, stored.status, DEFAULT_CHOICES.status),
    collection: text(stored.collection),
    search: text(stored.search),
  };
}

export const libraryChoices = storedValue('sessionStorage', 'typhon:library:choices', parseChoices);

export const librarySort = storedValue<LibrarySort>('localStorage', 'typhon:library:sort', (raw) => oneOf(LIBRARY_SORTS, raw, 'title'));
