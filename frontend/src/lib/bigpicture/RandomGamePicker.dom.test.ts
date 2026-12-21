import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { LibraryGame } from '../services/library';
import { readFilters } from '../game/randomPick';
import { libraryGenres } from '../stores/genres';
import { libraryGames } from '../stores/library';
import { user } from '../testing/dom';
import RandomGamePicker from './components/RandomGamePicker.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

const installed = { id: 'g1', title: 'Hades', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe', lastPlayed: null, playtimeSeconds: 0 } as LibraryGame;
// A reel needs a second game to pass over: with one candidate the pick is shown at once.
const other = { ...installed, id: 'g3', title: 'Hollow Knight', executable: 'hk.exe' } as LibraryGame;
const removed = { id: 'g2', title: 'Celeste', uninstalled: true, installDir: '', executable: '', lastPlayed: null, playtimeSeconds: 0 } as LibraryGame;

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="random:${key}"]`);

function open(props: Partial<{ onlaunch: (id: string) => Promise<boolean>; ongame: (id: string) => void }> = {}) {
  const all = { onclose: vi.fn(), onlaunch: vi.fn(async () => true), ongame: vi.fn(), ...props };
  return { ...all, ...render(RandomGamePicker, { props: all }) };
}

// The picker keeps its filters in browser storage; the test's own holds them between its steps.
function storage(initial: Record<string, string> = {}) {
  const items = new Map(Object.entries(initial));
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
  });
}

beforeEach(() => {
  storage();
  document.documentElement.classList.add('no-anim');
});

afterEach(() => {
  document.documentElement.classList.remove('no-anim');
  libraryGames.set([]);
  libraryGenres.set({});
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Big Picture random game: the pick', () => {
  it('keeps a saved genre until every visible game has answered, and ignores it while unavailable', async () => {
    storage({ 'typhon.randomPick': JSON.stringify({ genre: 'Horror' }) });
    libraryGames.set([{ ...installed, canonicalGameId: 'a' }, { ...other, hidden: true, canonicalGameId: 'b' }]);
    libraryGenres.set({ b: ['Horror'] });
    open();
    expect(control('genre')).toBeNull();
    await user().click(control('spin')!);
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('Hades');
    expect(readFilters().genre).toBe('Horror');
    libraryGenres.set({ a: [] });
    await vi.waitFor(() => expect(readFilters().genre).toBe(''));
  });

  it('says that nothing fits and keeps the spin as the default', async () => {
    libraryGames.set([]);
    open();

    await user().click(control('spin')!);

    expect((await screen.findByRole('alert')).textContent).toContain(msg('games.randomEmpty'));
    expect(control('spin')?.hasAttribute('data-bp-default')).toBe(true);
    expect(control('play')).toBeNull();
  });

  it('shows the pick at once when motion is reduced, with Play as the default', async () => {
    libraryGames.set([installed]);
    open();

    await user().click(control('spin')!);

    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('Hades');
    expect(control('play')?.hasAttribute('data-bp-default')).toBe(true);
    expect(control('play')?.textContent).toContain(msg('games.randomPlay'));
  });

  it('runs the reel to its end with motion on, and offers Play only then', async () => {
    document.documentElement.classList.remove('no-anim');
    vi.useFakeTimers();
    libraryGames.set([installed, other]);
    open();

    await fireEvent.click(control('spin')!);
    expect(document.body.textContent).toContain(msg('games.randomSpinning'));
    expect(control('play')).toBeNull();

    await vi.runAllTimersAsync();
    expect(control('play')).not.toBeNull();
    expect(document.body.textContent).not.toContain(msg('games.randomSpinning'));
  });

  it('stops the reel when the picker is closed mid-spin', async () => {
    document.documentElement.classList.remove('no-anim');
    vi.useFakeTimers();
    libraryGames.set([installed, other]);
    const { unmount } = open();

    await fireEvent.click(control('spin')!);
    expect(vi.getTimerCount()).toBeGreaterThan(0);

    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});

describe('Big Picture random game: the launch', () => {
  it('holds Play while the launch waits, sends it once, and frees it after', async () => {
    const asked = deferred<boolean>();
    const onlaunch = vi.fn(() => asked.promise);
    libraryGames.set([installed]);
    open({ onlaunch });
    const keys = user();
    await keys.click(control('spin')!);

    await keys.click(control('play')!);
    expect(onlaunch).toHaveBeenCalledWith('g1');
    // The press stays on Play: a disabled button would drop focus to the page in Chromium.
    expect(control('play')?.getAttribute('aria-busy')).toBe('true');
    expect(control('play')?.disabled).toBe(false);
    expect(document.activeElement).toBe(control('play'));
    await fireEvent.click(control('play')!);
    expect(onlaunch).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('alert')).toBeNull();

    asked.resolve(false);
    await vi.waitFor(() => expect(control('play')?.hasAttribute('aria-busy')).toBe(false));
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says a refused launch in the picker and lets Play be pressed again', async () => {
    const onlaunch = vi
      .fn<(id: string) => Promise<boolean>>()
      .mockRejectedValueOnce(new Error('typhon:library.executable_missing: gone'))
      .mockResolvedValueOnce(true);
    libraryGames.set([installed]);
    open({ onlaunch });
    const keys = user();
    await keys.click(control('spin')!);

    await keys.click(control('play')!);
    expect((await screen.findByRole('alert')).textContent?.trim()).not.toBe('');
    expect(control('play')?.disabled).toBe(false);

    await keys.click(control('play')!);
    await vi.waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(onlaunch).toHaveBeenCalledTimes(2);
  });

  it('opens the page of a game that is not installed instead of launching it', async () => {
    storage({ 'typhon.randomPick': JSON.stringify({ source: 'all', collectionId: '', stale: false, genre: '' }) });
    const onlaunch = vi.fn(async () => true);
    const ongame = vi.fn();
    libraryGames.set([removed]);
    open({ onlaunch, ongame });
    const keys = user();
    expect(control('source')?.textContent).toContain(msg('games.randomSourceAll'));
    await keys.click(control('spin')!);

    expect(control('play')?.textContent).toContain(msg('games.randomOpen'));
    await keys.click(control('play')!);
    expect(ongame).toHaveBeenCalledWith('g2');
    expect(onlaunch).not.toHaveBeenCalled();
  });
});
