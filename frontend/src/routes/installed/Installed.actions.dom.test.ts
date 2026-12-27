// First: services/library reaches this store back through stores/cloudsaves, and a store loaded
// inside that cycle would keep the real service instead of the mock below.
import { libraryGames, libraryLoaded, runningGames } from '../../lib/stores/library';
import { cleanup, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get, type Writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { launchesInFlight, playGame, selectGameExecutable, setExecutable, stopGame, type LibraryGame } from '../../lib/services/library';
import type { MoveJob } from '../../lib/services/relocate';
import { selectImageFile } from '../../lib/services/emulators';
import { fileWrites, type FileWrite } from '../../lib/game/fileWrites.svelte';
import { held } from '../../lib/testing/gameDialogsTesting';
import { missingImages } from '../../lib/stores/missingImages';
import { moves, moveTarget } from '../../lib/stores/relocate';
import { toasts } from '../../lib/stores/toasts';
import { installedView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import { description } from '../../lib/testing/hints';
import Installed from './Installed.svelte';

// The row's one action: it follows the game's state on the same control, so focus stays on it, and
// it is busy from the press to the answer, so a second press sends nothing. The menu's Move, and
// what a move in progress turns off.

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/compat', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/compat')>()),
  compatStatuses: vi.fn(async () => new Map()),
}));
vi.mock('../../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/library')>()),
  playGame: vi.fn(async () => {}),
  stopGame: vi.fn(async () => {}),
  selectGameExecutable: vi.fn(async () => ''),
  setExecutable: vi.fn(async () => ({})),
  // A launch another screen started (the game page, Big Picture) is in flight until Go answers it.
  launchesInFlight: (await import('svelte/store')).writable<ReadonlySet<string>>(new Set()),
}));
vi.mock('../../lib/services/emulators', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/emulators')>()),
  selectImageFile: vi.fn(async () => ''),
}));
vi.mock('../../lib/stores/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/stores/metadata')>()),
  loadArt: vi.fn(),
}));
vi.mock('../../lib/stores/missingImages', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/stores/missingImages')>()),
  refreshMissingImages: vi.fn(async () => {}),
}));

function game(id: string, title: string, extra: Partial<LibraryGame> = {}): LibraryGame {
  return {
    id,
    title,
    installDir: `C:\\Games\\${title}`,
    executable: `C:\\Games\\${title}\\game.exe`,
    sizeBytes: 0,
    uninstalled: false,
    tags: [],
    lastPlayed: null,
    ...extra,
  } as unknown as LibraryGame;
}

const hades = game('g-hades', 'Hades');
const celeste = game('g-celeste', 'Celeste');
const row = (id: string) => document.querySelector(`[data-game-row="${id}"]`) as HTMLElement;
const toastTexts = () => get(toasts).map((item) => `${item.kind}:${item.message}`);
const inFlight = launchesInFlight as Writable<ReadonlySet<string>>;

beforeEach(() => {
  libraryLoaded.set(true);
  libraryGames.set([hades, celeste]);
  installedView.set('list');
});

afterEach(() => {
  cleanup();
  libraryGames.set([]);
  libraryLoaded.set(false);
  runningGames.set(new Set());
  installedView.set('list');
  moves.set([]);
  moveTarget.set(null);
  toasts.set([]);
  inFlight.set(new Set());
  missingImages.set(new Set());
  vi.clearAllMocks();
  document.body.replaceChildren();
});

