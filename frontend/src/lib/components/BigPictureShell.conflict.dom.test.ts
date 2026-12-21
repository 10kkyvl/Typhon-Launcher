import { render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { CloudStatus } from '../services/cloudsaves';
import type { LibraryGame } from '../services/library';
import { closeCloudConflict, cloudStatus } from '../stores/cloudsaves';
import { libraryGames, runningGames } from '../stores/library';
import { liveIsland, liveIslandMessages } from '../stores/liveIsland';
import { dismissToast, toasts } from '../stores/toasts';
import { user } from '../testing/dom';
import BigPictureHarness from '../testing/BigPictureHarness.svelte';
import IslandShellHarness from '../testing/IslandShellHarness.svelte';

const { play, status, resolve, allow } = vi.hoisted(() => ({ play: vi.fn(), status: vi.fn(), resolve: vi.fn(), allow: vi.fn() }));

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('../../../bindings/typhon/internal/library', () => ({ Service: { PlayGame: play, GetGames: vi.fn(async () => []) } }));
vi.mock('../../../bindings/typhon/internal/cloudsaves', () => ({ Service: { Status: status, ResolveConflict: resolve, AllowLaunchOnce: allow } }));
vi.mock('../../../bindings/typhon/internal/metadata', () => ({ Service: { SetLanguage: vi.fn(async () => {}) } }));
vi.mock('../bigpicture/components/HomePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/LibraryPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/CatalogPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/GamePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/DownloadsPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/SettingsPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/ProfilePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/SocialPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));

const conflicted = (): CloudStatus => ({
  enabled: true,
  signedIn: true,
  usedBytes: 0,
  quotaBytes: 0,
  maxBytes: 0,
  error: '',
  games: [
    {
      gameId: 'game-1',
      state: 'conflict',
      code: '',
      message: '',
      at: '',
      syncedAt: '',
      conflict: { localDigest: 'a', localUpdatedAt: '2026-11-01T10:00:00Z', localSize: 10, remoteDigest: 'b', remoteUpdatedAt: '2026-11-02T10:00:00Z', remoteSize: 20, remoteDevice: 'Deck' },
    },
  ],
});

let app: HTMLDivElement;
let pad: { id: string; index: number; mapping: string; connected: boolean; axes: number[]; buttons: { pressed: boolean; value: number }[] };

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(() => [{}] as unknown as DOMRectList);
  pad = { id: 'Xbox Wireless Controller', index: 0, mapping: 'standard', connected: true, axes: [0, 0, 0, 0], buttons: Array.from({ length: 16 }, () => ({ pressed: false, value: 0 })) };
  Object.defineProperty(navigator, 'getGamepads', { value: () => [pad], configurable: true });
  libraryGames.set([{ id: 'game-1', title: 'Hades' } as LibraryGame]);
  status.mockResolvedValue(conflicted());
});

afterEach(() => {
  closeCloudConflict();
  cloudStatus.set(null);
  libraryGames.set([]);
  runningGames.set(new Set());
  toasts.set([]);
  liveIsland.clear();
  app.remove();
  play.mockReset();
  status.mockReset();
  resolve.mockReset();
  allow.mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, 'getGamepads');
});

// jsdom gives even a visible button an empty rectangle. The menu places
// the conflict rows across both columns, directly above Resume.
function layOutChoices(menu: HTMLElement) {
  for (const [index, button] of within(menu).getAllByRole('button').entries()) {
    vi.spyOn(button, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, index * 80, 400, 60));
  }
}

async function press(button: number) {
  pad.buttons[button] = { pressed: true, value: 1 };
  await new Promise((done) => requestAnimationFrame(done));
  await new Promise((done) => requestAnimationFrame(done));
  pad.buttons[button] = { pressed: false, value: 0 };
  await new Promise((done) => requestAnimationFrame(done));
  await new Promise((done) => requestAnimationFrame(done));
}

