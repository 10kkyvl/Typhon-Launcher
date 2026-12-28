import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fileWriteHeld, fileWrites, type FileWrite } from '../game/fileWrites.svelte';
import { msg } from '../i18n';
import { locateSaves, setSavesDir, type LibraryGame, type SavesResult } from '../services/library';
import { openFolder, selectFolder } from '../services/settings';
import { closeGameMenu } from '../stores/gameMenu';
import { libraryGames } from '../stores/library';
import { toasts } from '../stores/toasts';
import { currentUser } from '../stores/user';
import type { CurrentUser } from '../services/account';
import { user } from '../testing/dom';
import GameMenuHarness from '../testing/GameMenuHarness.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  steamStatus: vi.fn(async () => ({ supported: false, installed: false, added: false })),
  locateSaves: vi.fn(),
  setSavesDir: vi.fn(),
}));
vi.mock('../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/settings')>()),
  openFolder: vi.fn(async () => {}),
  selectFolder: vi.fn(),
}));

const RIGHT_CLICK = { button: 2, clientX: 120, clientY: 80 };
const hades = { id: 'g1', title: 'Hades', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe' } as LibraryGame;
const nothingFound = { path: '', candidates: null, unreadable: 0 } as unknown as SavesResult;
const twoFound = { path: '', candidates: ['C:/Saves/A', 'C:/Saves/B'], unreadable: 0 } as unknown as SavesResult;

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

// What another surface (the properties dialog) holds; given back by each test.
const dialog = {};
let ends: (() => void)[] = [];
function running(write: FileWrite) {
  const end = fileWrites.start('g1', write, dialog);
  if (!end) throw new Error('a write of g1 already runs');
  ends.push(end);
}

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  libraryGames.set([hades]);
  // A queued answer one test left unused must not reach the next (clearAllMocks keeps it).
  for (const call of [locateSaves, setSavesDir, selectFolder]) vi.mocked(call).mockReset();
});

afterEach(() => {
  currentUser.set(null);
  for (const end of ends) end();
  ends = [];
  closeGameMenu();
  libraryGames.set([]);
  toasts.set([]);
  vi.clearAllMocks();
  document.body.replaceChildren();
  expect(fileWrites.of('g1')).toBeNull();
});

async function openMenu() {
  render(GameMenuHarness, { target: app });
  await fireEvent.contextMenu(screen.getByRole('link', { name: 'Hades' }), RIGHT_CLICK);
  return screen.findByRole('menuitem', { name: msg('games.actionOpenSaves') });
}

// The saves folder is one of the game's file writes (lib/game/fileWrites): the properties dialog, the
// saves view and this menu take the same slot, so two of them never write the folder at once.
describe('the game menu and the saves folder', () => {
  it.each(['known', 'missing'])('does not open a %s folder or a picker for the previous account', async (result) => {
    currentUser.set({ id: 'first' } as CurrentUser);
    const locating = deferred<SavesResult>();
    vi.mocked(locateSaves).mockReturnValueOnce(locating.promise);
    await user().click(await openMenu());
    expect(locateSaves).toHaveBeenCalledWith('g1');

    currentUser.set(null);
    currentUser.set({ id: 'next' } as CurrentUser);
    locating.resolve({ ...nothingFound, path: result === 'known' ? '/previous/saves' : '' });
    await locating.promise;
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
    expect(openFolder).not.toHaveBeenCalled();
    expect(selectFolder).not.toHaveBeenCalled();
    expect(get(toasts)).toEqual([]);
  });

  it('opens a known saves folder while another write of the game runs: opening is not a write', async () => {
    running({ kind: 'saves', how: 'browse' });
    vi.mocked(locateSaves).mockResolvedValueOnce({ path: 'C:/Saves/Hades', candidates: null, unreadable: 0 } as unknown as SavesResult);
    const item = await openMenu();

    expect(item.getAttribute('aria-disabled')).toBeNull();
    await user().click(item);

    await vi.waitFor(() => expect(openFolder).toHaveBeenCalledWith('C:/Saves/Hades'));
    expect(setSavesDir).not.toHaveBeenCalled();
    expect(selectFolder).not.toHaveBeenCalled();
  });

  it.each([
    [{ kind: 'compat' }],
    [{ kind: 'exe', how: 'pick' }],
    [{ kind: 'saves', how: 'browse' }],
  ] as const)('refuses a folder it would have to pick while %o runs, says what it waits for and writes nothing', async (write: FileWrite) => {
    running(write);
    vi.mocked(locateSaves).mockResolvedValueOnce(nothingFound);

    await user().click(await openMenu());

    await vi.waitFor(() => expect(get(toasts).map((toast) => toast.message)).toContain(msg(fileWriteHeld[write.kind])));
    expect(selectFolder).not.toHaveBeenCalled();
    expect(setSavesDir).not.toHaveBeenCalled();
    expect(openFolder).not.toHaveBeenCalled();
  });

  it('a chosen folder is set through the slot, held until the answer', async () => {
    vi.mocked(locateSaves).mockResolvedValueOnce(nothingFound);
    const choosing = deferred<string>();
    vi.mocked(selectFolder).mockReturnValueOnce(choosing.promise);
    vi.mocked(setSavesDir).mockResolvedValueOnce(undefined as never);

    await user().click(await openMenu());

    await vi.waitFor(() => expect(selectFolder).toHaveBeenCalledTimes(1));
    expect(fileWrites.of('g1')).toMatchObject({ kind: 'saves' });
    choosing.resolve('D:/Saves/Hades');
    await vi.waitFor(() => expect(openFolder).toHaveBeenCalledWith('D:/Saves/Hades'));
    expect(setSavesDir).toHaveBeenCalledWith('g1', 'D:/Saves/Hades');
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
  });

  it('a candidate picked is set through the slot, held until the answer', async () => {
    vi.mocked(locateSaves).mockResolvedValueOnce(twoFound);
    const setting = deferred<void>();
    vi.mocked(setSavesDir).mockReturnValueOnce(setting.promise as never);
    const keys = user();
    await keys.click(await openMenu());
    const asked = await screen.findByRole('dialog', { name: msg('ui.savesDirTitle') });

    await keys.click(within(asked).getByRole('radio', { name: 'C:/Saves/B' }));
    await keys.click(within(asked).getByRole('button', { name: msg('common.select') }));

    await vi.waitFor(() => expect(setSavesDir).toHaveBeenCalledWith('g1', 'C:/Saves/B'));
    expect(fileWrites.of('g1')).toMatchObject({ kind: 'saves' });
    setting.resolve();
    await vi.waitFor(() => expect(openFolder).toHaveBeenCalledWith('C:/Saves/B'));
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
  });

  it('a candidate picked while another write began meanwhile is not set, and says what it waits for', async () => {
    vi.mocked(locateSaves).mockResolvedValueOnce(twoFound);
    const keys = user();
    await keys.click(await openMenu());
    const asked = await screen.findByRole('dialog', { name: msg('ui.savesDirTitle') });
    await keys.click(within(asked).getByRole('radio', { name: 'C:/Saves/B' }));
    running({ kind: 'compat' });

    await keys.click(within(asked).getByRole('button', { name: msg('common.select') }));

    await vi.waitFor(() => expect(get(toasts).map((toast) => toast.message)).toEqual([msg(fileWriteHeld.compat)]));
    expect(setSavesDir).not.toHaveBeenCalled();
    expect(openFolder).not.toHaveBeenCalled();
  });
});