describe('Installed: the row’s one action keeps focus as the game’s state changes', () => {
  it.each(['list', 'grid'] as const)('in the %s, Play becomes Stop on the same control when the game starts, and back', async (view) => {
    installedView.set(view);
    const { user } = renderDom(Installed);
    const play = within(row('g-hades')).getByRole('button', { name: msg('games.play') });
    play.focus();

    await user.keyboard('{Enter}');
    expect(playGame).toHaveBeenCalledWith('g-hades');
    runningGames.set(new Set(['g-hades']));
    await tick();

    expect(play.isConnected).toBe(true);
    expect(document.activeElement).toBe(play);
    expect(play.getAttribute('aria-label') ?? play.textContent?.trim()).toBe(msg('games.installedStopButton'));

    runningGames.set(new Set());
    await tick();
    expect(document.activeElement).toBe(play);
    expect(play.getAttribute('aria-label') ?? play.textContent?.trim()).toBe(msg('games.play'));
  });

  it('in the list, “Set file” becomes Play on the same control once the file is saved', async () => {
    libraryGames.set([game('g-celeste', 'Celeste', { executable: '' })]);
    vi.mocked(selectGameExecutable).mockResolvedValue('C:\\Games\\Celeste\\Celeste.exe');
    const { user } = renderDom(Installed);
    const action = within(row('g-celeste')).getByRole('button', { name: msg('games.installedSetExeButton') });
    action.focus();

    await user.keyboard('{Enter}');
    await vi.waitFor(() => expect(setExecutable).toHaveBeenCalled());
    libraryGames.set([celeste]);
    await tick();

    expect(document.activeElement).toBe(action);
    expect(action.textContent?.trim()).toBe(msg('games.play'));
  });
});

describe('Installed: the row’s action is busy from the press to the answer', () => {
  it.each(['list', 'grid'] as const)('in the %s, a second press while Play waits sends nothing; focus stays', async (view) => {
    installedView.set(view);
    let answer!: () => void;
    vi.mocked(playGame).mockReturnValue(new Promise<void>((resolve) => (answer = resolve)));
    const { user } = renderDom(Installed);
    const play = within(row('g-hades')).getByRole('button', { name: msg('games.play') });
    play.focus();

    await user.keyboard('{Enter}');
    await user.keyboard('{Enter}');

    expect(playGame).toHaveBeenCalledTimes(1);
    expect(play.getAttribute('aria-busy')).toBe('true');
    expect(play.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(play);

    answer();
    await vi.waitFor(() => expect(play.hasAttribute('aria-busy')).toBe(false));
  });

  it.each(['list', 'grid'] as const)('in the %s, two presses in one task, before the busy state is drawn, send one Play', async (view) => {
    installedView.set(view);
    vi.mocked(playGame).mockReturnValue(new Promise<void>(() => {}));
    renderDom(Installed);
    const play = within(row('g-hades')).getByRole('button', { name: msg('games.play') });

    play.click();
    play.click();
    await tick();

    expect(playGame).toHaveBeenCalledTimes(1);
  });

  it.each(['list', 'grid'] as const)('in the %s, a launch another screen started keeps the control busy, and a press sends nothing', async (view) => {
    installedView.set(view);
    inFlight.set(new Set(['g-hades']));
    const { user } = renderDom(Installed);
    const play = within(row('g-hades')).getByRole('button', { name: msg('games.play') });

    expect(play.getAttribute('aria-busy')).toBe('true');
    expect(within(row('g-celeste')).getByRole('button', { name: msg('games.play') }).hasAttribute('aria-busy')).toBe(false);
    await user.click(play);
    expect(playGame).not.toHaveBeenCalled();

    inFlight.set(new Set());
    await tick();
    expect(play.hasAttribute('aria-busy')).toBe(false);
    await user.click(play);
    expect(playGame).toHaveBeenCalledWith('g-hades');
  });

  // The toast can land after the screen was left: it names the game, then the code's reason.
  it('a failed Stop names the game, then says the catalogue’s words for its code, never Go’s text', async () => {
    runningGames.set(new Set(['g-hades']));
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('typhon:library.not_running: raw go text'));
    const { user } = renderDom(Installed);

    await user.click(within(row('g-hades')).getByRole('button', { name: msg('games.installedStopButton') }));

    const said = msg('common.failedReason', { action: msg('games.errorStopFailedFor', { title: 'Hades' }), reason: msg('library.not_running') });
    await vi.waitFor(() => expect(toastTexts()).toContain(`danger:${said}`));
    expect(toastTexts().join(' ')).not.toContain('raw go text');
  });

  it('a failed Stop without a known code names the game it could not stop', async () => {
    runningGames.set(new Set(['g-hades']));
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('raw go text'));
    const { user } = renderDom(Installed);

    await user.click(within(row('g-hades')).getByRole('button', { name: msg('games.installedStopButton') }));

    await vi.waitFor(() => expect(toastTexts()).toContain(`danger:${msg('games.errorStopFailedFor', { title: 'Hades' })}`));
  });
});

