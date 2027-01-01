import { get } from 'svelte/store';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getCatalogGenres, type CatalogGame } from '../services/sources';

vi.mock('../services/sources', () => ({ getCatalogGenres: vi.fn() }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));

beforeEach(() => {
  vi.resetModules();
  vi.mocked(getCatalogGenres).mockReset();
});

describe('library genre answers', () => {
  it('matches redirects, and both a missing game and a game without genres answer with an empty list', async () => {
    const store = await import('./genres');
    vi.mocked(getCatalogGenres).mockResolvedValue([
      { id: 'a', aliasIds: ['old-a'], genres: ['Action'] },
      { id: 'b' },
    ] as CatalogGame[]);
    const ids = ['old-a', 'b', 'gone', 'a', 'a', ''];
    await Promise.all([store.requestLibraryGenres(ids), store.requestLibraryGenres(ids)]);
    await store.requestLibraryGenres(ids);
    expect(getCatalogGenres).toHaveBeenCalledExactlyOnceWith(['old-a', 'b', 'gone', 'a']);
    expect(get(store.libraryGenres)).toEqual({ 'old-a': ['Action'], b: [], gone: [], a: ['Action'] });
    expect(get(store.genreFailures).size).toBe(0);
  });

  it('distinguishes a failed batch and retries only failed ids once, even before the automatic cooldown', async () => {
    const store = await import('./genres');
    const problem = new Error('offline');
    vi.mocked(getCatalogGenres).mockRejectedValueOnce(problem).mockResolvedValue([]);
    await store.requestLibraryGenres(['a']);
    await store.requestLibraryGenres(['a', 'b']);
    expect(get(store.genreFailures).get('a')).toBe(problem);
    expect(get(store.libraryGenres)).toEqual({ b: [] });
    expect(getCatalogGenres).toHaveBeenLastCalledWith(['b']);
    await Promise.all([store.retryLibraryGenres(['a', 'b']), store.retryLibraryGenres(['a'])]);
    expect(getCatalogGenres).toHaveBeenCalledTimes(3);
    expect(getCatalogGenres).toHaveBeenLastCalledWith(['a']);
    expect(get(store.genreFailures).size).toBe(0);
    expect(get(store.libraryGenres)).toEqual({ a: [], b: [] });
  });

  it.each(['success', 'failure'])('keeps updated metadata over a slower batch %s', async (answer) => {
    const store = await import('./genres');
    vi.mocked(getCatalogGenres).mockImplementation(async () => {
      store.updateLibraryGenres({ id: 'new', aliasIds: ['a'], genres: ['Action'] });
      if (answer === 'failure') throw new Error('offline');
      return [];
    });
    await store.requestLibraryGenres(['a']);
    expect(get(store.libraryGenres)).toEqual({ a: ['Action'] });
    expect(get(store.genreFailures).size).toBe(0);
    store.updateLibraryGenres({ id: 'new', genres: ['Indie'] });
    expect(get(store.libraryGenres)).toEqual({ a: ['Indie'] });
  });
});
