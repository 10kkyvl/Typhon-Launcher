// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames, runningGames } from '../stores/library';
import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { stopGame, type LibraryGame } from '../services/library';
import { user } from '../testing/dom';
import HomePage from './components/HomePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  stopGame: vi.fn(),
}));

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  document.body.append(app);
  libraryGames.set([{ id: 'g1', title: 'Hades', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe', lastPlayed: '2026-11-01T10:00:00Z', playtimeSeconds: 0 } as LibraryGame]);
  runningGames.set(new Set(['g1']));
});

afterEach(() => {
  app.remove();
  libraryGames.set([]);
  runningGames.set(new Set());
  vi.mocked(stopGame).mockReset();
});

const playButton = () => document.querySelector<HTMLButtonElement>('[data-bp-focus="home-play"]');

function renderHome() {
  const ongame = vi.fn();
  const onlaunch = vi.fn(async () => true);
  render(HomePage, { target: app, props: { ongame, oncatalog: vi.fn(), onlaunch } });
  return { ongame, onlaunch };
}

describe('Big Picture home page: Stop on a running game', () => {
  it('stops the game, stays on the home page and keeps Stop focused and busy while it stops', async () => {
    const stopped = deferred<void>();
    vi.mocked(stopGame).mockReturnValueOnce(stopped.promise);
    const { ongame, onlaunch } = renderHome();
    await vi.waitFor(() => expect(playButton()?.textContent?.trim()).toBe(msg('ui.stop')));
    playButton()!.focus();
    const keys = user();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');

    expect(stopGame).toHaveBeenCalledTimes(1);
    expect(stopGame).toHaveBeenCalledWith('g1');
    expect(ongame).not.toHaveBeenCalled();
    expect(onlaunch).not.toHaveBeenCalled();
    expect(playButton()!.getAttribute('aria-busy')).toBe('true');
    expect(playButton()!.hasAttribute('disabled')).toBe(false);
    expect(playButton()!.textContent?.trim()).toBe(msg('ui.stop'));
    expect(document.activeElement).toBe(playButton());

    stopped.resolve();
    runningGames.set(new Set());
    await vi.waitFor(() => expect(playButton()!.hasAttribute('aria-busy')).toBe(false));
    expect(playButton()!.textContent?.trim()).toBe(msg('ui.play'));
    expect(document.activeElement).toBe(playButton());
  });

  it('says a stop that failed', async () => {
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('denied'));
    renderHome();
    await vi.waitFor(() => expect(playButton()?.textContent?.trim()).toBe(msg('ui.stop')));

    await user().click(playButton()!);

    expect((await screen.findByRole('alert')).textContent?.trim()).toBe(msg('games.errorStopFailed'));
  });
});