describe('Installed: Move in the row’s menu', () => {
  const menu = (title: string) => screen.getByRole('button', { name: msg('games.installedMenuFor', { title }) });
  const item = (key: Parameters<typeof msg>[0]) => screen.queryByRole('menuitem', { name: (name) => name.startsWith(msg(key)) });

  it('opens the move dialog for that game', async () => {
    const { user } = renderDom(Installed);

    await user.click(menu('Celeste'));
    await user.click(item('games.actionMove') as HTMLElement);

    expect(get(moveTarget)).toEqual({ gameId: 'g-celeste', title: 'Celeste' });
  });

  it.each([
    ['an emulated game', game('g-x', 'X', { emulation: { platform: 'ps2' } })],
    ['an installed disc image', game('g-x', 'X', { emulation: { platform: 'ps2' }, owned: true, installType: 'console_image' })],
    ['a game of another launcher', game('g-x', 'X', { executable: '', external: { provider: 'steam', appId: '1', launchUri: 'steam://run/1' } })],
  ])('is not offered for %s, which Go does not move', async (_name, one) => {
    libraryGames.set([one]);
    const { user } = renderDom(Installed);

    await user.click(menu('X'));

    expect(item('games.actionMove')).toBeNull();
  });

  it('is not offered while the game runs', async () => {
    runningGames.set(new Set(['g-hades']));
    const { user } = renderDom(Installed);

    await user.click(menu('Hades'));

    expect(item('games.actionMove')).toBeNull();
  });

  it('while the game is being moved, Move and both removals are off and say why; another game’s are not', async () => {
    moves.set([{ id: 'm1', scope: 'game', stage: 'copy', gameId: 'g-hades', title: 'Hades' } as unknown as MoveJob]);
    const { user } = renderDom(Installed);
    expect(row('g-hades').textContent).toContain(msg('installed.moving'));

    await user.click(menu('Hades'));
    for (const key of ['games.actionMove', 'games.actionUninstall', 'games.actionRemoveLibrary'] as const) {
      const off = item(key) as HTMLElement;
      expect(off.getAttribute('aria-disabled')).toBe('true');
      expect(off).toBe(screen.getByRole('menuitem', { name: msg(key) }));
      expect(description(off)).toBe(msg('installed.menuMoving'));
    }
    await user.keyboard('{Escape}');

    await user.click(menu('Celeste'));
    for (const key of ['games.actionMove', 'games.actionUninstall', 'games.actionRemoveLibrary'] as const) {
      expect((item(key) as HTMLElement).getAttribute('aria-disabled')).toBeNull();
    }
  });

  it('with two games being moved, each row says so and has Move and both removals off, not only the first listed', async () => {
    moves.set([
      { id: 'm1', scope: 'game', stage: 'copy', gameId: 'g-hades', title: 'Hades' } as unknown as MoveJob,
      { id: 'm2', scope: 'game', stage: 'copy', gameId: 'g-celeste', title: 'Celeste' } as unknown as MoveJob,
    ]);
    const { user } = renderDom(Installed);

    for (const [id, title] of [['g-hades', 'Hades'], ['g-celeste', 'Celeste']] as const) {
      expect(row(id).textContent, title).toContain(msg('installed.moving'));
      await user.click(menu(title));
      for (const key of ['games.actionMove', 'games.actionUninstall', 'games.actionRemoveLibrary'] as const) {
        expect((item(key) as HTMLElement).getAttribute('aria-disabled'), `${title} ${key}`).toBe('true');
      }
      await user.keyboard('{Escape}');
    }
  });

  it('while the whole library is being moved, every row says so and has Move and both removals off with the reason', async () => {
    moves.set([{ id: 'm1', scope: 'library', stage: 'copy', gameId: '', title: '' } as unknown as MoveJob]);
    const { user } = renderDom(Installed);

    for (const [id, title] of [['g-hades', 'Hades'], ['g-celeste', 'Celeste']] as const) {
      expect(row(id).textContent, title).toContain(msg('installed.moving'));
      await user.click(menu(title));
      for (const key of ['games.actionMove', 'games.actionUninstall', 'games.actionRemoveLibrary'] as const) {
        const off = item(key) as HTMLElement;
        expect(off.getAttribute('aria-disabled'), `${title} ${key}`).toBe('true');
        expect(off).toBe(screen.getByRole('menuitem', { name: msg(key) }));
        expect(description(off)).toBe(msg('installed.menuMoving'));
      }
      await user.keyboard('{Escape}');
    }
  });

  it('the items a move holds stay on the arrows path; Enter on one opens nothing and leaves the menu open', async () => {
    moves.set([{ id: 'm1', scope: 'game', stage: 'copy', gameId: 'g-hades', title: 'Hades' } as unknown as MoveJob]);
    const { user } = renderDom(Installed);
    menu('Hades').focus();
    await user.keyboard('{Enter}');

    const path: string[] = [];
    for (let step = 0; step < 4; step += 1) {
      await user.keyboard('{ArrowDown}');
      path.push(document.activeElement?.getAttribute('data-id') ?? '');
    }
    expect(path).toEqual(['executable', 'move', 'uninstall', 'remove']);
    await user.keyboard('{Enter}');

    expect(screen.getByRole('menu')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: msg('games.actionRemoveLibrary') }));
    expect(get(moveTarget)).toBeNull();
  });

  it('an item the player is on keeps its name and the focus when a move starts under it', async () => {
    const { user } = renderDom(Installed);
    menu('Hades').focus();
    await user.keyboard('{Enter}');
    await user.keyboard('{End}{ArrowUp}');
    const uninstall = screen.getByRole('menuitem', { name: msg('games.actionUninstall') });
    expect(document.activeElement).toBe(uninstall);

    moves.set([{ id: 'm1', scope: 'game', stage: 'copy', gameId: 'g-hades', title: 'Hades' } as unknown as MoveJob]);
    await tick();

    expect(screen.getByRole('menuitem', { name: msg('games.actionUninstall') })).toBe(uninstall);
    expect(document.activeElement).toBe(uninstall);
    expect([uninstall.getAttribute('aria-disabled'), description(uninstall)]).toEqual(['true', msg('installed.menuMoving')]);
    await user.keyboard('{Enter}');
    expect(screen.getByRole('menu')).toBeTruthy();
  });
});

