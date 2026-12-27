import { screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { addCatalogGame, setFavorite, setStatus, stopGame, type LibraryGame } from '../services/library';
import { libraryGames, runningGames } from '../stores/library';
import { toasts } from '../stores/toasts';
import { renderDom } from '../testing/dom';
import GamePage from './components/GamePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/library', async (original) => ({
  ...(await original<typeof import('../services/library')>()),
  addCatalogGame: vi.fn(), setFavorite: vi.fn(), setStatus: vi.fn(), stopGame: vi.fn(),
}));
vi.mock('../services/metadata', async (original) => ({
  ...(await original<typeof import('../services/metadata')>()),
  getMetadataView: vi.fn(async () => { throw new Error('offline'); }),
}));
vi.mock('../services/sources', async (original) => ({
  ...(await original<typeof import('../services/sources')>()),
  getCatalogGame: vi.fn(async () => ({ id: 'c1', title: 'Waves', coverUrl: 'cover.jpg' })),
  getReleasesForGame: vi.fn(async () => []),
}));

const game = { id: 'g1', canonicalGameId: 'c1', title: 'Waves', executable: 'play.exe', installDir: '/example' } as LibraryGame;
const button = (id: string) => document.querySelector<HTMLButtonElement>('[data-bp-focus="game:' + id + '"]')!;
const detailsError = () => screen.getByText(msg('bp.game.loadFailed'));

async function show(installed = true) {
  vi.spyOn(Element.prototype, 'getClientRects').mockReturnValue([{}] as unknown as DOMRectList);
  if (installed) libraryGames.set([game]);
  const view = renderDom(GamePage, {
    id: 'c1', onback: vi.fn(), ondownloads: vi.fn(), onlaunch: vi.fn(async () => false), requestText: vi.fn(async () => null),
  });
  await screen.findByText(msg('bp.game.loadFailed'));
  return view;
}

afterEach(() => {
  libraryGames.set([]);
  runningGames.set(new Set());
  toasts.set([]);
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe('Big Picture game actions with an independent metadata failure', () => {
  it('uses the catalog id once per add, clears its own failure on retry and follows the library', async () => {
    const add = Promise.withResolvers<LibraryGame>();
    vi.mocked(addCatalogGame).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(add.promise);
    const { user } = await show(false);
    await user.click(button('add-library'));
    expect(screen.getByText(msg('bp.game.installAddError'))).toBeTruthy();
    await user.click(button('add-library'));
    await user.click(button('add-library'));
    expect(button('add-library').getAttribute('aria-busy')).toBe('true');
    expect(addCatalogGame).toHaveBeenCalledTimes(2);
    expect(addCatalogGame).toHaveBeenLastCalledWith('c1', 'Waves', 'cover.jpg');
    add.resolve(game);
    libraryGames.set([game]);
    await tick();
    expect(button('add-library')).toBeNull();
    expect(button('favorite')).toBeTruthy();
    expect(screen.queryByText(msg('bp.game.installAddError'))).toBeNull();
    expect(detailsError()).toBeTruthy();
  });

  it('uses the local id and confirmed favorite state across an error, add and removal', async () => {
    const favorite = { ...game, favorite: true };
    vi.mocked(setFavorite).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(favorite).mockResolvedValueOnce(game);
    const { user } = await show();
    const fav = button('favorite');
    await user.click(fav);
    expect(screen.getByText(msg('bp.game.favoriteError'))).toBeTruthy();
    expect(fav.getAttribute('aria-pressed')).toBe('false');
    await user.click(fav);
    libraryGames.set([favorite]);
    await tick();
    expect(fav.getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByText(msg('bp.game.favoriteError'))).toBeNull();
    await user.click(fav);
    expect(vi.mocked(setFavorite).mock.calls).toEqual([['g1', true], ['g1', true], ['g1', false]]);
    expect(detailsError()).toBeTruthy();
  });

  it('keeps a failed status change in its dialog, retries and returns focus to Status', async () => {
    vi.mocked(setStatus).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(game);
    const { user } = await show();
    const trigger = button('status');
    await user.click(trigger);
    await user.click(button('dialog:status:playing'));
    expect(screen.getByRole('dialog').contains(screen.getByText(msg('bp.game.statusError')))).toBe(true);
    await user.click(button('dialog:status:none'));
    expect(vi.mocked(setStatus).mock.calls).toEqual([['g1', 'playing'], ['g1', '']]);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(detailsError()).toBeTruthy();
  });

  it('stops only after confirmation, supports cancellation and retries an error in place', async () => {
    runningGames.set(new Set(['g1']));
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
    const { user } = await show();
    const stop = button('play-toggle');
    await user.click(stop);
    await user.click(button('dialog:stop-cancel'));
    expect(stopGame).not.toHaveBeenCalled();
    await user.click(stop);
    await user.click(button('dialog:stop-confirm'));
    expect(screen.getByRole('dialog').contains(screen.getByText(msg('bp.game.stopFailed')))).toBe(true);
    await user.click(button('dialog:stop-confirm'));
    expect(stopGame).toHaveBeenCalledTimes(2);
    expect(stopGame).toHaveBeenLastCalledWith('g1');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(stop);
    expect(detailsError()).toBeTruthy();
  });

  it('reports a late stop failure outside a reopened confirmation', async () => {
    runningGames.set(new Set(['g1']));
    const stop = Promise.withResolvers<void>();
    vi.mocked(stopGame).mockReturnValueOnce(stop.promise);
    const { user } = await show();
    await user.click(button('play-toggle'));
    await user.click(button('dialog:stop-confirm'));
    await user.click(button('dialog:stop-close'));
    await user.click(button('play-toggle'));
    stop.reject(new Error('late'));
    await vi.waitFor(() => expect(get(toasts).at(-1)?.message).toContain(game.title));
    expect(screen.queryByText(msg('bp.game.stopFailed'))).toBeNull();
    expect(document.activeElement).toBe(button('dialog:stop-close'));
  });

  it.each(['favorite', 'add-library'])('names the game on a late %s failure after leaving the page', async (action) => {
    const save = Promise.withResolvers<LibraryGame>();
    const send = action === 'favorite' ? setFavorite : addCatalogGame;
    vi.mocked(send).mockReturnValueOnce(save.promise);
    const { user, unmount } = await show(action === 'favorite');
    await user.click(button(action));
    expect(send).toHaveBeenCalledOnce();
    await unmount();
    save.reject(new Error('late'));
    await vi.waitFor(() => expect(get(toasts).at(-1)?.message).toContain(game.title));
  });

  it.each([true, false])('keeps a late status result out of the next dialog (success %s)', async (ok) => {
    runningGames.set(new Set(['g1']));
    const save = Promise.withResolvers<LibraryGame>();
    vi.mocked(setStatus).mockReturnValueOnce(save.promise);
    const { user } = await show();
    await user.click(button('status'));
    await user.click(button('dialog:status:playing'));
    expect(button('dialog:status:playing').getAttribute('aria-busy')).toBe('true');
    await user.click(button('dialog:status-close'));
    await user.click(button('play-toggle'));
    const close = button('dialog:stop-close');
    expect(document.activeElement).toBe(close);
    if (ok) save.resolve(game);
    else save.reject(new Error('late'));
    await save.promise.catch(() => {});
    await tick();
    expect(button('dialog:stop-close')).toBe(close);
    expect(document.activeElement).toBe(close);
    expect(screen.queryByText(msg('bp.game.statusError'))).toBeNull();
    if (!ok) expect(get(toasts).at(-1)?.message).toContain(game.title);
  });
});