// The page's Play goes through the shell's session to the real launch; the binding refuses it.
async function launchToConflict(how: 'keyboard' | 'gamepad') {
  render(BigPictureHarness, { target: app });
  const playButton = await screen.findByRole('button', { name: 'Play' });
  await vi.waitFor(() => expect(document.activeElement).toBe(playButton));
  const keys = user();
  if (how === 'keyboard') await keys.keyboard('{Enter}');
  else await press(0);
  const dialog = await screen.findByRole('dialog', { name: msg('cloudsaves.conflictTitle') });
  await within(dialog).findByText(`${msg('cloudsaves.conflictDevice')}: Deck`);
  const answer = () => document.querySelector('[data-big-picture] output')?.textContent ?? '';
  return { keys, playButton, dialog, answer };
}

describe('a launch held back by a save conflict in Big Picture', () => {
  it('opens the conflict dialog over the shell; the page shows no error while it is open', async () => {
    play.mockRejectedValue(new Error('typhon:cloud.conflict_unresolved: diverged'));
    const { dialog, answer } = await launchToConflict('keyboard');

    expect((document.querySelector('[data-big-picture]') as HTMLElement).contains(dialog)).toBe(false);
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
    expect(answer()).toBe('');
    expect(play).toHaveBeenCalledTimes(1);
  });

  it('keyboard: Escape gives the launch up, focus returns to Play, and the same game can be launched again', async () => {
    play.mockRejectedValue(new Error('typhon:cloud.conflict_unresolved: diverged'));
    const { keys, playButton, answer } = await launchToConflict('keyboard');

    await keys.keyboard('{Escape}');

    expect(screen.queryByRole('dialog')).toBeNull();
    await vi.waitFor(() => expect(answer()).toBe('false'));
    expect(document.activeElement).toBe(playButton);
    expect(get(toasts)).toEqual([]);

    await keys.keyboard('{Enter}');
    expect(await screen.findByRole('dialog', { name: msg('cloudsaves.conflictTitle') })).toBeTruthy();
    expect(play).toHaveBeenCalledTimes(2);
  });

  it('gamepad: B gives the launch up', async () => {
    play.mockRejectedValue(new Error('typhon:cloud.conflict_unresolved: diverged'));
    const { dialog, answer } = await launchToConflict('gamepad');
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));

    await press(1);

    expect(screen.queryByRole('dialog')).toBeNull();
    await vi.waitFor(() => expect(answer()).toBe('false'));
  });

  it('gamepad: moves between the two copies without choosing and leaves the group vertically', async () => {
    play.mockRejectedValue(new Error('typhon:cloud.conflict_unresolved: diverged'));
    const { dialog } = await launchToConflict('gamepad');
    const mine = within(dialog).getByRole('button', { name: msg('cloudsaves.conflictKeepMine') });
    const remote = within(dialog).getByRole('button', { name: msg('cloudsaves.conflictTakeRemote') });
    mine.focus();
    await press(15);
    expect(document.activeElement).toBe(remote);
    await press(15);
    expect(document.activeElement).toBe(mine);
    await press(14);
    expect(document.activeElement).toBe(remote);
    await press(13);
    expect([mine, remote]).not.toContain(document.activeElement);
    expect(resolve).not.toHaveBeenCalled();
  });

  it('gamepad: the D-pad reaches a choice and A applies it; the game then starts and the session goes on', async () => {
    play.mockRejectedValueOnce(new Error('typhon:cloud.conflict_unresolved: diverged')).mockResolvedValueOnce(undefined);
    resolve.mockResolvedValueOnce(undefined);
    const { dialog, answer } = await launchToConflict('gamepad');
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
    const keepMine = within(dialog).getByRole('button', { name: msg('cloudsaves.conflictKeepMine') });

    for (let step = 0; step < 6 && document.activeElement !== keepMine; step += 1) await press(15);
    expect(document.activeElement).toBe(keepMine);
    await press(0);

    // The accepted launch answers the press once the game shows up as running.
    await vi.waitFor(() => expect(play).toHaveBeenCalledTimes(2));
    runningGames.set(new Set(['game-1']));
    await vi.waitFor(() => expect(answer()).toBe('true'));
    expect(resolve).toHaveBeenCalledWith('game-1', true);
    expect(play).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('gamepad: without the cloud the D-pad reaches "play with the saves on this computer" and A starts the game once', async () => {
    status.mockResolvedValue({ ...conflicted(), error: 'cloud.network' });
    play.mockRejectedValueOnce(new Error('typhon:cloud.conflict_unresolved: diverged')).mockResolvedValueOnce(undefined);
    allow.mockResolvedValueOnce(undefined);
    const { dialog, answer } = await launchToConflict('gamepad');
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
    const playHere = await within(dialog).findByRole('button', { name: msg('cloudsaves.conflictPlayHere') });
    expect(within(dialog).queryByRole('button', { name: msg('cloudsaves.conflictKeepMine') })).toBeNull();

    for (let step = 0; step < 6 && document.activeElement !== playHere; step += 1) await press(15);
    expect(document.activeElement).toBe(playHere);
    await press(0);

    // The accepted launch answers the press once the game shows up as running.
    await vi.waitFor(() => expect(play).toHaveBeenCalledTimes(2));
    runningGames.set(new Set(['game-1']));
    await vi.waitFor(() => expect(answer()).toBe('true'));
    expect(allow).toHaveBeenCalledWith('game-1');
    expect(resolve).not.toHaveBeenCalled();
    expect(play).toHaveBeenCalledTimes(2);
    expect(get(toasts)).toEqual([]);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps the toast action in the gamepad menu after the notice expires, without starting the game', async () => {
    const listed = conflicted();
    libraryGames.set([{ id: 'game-2', title: 'Celeste' } as LibraryGame, { id: 'game-1', title: 'Hades' } as LibraryGame]);
    cloudStatus.set({ ...listed, games: [
      { ...listed.games[0], gameId: 'game-2' }, { ...listed.games[0], gameId: 'not-in-library' },
    ] });
    render(BigPictureHarness, { target: app });
    await vi.waitFor(() => expect(get(toasts)).toHaveLength(1));
    dismissToast(get(toasts)[0].id);
    await tick();
    await press(9);
    const menu = await screen.findByRole('dialog', { name: msg('bp.menu') });
    layOutChoices(menu);
    const entry = within(menu).getByRole('button', { name: /Celeste/ });
    expect(entry.textContent).toContain(msg('ui.liveIslandChooseVersion'));
    expect(menu.textContent).not.toContain('Hades');
    expect(menu.querySelectorAll('[data-bp-focus^="menu-conflict:"]')).toHaveLength(1);
    await press(12);
    expect(document.activeElement).toBe(entry);
    await press(0);
    const dialog = await screen.findByRole('dialog', { name: msg('cloudsaves.conflictTitle') });
    expect(dialog.textContent).toContain('Celeste');
    await press(1);
    await vi.waitFor(() => expect(document.activeElement === entry).toBe(true));
    expect(play).not.toHaveBeenCalled();
    expect(resolve).not.toHaveBeenCalled();
    cloudStatus.set({ ...listed, games: [] });
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('data-bp-focus')).toBe('menu-resume'));
    expect(within(menu).queryByRole('button', { name: /Celeste/ })).toBeNull();
  });

  it('offers several conflicts with the keyboard and drops the one the player resolved', async () => {
    const listed = conflicted();
    libraryGames.set([{ id: 'game-1', title: 'Hades' } as LibraryGame, { id: 'game-2', title: 'Celeste' } as LibraryGame]);
    cloudStatus.set({ ...listed, games: [
      { ...listed.games[0], conflict: { ...listed.games[0].conflict!, localDigest: 'menu-a' } },
      { ...listed.games[0], gameId: 'game-2', conflict: { ...listed.games[0].conflict!, localDigest: 'menu-b' } },
    ] });
    render(BigPictureHarness, { target: app });
    const keys = user();
    await keys.keyboard('{F10}');
    const menu = await screen.findByRole('dialog', { name: msg('bp.menu') });
    layOutChoices(menu);
    expect(within(menu).getByRole('button', { name: /Hades/ })).toBeTruthy();
    expect(within(menu).getByRole('button', { name: /Celeste/ })).toBeTruthy();
    await keys.keyboard('{ArrowUp}{Enter}');
    const dialog = await screen.findByRole('dialog', { name: msg('cloudsaves.conflictTitle') });
    expect(dialog.textContent).toContain('Celeste');
    status.mockResolvedValue(listed);
    await keys.click(within(dialog).getByRole('button', { name: msg('cloudsaves.conflictKeepMine') }));
    await vi.waitFor(() => expect(resolve).toHaveBeenCalledWith('game-2', true));
    await vi.waitFor(() => expect(within(menu).queryByRole('button', { name: /Celeste/ })).toBeNull());
    expect(within(menu).getByRole('button', { name: /Hades/ })).toBeTruthy();
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('data-bp-focus')).toBe('menu-resume'));
    expect(play).not.toHaveBeenCalled();
  });

  it('a conflict found with no launch waiting is said once in the toast corner; its action opens the dialog', async () => {
    libraryGames.set([{ id: 'game-1', title: 'Hades' } as LibraryGame, { id: 'game-2', title: 'Celeste' } as LibraryGame]);
    const listed = conflicted();
    cloudStatus.set({ ...listed, games: [{ ...listed.games[0], gameId: 'game-2', conflict: { ...listed.games[0].conflict!, localDigest: 'bp-local' } }] });
    render(BigPictureHarness, { target: app });

    const corner = document.querySelector('.toast-corner') as HTMLElement;
    const choose = await within(corner).findByRole('button', { name: msg('ui.liveIslandChooseVersion') });
    expect(get(toasts).map((item) => [item.kind, item.message])).toEqual([['warning', msg('ui.statusCloudConflict', { title: 'Celeste' })]]);
    expect(screen.queryByRole('dialog')).toBeNull();

    await user().click(choose);

    const dialog = await screen.findByRole('dialog', { name: msg('cloudsaves.conflictTitle') });
    expect(dialog.textContent).toContain('Celeste');
    expect(get(toasts)).toEqual([]);
    expect(play).not.toHaveBeenCalled();
  });

  it('a conflict carried into Big Picture and back: a toast in its corner, then the island\'s own message again', async () => {
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      unobserve() {}
      disconnect() {}
    });
    libraryGames.set([{ id: 'game-3', title: 'Tunic' } as LibraryGame]);
    const listed = conflicted();
    cloudStatus.set({ ...listed, games: [{ ...listed.games[0], gameId: 'game-3', conflict: { ...listed.games[0].conflict!, localDigest: 'carried' } }] });
    const desktop = render(IslandShellHarness, { target: app });
    await tick();
    expect(get(liveIslandMessages).map((m) => [m.kind, m.detail])).toEqual([['conflict', 'Tunic']]);

    desktop.unmount();
    const bigPicture = render(BigPictureHarness, { target: app });
    const corner = document.querySelector('.toast-corner') as HTMLElement;
    expect(await within(corner).findByRole('button', { name: msg('ui.liveIslandChooseVersion') })).toBeTruthy();
    // The shell's other parts may raise toasts of their own here (no backend); only offers count.
    const offers = () => get(toasts).filter((item) => item.action);
    expect(offers().map((item) => item.message)).toEqual([msg('ui.statusCloudConflict', { title: 'Tunic' })]);

    bigPicture.unmount();
    render(IslandShellHarness, { target: app });
    await tick();

    expect(get(liveIslandMessages).filter((m) => m.actions).map((m) => [m.kind, m.detail, m.actions?.map((a) => a.label)])).toEqual([
      ['conflict', 'Tunic', [msg('ui.liveIslandChooseVersion')]],
    ]);
    expect(offers()).toEqual([]);
    expect(document.querySelector('[data-cloud="conflict"]')).toBeNull();
  });

  it('says that the saves are still syncing as a notice, with no dialog', async () => {
    play.mockRejectedValueOnce(new Error('typhon:cloud.syncing: downloading'));
    render(BigPictureHarness, { target: app });
    const playButton = await screen.findByRole('button', { name: 'Play' });
    await vi.waitFor(() => expect(document.activeElement).toBe(playButton));

    await user().keyboard('{Enter}');

    expect(await screen.findByText(msg('cloud.syncing'))).toBeTruthy();
    expect(get(toasts).map((item) => item.kind)).toEqual(['info']);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.querySelector('[data-big-picture] output')?.textContent).toBe('false');
  });
});