// The properties dialog's file writes run one at a time per game (lib/game/fileWrites): a wrapper
// switch places its files beside the executable it read at its start, and Go does not guard
// SetExecutable. The row's own choice of the file is one of them.
describe('Installed: choosing the launch file while a file write of the game runs', () => {
  const menu = (title: string) => screen.getByRole('button', { name: msg('games.installedMenuFor', { title }) });
  const chooseItem = () => screen.getByRole('menuitem', { name: (name) => name.startsWith(msg('games.installedChooseExeLabel')) });
  const describedBy = (el: Element) =>
    (el.getAttribute('aria-describedby') ?? '')
      .split(' ')
      .filter(Boolean)
      .map((id) => document.getElementById(id)?.textContent?.trim());
  // What a dialog that began a write holds; given back by each test.
  const dialog = {};
  let ends: (() => void)[] = [];
  function running(gameId: string, write: FileWrite) {
    const end = fileWrites.start(gameId, write, dialog);
    if (!end) throw new Error(`a write of ${gameId} already runs`);
    ends.push(end);
  }

  beforeEach(() => {
    // A queued answer one test left unused must not reach the next.
    for (const call of [selectGameExecutable, setExecutable, selectImageFile]) vi.mocked(call).mockReset();
  });

  afterEach(() => {
    for (const end of ends) end();
    ends = [];
    expect(['g-hades', 'g-celeste', 'g-mario'].filter((id) => fileWrites.of(id) !== null)).toEqual([]);
  });

  it.each([
    [{ kind: 'compat' }, 'installed.menuHeldCompat'],
    [{ kind: 'exe', how: 'pick' }, 'installed.menuHeldExe'],
    [{ kind: 'saves', how: 'browse' }, 'installed.menuHeldSaves'],
  ] as const)('the menu item is off and says which write it waits for (%o); pressed, it opens nothing', async (write, words) => {
    running('g-hades', write);
    const { user } = renderDom(Installed);

    await user.click(menu('Hades'));
    const item = chooseItem();
    expect(item.getAttribute('aria-disabled')).toBe('true');
    expect(item).toBe(screen.getByRole('menuitem', { name: msg('games.installedChooseExeLabel') }));
    expect(description(item)).toBe(msg(words));
    await user.click(item);

    expect(selectGameExecutable).not.toHaveBeenCalled();
    expect(setExecutable).not.toHaveBeenCalled();
  });

  it('the held item is reached by the arrows, keeps its name, and Enter on it opens nothing', async () => {
    running('g-hades', { kind: 'compat' });
    const { user } = renderDom(Installed);
    menu('Hades').focus();
    await user.keyboard('{Enter}');

    await user.keyboard('{ArrowDown}');
    const item = screen.getByRole('menuitem', { name: msg('games.installedChooseExeLabel') });
    expect(document.activeElement).toBe(item);
    await user.keyboard('{Enter}');

    expect(screen.getByRole('menu')).toBeTruthy();
    expect(document.activeElement).toBe(item);
    expect(selectGameExecutable).not.toHaveBeenCalled();
  });

  it("another game's item is free, and this game's is free again once the write ends", async () => {
    running('g-hades', { kind: 'compat' });
    const { user } = renderDom(Installed);

    await user.click(menu('Celeste'));
    expect(chooseItem().getAttribute('aria-disabled')).toBeNull();
    await user.keyboard('{Escape}');
    for (const end of ends) end();
    ends = [];
    await user.click(menu('Hades'));

    expect(chooseItem().getAttribute('aria-disabled')).toBeNull();
    expect(chooseItem().textContent?.trim()).toBe(msg('games.installedChooseExeLabel'));
  });

  it('the row\'s "Set file" is held with the write\'s reason and sends nothing', async () => {
    libraryGames.set([game('g-celeste', 'Celeste', { executable: '' })]);
    running('g-celeste', { kind: 'exe', how: 'browse' });
    const { user } = renderDom(Installed);
    const action = within(row('g-celeste')).getByRole('button', { name: msg('games.installedSetExeButton') });

    expect(action.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(action)).toContain(msg('modals.propertiesHeldExe'));
    await user.click(action);

    expect(selectGameExecutable).not.toHaveBeenCalled();
    expect(setExecutable).not.toHaveBeenCalled();
  });

  it('the choice holds the game from the file dialog until Go answers, and the slot is free after', async () => {
    const picking = held<string>();
    const setting = held<LibraryGame>();
    vi.mocked(selectGameExecutable).mockReturnValueOnce(picking.promise);
    vi.mocked(setExecutable).mockReturnValueOnce(setting.promise);
    const { user } = renderDom(Installed);

    await user.click(menu('Hades'));
    await user.click(chooseItem());

    expect(fileWrites.of('g-hades')).toMatchObject({ kind: 'exe' });
    expect(fileWrites.start('g-hades', { kind: 'compat' }, dialog)).toBeNull();
    picking.resolve('C:\\Games\\Hades\\x64\\Hades.exe');
    await vi.waitFor(() => expect(setExecutable).toHaveBeenCalledWith('g-hades', 'C:\\Games\\Hades\\x64\\Hades.exe'));
    expect(fileWrites.of('g-hades')).toMatchObject({ kind: 'exe' });
    setting.resolve(hades);

    await vi.waitFor(() => expect(fileWrites.of('g-hades')).toBeNull());
    expect(toastTexts()).toEqual([`success:${msg('games.installedExeSavedToast', { title: 'Hades' })}`]);
  });

  it('a file dialog closed with nothing chosen, or a refused choice, gives the game back', async () => {
    vi.mocked(selectGameExecutable).mockResolvedValueOnce('').mockResolvedValueOnce('C:\\Games\\Hades\\x64\\Hades.exe');
    vi.mocked(setExecutable).mockRejectedValueOnce(new Error('typhon:library.game_not_found: g-hades'));
    const { user } = renderDom(Installed);

    await user.click(menu('Hades'));
    await user.click(chooseItem());
    await vi.waitFor(() => expect(fileWrites.of('g-hades')).toBeNull());
    await user.click(menu('Hades'));
    await user.click(chooseItem());

    await vi.waitFor(() => expect(setExecutable).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(toastTexts()).toHaveLength(1));
    expect(fileWrites.of('g-hades')).toBeNull();
  });

  // The choice can answer after the screen was left: the toast names the game, then the code's reason.
  it('a refused choice says for which game the file could not be chosen, and why', async () => {
    vi.mocked(selectGameExecutable).mockResolvedValueOnce('C:\\Games\\Hades\\x64\\Hades.exe');
    vi.mocked(setExecutable).mockRejectedValueOnce(new Error('typhon:library.executable_outside_install: g-hades'));
    const { user } = renderDom(Installed);

    await user.click(menu('Hades'));
    await user.click(chooseItem());

    const action = msg('games.installedChooseExeFailedFor', { title: 'Hades' });
    await vi.waitFor(() =>
      expect(toastTexts()).toEqual([`danger:${msg('common.failedReason', { action, reason: msg('library.executable_outside_install') })}`]),
    );
  });

  // SetExecutable of an image can answer after the screen was left: the toast names the game, then the reason.
  it('a refused disc image says for which game and why', async () => {
    libraryGames.set([game('g-mario', 'Mario', { emulation: { platform: 'ps2' } })]);
    missingImages.set(new Set(['g-mario']));
    vi.mocked(selectImageFile).mockResolvedValueOnce('/roms/mario.iso');
    vi.mocked(setExecutable).mockRejectedValueOnce(new Error('typhon:library.image_outside_dir: вне папки'));
    const { user } = renderDom(Installed);

    await user.click(within(row('g-mario')).getByRole('button', { name: msg('emul.pickImage') }));

    const action = msg('emul.imageSaveFailedFor', { title: 'Mario' });
    await vi.waitFor(() => expect(toastTexts()).toEqual([`danger:${msg('common.failedReason', { action, reason: msg('library.image_outside_dir') })}`]));
  });

  it('a disc image chosen for an emulated game holds it the same way, and is held by a running write', async () => {
    const mario = game('g-mario', 'Mario', { emulation: { platform: 'ps2' } });
    libraryGames.set([mario]);
    missingImages.set(new Set(['g-mario']));
    const picking = held<string>();
    vi.mocked(selectImageFile).mockReturnValueOnce(picking.promise);
    const { user } = renderDom(Installed);
    const action = within(row('g-mario')).getByRole('button', { name: msg('emul.pickImage') });

    await user.click(action);
    expect(fileWrites.of('g-mario')).toMatchObject({ kind: 'exe' });
    picking.resolve('');
    await vi.waitFor(() => expect(fileWrites.of('g-mario')).toBeNull());
    running('g-mario', { kind: 'exe', how: 'browse' });
    await tick();

    expect(action.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(action)).toContain(msg('modals.propertiesHeldExe'));
    await user.click(action);
    expect(selectImageFile).toHaveBeenCalledTimes(1);
  });

  // The menu's choice does not run through the page's `act`, so the row is not busy: its own write
  // holds the row's action as another mount's would.
  it('while the menu\'s choice of the file runs, the row\'s "Set file" and the menu item are held with its reason, and a press opens no second file dialog', async () => {
    libraryGames.set([game('g-celeste', 'Celeste', { executable: '' })]);
    const picking = held<string>();
    vi.mocked(selectGameExecutable).mockReturnValueOnce(picking.promise);
    const { user } = renderDom(Installed);
    const action = within(row('g-celeste')).getByRole('button', { name: msg('games.installedSetExeButton') });

    await user.click(menu('Celeste'));
    await user.click(chooseItem());

    expect(action.getAttribute('aria-disabled')).toBe('true');
    expect(action.hasAttribute('aria-busy')).toBe(false);
    expect(describedBy(action)).toContain(msg('modals.propertiesHeldExe'));
    await user.click(action);
    expect(selectGameExecutable).toHaveBeenCalledTimes(1);
    await user.click(menu('Celeste'));
    expect(chooseItem().getAttribute('aria-disabled')).toBe('true');
    expect(description(chooseItem())).toBe(msg('installed.menuHeldExe'));
    await user.keyboard('{Escape}');

    picking.resolve('');
    await vi.waitFor(() => expect(fileWrites.of('g-celeste')).toBeNull());
    expect(action.hasAttribute('aria-disabled')).toBe(false);
    expect(selectGameExecutable).toHaveBeenCalledTimes(1);
  });

  it('the row\'s own "Set file" stays busy, not held, while its choice runs, and keeps focus', async () => {
    libraryGames.set([game('g-celeste', 'Celeste', { executable: '' })]);
    const picking = held<string>();
    vi.mocked(selectGameExecutable).mockReturnValueOnce(picking.promise);
    const { user } = renderDom(Installed);
    const action = within(row('g-celeste')).getByRole('button', { name: msg('games.installedSetExeButton') });
    action.focus();

    await user.keyboard('{Enter}');

    expect(fileWrites.of('g-celeste')).toMatchObject({ kind: 'exe' });
    expect(action.getAttribute('aria-busy')).toBe('true');
    expect(action.hasAttribute('disabled')).toBe(false);
    expect(describedBy(action)).not.toContain(msg('modals.propertiesHeldExe'));
    expect(document.activeElement).toBe(action);
    picking.resolve('');
    await vi.waitFor(() => expect(action.hasAttribute('aria-busy')).toBe(false));
  });

  // Both presses land before either held state is drawn: the game's slot alone refuses the second.
  it.each(['the row\'s "Set file", then the menu item', 'the menu item, then the row\'s "Set file"'] as const)(
    'two choices of the file pressed in one task (%s) open one file dialog',
    async (order) => {
      libraryGames.set([game('g-celeste', 'Celeste', { executable: '' })]);
      const picking = held<string>();
      vi.mocked(selectGameExecutable).mockReturnValue(picking.promise);
      const { user } = renderDom(Installed);
      const action = within(row('g-celeste')).getByRole('button', { name: msg('games.installedSetExeButton') });
      await user.click(menu('Celeste'));
      const item = chooseItem();

      if (order.startsWith('the row')) {
        action.click();
        item.click();
      } else {
        item.click();
        action.click();
      }
      await tick();

      expect(selectGameExecutable).toHaveBeenCalledTimes(1);
      picking.resolve('');
      await vi.waitFor(() => expect(fileWrites.of('g-celeste')).toBeNull());
      expect(setExecutable).not.toHaveBeenCalled();
    },
  );
});
