import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { CloudStatus } from '../services/cloudsaves';
import { cloudStatus } from '../stores/cloudsaves';
import type { LibraryGame } from '../services/library';
import { libraryGames } from '../stores/library';
import { user } from '../testing/dom';
import HomePage from './components/HomePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => (resolve = res));
  return { promise, resolve };
}

let app: HTMLDivElement;

beforeEach(() => {
  // Let focusControl see visible buttons. jsdom has no layout of its own.
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(() => [{}] as unknown as DOMRectList);
  app = document.createElement('div');
  document.body.append(app);
  libraryGames.set([{ id: 'g1', title: 'Hades', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe', lastPlayed: '2026-11-01T10:00:00Z', playtimeSeconds: 0 } as LibraryGame]);
});

afterEach(() => {
  vi.restoreAllMocks();
  app.remove();
  libraryGames.set([]);
  cloudStatus.set(null);
});

const playButton = () => document.querySelector<HTMLButtonElement>('[data-bp-focus="home-play"]');

it('keeps the full save conflict label on a narrow card', () => {
  cloudStatus.set({ enabled: true, signedIn: true, games: [{ gameId: 'g1', state: 'conflict' }] } as CloudStatus);
  render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch: vi.fn() } });
  const warning = app.querySelector('[data-game-id="g1"] .game-title .badge.plain.wrap');
  expect(warning?.textContent?.trim()).toBe(msg('ui.liveIslandSaveConflict'));
});

// The launch Big Picture hands the page waits while a question (the save conflict) is open.
describe('Big Picture home page: a launch that waits on a question', () => {
  it('shows no error while the launch waits, and after it was given up Play works again', async () => {
    const asked = deferred<boolean>();
    const onlaunch = vi.fn().mockReturnValueOnce(asked.promise).mockReturnValueOnce(new Promise(() => {}));
    render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch } });
    const keys = user();
    await vi.waitFor(() => expect(playButton()).not.toBeNull());

    await keys.click(playButton()!);
    expect(onlaunch).toHaveBeenCalledWith('g1');
    expect(screen.queryByRole('alert')).toBeNull();

    asked.resolve(false);
    await vi.waitFor(() => expect(playButton()).toHaveProperty('disabled', false));
    expect(screen.queryByRole('alert')).toBeNull();

    await keys.click(playButton()!);
    expect(onlaunch).toHaveBeenCalledTimes(2);
  });

  // The shell answers a launch only once the game shows up as running (or its start window ends):
  // Play stays busy, focused and refusing repeats for that whole time.
  it('keeps Play focused and busy while the launch waits, and refuses a repeat press', async () => {
    const shown = deferred<boolean>();
    const onlaunch = vi.fn(() => shown.promise);
    render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch } });
    const keys = user();
    await vi.waitFor(() => expect(playButton()).not.toBeNull());
    playButton()!.focus();

    await keys.keyboard('{Enter}');
    expect(playButton()!.getAttribute('aria-busy')).toBe('true');
    expect(playButton()!.disabled).toBe(false);
    expect(playButton()!.textContent?.trim()).toBe(msg('bp.starting'));
    expect(document.activeElement).toBe(playButton());
    await keys.keyboard('{Enter}');
    expect(onlaunch).toHaveBeenCalledTimes(1);

    shown.resolve(true);
    await vi.waitFor(() => expect(playButton()!.hasAttribute('aria-busy')).toBe(false));
    expect(document.activeElement).toBe(playButton());
  });

  it('leaves focus on Details if the player moved there before the answer', async () => {
    const shown = deferred<boolean>();
    render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch: () => shown.promise } });
    await user().click(playButton()!);
    const details = screen.getByRole('button', { name: msg('bp.details') });
    details.focus();
    shown.resolve(false);
    await vi.waitFor(() => expect(playButton()!.hasAttribute('aria-busy')).toBe(false));
    expect(document.activeElement).toBe(details);
  });

  it('shows a conflict that held the launch back again in its own words', async () => {
    const onlaunch = vi.fn(async () => {
      throw new Error('typhon:cloud.conflict_unresolved: diverged');
    });
    render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch } });
    await vi.waitFor(() => expect(playButton()).not.toBeNull());

    await user().click(playButton()!);

    expect((await screen.findByRole('alert')).textContent?.trim()).toBe(msg('cloud.conflict_unresolved'));
  });

  // A library clause alone does not say what failed: the launch is said first.
  it('says a refused launch with its action, then the reason', async () => {
    const onlaunch = vi.fn(async () => {
      throw new Error('typhon:library.executable_missing: gone');
    });
    render(HomePage, { target: app, props: { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch } });
    await vi.waitFor(() => expect(playButton()).not.toBeNull());

    await user().click(playButton()!);

    const said = msg('common.failedReason', { action: msg('games.errorPlayFailed'), reason: msg('library.executable_missing') });
    expect((await screen.findByRole('alert')).textContent?.trim()).toBe(said);
  });
});
