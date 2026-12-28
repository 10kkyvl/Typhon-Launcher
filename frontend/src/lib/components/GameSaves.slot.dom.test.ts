import { screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fileWriteHeld, fileWrites, type FileWrite } from '../game/fileWrites.svelte';
import { msg } from '../i18n';
import { locateSaves, setSavesDir, type LibraryGame, type SavesResult } from '../services/library';
import { listBackups } from '../services/savebackup';
import { selectFolder, type Settings } from '../services/settings';
import { libraryGames } from '../stores/library';
import { saveBackupsEnabled } from '../stores/savebackup';
import { settings } from '../stores/settings';
import { toasts } from '../stores/toasts';
import { currentUser } from '../stores/user';
import type { CurrentUser } from '../services/account';
import { renderDom } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import GameSaves from './GameSaves.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  locateSaves: vi.fn(),
  setSavesDir: vi.fn(),
}));
vi.mock('../services/savebackup', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/savebackup')>()),
  listBackups: vi.fn(),
}));
vi.mock('../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/settings')>()),
  selectFolder: vi.fn(),
}));

const found = { path: 'C:/Users/me/Saved Games/Hades', candidates: null, unreadable: 0, hint: null } as unknown as SavesResult;
const twoFound = { path: '', candidates: ['C:/Saves/A', 'C:/Saves/B'], unreadable: 0, hint: null } as unknown as SavesResult;

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

// What another surface (the properties dialog, the game menu) holds; given back by each test.
const other = {};
let ends: (() => void)[] = [];
function running(write: FileWrite) {
  const end = fileWrites.start('g1', write, other);
  if (!end) throw new Error('a write of g1 already runs');
  ends.push(end);
}

beforeEach(() => {
  libraryGames.set([{ id: 'g1', title: 'Hades', canonicalGameId: 'igdb:1' } as LibraryGame]);
  settings.set({ cloudSaves: false } as Settings);
  saveBackupsEnabled.set(true);
  vi.mocked(locateSaves).mockResolvedValue(found);
  vi.mocked(listBackups).mockResolvedValue([]);
});

afterEach(() => {
  currentUser.set(null);
  for (const end of ends) end();
  ends = [];
  libraryGames.set([]);
  settings.set(null);
  saveBackupsEnabled.set(false);
  toasts.set([]);
  vi.mocked(locateSaves).mockReset();
  vi.mocked(listBackups).mockReset();
  vi.mocked(setSavesDir).mockReset();
  vi.mocked(selectFolder).mockReset();
  document.body.replaceChildren();
  expect(fileWrites.of('g1')).toBeNull();
});

