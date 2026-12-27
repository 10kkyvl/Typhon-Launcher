import { get } from 'svelte/store';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getCatalogGames, type CatalogGame } from '../services/sources';

vi.mock('../services/sources', () => ({ getCatalogGames: vi.fn() }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));

beforeEach(() => {
  vi.resetModules();
  vi.mocked(getCatalogGames).mockReset();
});

describe('library genre answers', () => {
  it('matches redirects, and both a missing game and a game without genres answer with an empty list', async () => {
    const store = await import('./genres');
    vi.mocked(getCatalogGames).mockResolvedValue([
      { id: 'a', aliasIds: ['old-a'], genres: ['Action'] },
      { id: 'b' },
    ] as CatalogGame[]);
    const ids = ['old-a', 'b', 'gone', 'a', 'a', ''];
    await Promise.all([store.requestLibraryGenres(ids), store.requestLibraryGenres(ids)]);
    await store.requestLibraryGenres(ids);
    expect(getCatalogGames).toHaveBeenCalledExactlyOnceWith(['old-a', 'b', 'gone', 'a']);
    expect(get(store.libraryGenres)).toEqual({ 'old-a': ['Action'], b: [], gone: [], a: ['Action'] });
    expect(get(store.genreFailures).size).toBe(0);
  });

  it('distinguishes a failed batch and retries only failed ids once, even before the automatic cooldown', async () => {
    const store = await import('./genres');
    const problem = new Error('offline');
    vi.mocked(getCatalogGames).mockRejectedValueOnce(problem).mockResolvedValue([]);
    await store.requestLibraryGenres(['a']);
    await store.requestLibraryGenres(['a', 'b']);
    expect(get(store.genreFailures).get('a')).toBe(problem);
    expect(get(store.libraryGenres)).toEqual({ b: [] });
    expect(getCatalogGames).toHaveBeenLastCalledWith(['b']);
    await Promise.all([store.retryLibraryGenres(['a', 'b']), store.retryLibraryGenres(['a'])]);
    expect(getCatalogGames).toHaveBeenCalledTimes(3);
    expect(getCatalogGames).toHaveBeenLastCalledWith(['a']);
    expect(get(store.genreFailures).size).toBe(0);
    expect(get(store.libraryGenres)).toEqual({ a: [], b: [] });
  });

  it.each(['success', 'failure'])('keeps updated metadata over a slower batch %s', async (answer) => {
    const store = await import('./genres');
    vi.mocked(getCatalogGames).mockImplementation(async () => {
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