// The saves folder is one of the game's file writes (lib/game/fileWrites): the properties dialog, the
// game menu and this view take the same slot, so two of them never write the folder at once.
describe("GameSaves: the saves folder and the game's file write slot", () => {
  it.each([
    [{ kind: 'compat' }],
    [{ kind: 'exe', how: 'browse' }],
    [{ kind: 'saves', how: 'reset' }],
  ] as const)('holds Change with the words of the write that runs (%o); a press asks nothing', async (write: FileWrite) => {
    running(write);
    const { user } = renderDom(GameSaves, { gameId: 'g1' });

    const change = await screen.findByRole('button', { name: msg('saves.change') });
    expect(tabbable(change)).toBe(true);
    expect(change.getAttribute('aria-disabled')).toBe('true');
    expect(description(change)).toBe(msg(fileWriteHeld[write.kind]));
    await user.click(change);

    expect(selectFolder).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: msg('saves.open') }).getAttribute('aria-disabled')).not.toBe('true');
  });

  it('holds "Choose folder" among several candidates the same way', async () => {
    vi.mocked(locateSaves).mockResolvedValue(twoFound);
    running({ kind: 'compat' });
    renderDom(GameSaves, { gameId: 'g1' });

    const choose = await screen.findByRole('button', { name: msg('saves.pickFolder') });

    expect(choose.getAttribute('aria-disabled')).toBe('true');
    expect(description(choose)).toBe(msg(fileWriteHeld.compat));
  });

  it('does not write a folder chosen before signing out, even when the same account returns', async () => {
    currentUser.set({ id: 'first' } as CurrentUser);
    const choosing = deferred<string>();
    vi.mocked(selectFolder).mockReturnValueOnce(choosing.promise);
    const { user, unmount } = renderDom(GameSaves, { gameId: 'g1' });
    await user.click(await screen.findByRole('button', { name: msg('saves.change') }));
    expect(selectFolder).toHaveBeenCalledTimes(1);

    currentUser.set(null);
    unmount();
    currentUser.set({ id: 'first' } as CurrentUser);
    choosing.resolve('/old/saves');
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
    expect(setSavesDir).not.toHaveBeenCalled();
    expect(get(toasts)).toEqual([]);
  });

  it('Change takes the slot from the press to the answer', async () => {
    const choosing = deferred<string>();
    vi.mocked(selectFolder).mockReturnValueOnce(choosing.promise);
    vi.mocked(setSavesDir).mockResolvedValueOnce(undefined as never);
    const { user } = renderDom(GameSaves, { gameId: 'g1' });

    await user.click(await screen.findByRole('button', { name: msg('saves.change') }));

    expect(fileWrites.of('g1')).toMatchObject({ kind: 'saves' });
    choosing.resolve('D:/Saves/Hades');
    await vi.waitFor(() => expect(setSavesDir).toHaveBeenCalledWith('g1', 'D:/Saves/Hades'));
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
  });

  it('a candidate picked takes the slot from the press to the answer', async () => {
    vi.mocked(locateSaves).mockResolvedValue(twoFound);
    const setting = deferred<void>();
    vi.mocked(setSavesDir).mockReturnValueOnce(setting.promise as never);
    const { user } = renderDom(GameSaves, { gameId: 'g1' });
    await user.click(await screen.findByRole('button', { name: msg('saves.pickFolder') }));
    const asked = await screen.findByRole('dialog', { name: msg('ui.savesDirTitle') });

    await user.click(within(asked).getByRole('radio', { name: 'C:/Saves/B' }));
    await user.click(within(asked).getByRole('button', { name: msg('common.select') }));

    await vi.waitFor(() => expect(setSavesDir).toHaveBeenCalledWith('g1', 'C:/Saves/B'));
    expect(fileWrites.of('g1')).toMatchObject({ kind: 'saves' });
    setting.resolve();
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
  });

  it.each([
    ['a candidate picked', 'common.select', true],
    ['another folder asked for', 'ui.pickAnotherFolder', false],
  ] as const)('%s while another write began meanwhile is not written, and says what it waits for', async (_, press, pickFirst) => {
    vi.mocked(locateSaves).mockResolvedValue(twoFound);
    const { user } = renderDom(GameSaves, { gameId: 'g1' });
    await user.click(await screen.findByRole('button', { name: msg('saves.pickFolder') }));
    const asked = await screen.findByRole('dialog', { name: msg('ui.savesDirTitle') });
    if (pickFirst) await user.click(within(asked).getByRole('radio', { name: 'C:/Saves/B' }));
    running({ kind: 'compat' });

    await user.click(within(asked).getByRole('button', { name: msg(press) }));

    await vi.waitFor(() => expect(get(toasts).map((toast) => toast.message)).toEqual([msg(fileWriteHeld.compat)]));
    expect(selectFolder).not.toHaveBeenCalled();
    expect(setSavesDir).not.toHaveBeenCalled();
  });

  it('says a change that fails after the view went in a toast that names the game', async () => {
    const choosing = deferred<string>();
    vi.mocked(selectFolder).mockReturnValueOnce(choosing.promise);
    const { user, unmount } = renderDom(GameSaves, { gameId: 'g1' });
    await user.click(await screen.findByRole('button', { name: msg('saves.change') }));

    unmount();
    choosing.reject(new Error('dialog: cancelled by the system'));

    const said = msg('saves.failedFor', { title: 'Hades', reason: msg('saves.folderNotSet') });
    await vi.waitFor(() => expect(get(toasts).map((toast) => [toast.message, toast.kind])).toEqual([[said, 'danger']]));
    expect(fileWrites.of('g1')).toBeNull();
  });
});
