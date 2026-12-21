// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames, runningGames } from '../../lib/stores/library';
import { cleanup, fireEvent, screen, within } from '@testing-library/svelte';
import { get, type Writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest';
import { locale, msg } from '../../lib/i18n';
import {
  addCatalogGame,
  createShortcut,
  launchesInFlight,
  playGame,
  playGameProfile,
  removeShortcut,
  selectGameExecutable,
  setExecutable,
  setFavorite,
  stopGame,
  type LibraryGame,
} from '../../lib/services/library';
import { resumeDownload, type Download } from '../../lib/services/downloads';
import type { Installation } from '../../lib/services/install';
import { getMetadataView, type MetadataView } from '../../lib/services/metadata';
import type { MoveJob } from '../../lib/services/relocate';
import {
  getCatalogGame,
  getRelatedReleases,
  getReleasesForGame,
  type CatalogGame,
  type RelatedReleases,
  type ReleaseGroup,
} from '../../lib/services/sources';
import { prepareUpdatePlan, type Update, type VerifyState } from '../../lib/services/updates';
import { downloads } from '../../lib/stores/downloads';
import { fileWriteHeld, fileWrites, type FileWrite } from '../../lib/game/fileWrites.svelte';
import { installations } from '../../lib/stores/install';
import { gamePropertiesTarget } from '../../lib/stores/gameProperties';
import { moves } from '../../lib/stores/relocate';
import { toasts } from '../../lib/stores/toasts';
import { updates, verifications } from '../../lib/stores/updates';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import GameDetails from './GameDetails.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/library', async (importOriginal) => {
  const { writable: store } = await import('svelte/store');
  return {
    ...(await importOriginal<typeof import('../../lib/services/library')>()),
    playGame: vi.fn(async () => {}),
    playGameProfile: vi.fn(async () => true),
    stopGame: vi.fn(async () => {}),
    setFavorite: vi.fn(async () => {}),
    createShortcut: vi.fn(async () => ''),
    removeShortcut: vi.fn(async () => {}),
    addCatalogGame: vi.fn(),
    selectGameExecutable: vi.fn(async () => ''),
    setExecutable: vi.fn(),
    // A launch another screen started: the service's own set, written by the test.
    launchesInFlight: store<ReadonlySet<string>>(new Set()),
  };
});
vi.mock('../../lib/services/downloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/downloads')>()),
  resumeDownload: vi.fn(async () => {}),
}));
vi.mock('../../lib/services/updates', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/updates')>()),
  prepareUpdatePlan: vi.fn(async () => {}),
}));
vi.mock('../../lib/services/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/metadata')>()),
  getMetadataView: vi.fn(),
  ensureMetadataFresh: vi.fn(async () => false),
}));
vi.mock('../../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/sources')>()),
  getCatalogGame: vi.fn(),
  getReleasesForGame: vi.fn(),
  getRelatedReleases: vi.fn(),
}));

const inFlight = launchesInFlight as unknown as Writable<ReadonlySet<string>>;

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function view(patch: Partial<MetadataView> = {}): MetadataView {
  return {
    game: { id: 'c1', title: 'Hades' },
    cover: '',
    hero: '',
    screenshots: [],
    resolved: true,
    stale: false,
    provider: 'igdb',
    match: 'idle',
    ...patch,
  } as MetadataView;
}

const hades = {
  id: 'g1',
  title: 'Hades',
  canonicalGameId: 'c1',
  installDir: '/games/hades',
  executable: 'Hades.exe',
  installedAt: '2026-01-01T00:00:00Z',
  uninstalled: false,
  playtimeSeconds: 0,
  sizeBytes: 0,
  version: '',
  profiles: [],
  lastProfile: '',
} as unknown as LibraryGame;

function download(patch: Partial<Download>): Download {
  return {
    id: 'd1',
    name: 'Hades repack',
    status: 'downloading',
    progress: 0.37,
    addedAt: '2026-02-01T00:00:00Z',
    completedAt: null,
    error: '',
    origin: { gameId: 'c1' },
    ...patch,
  } as Download;
}

function update(patch: Partial<Update> = {}): Update {
  return {
    gameId: 'g1',
    title: 'Hades',
    state: 'update_available',
    availability: {
      available: true,
      kind: 'update',
      gameId: 'g1',
      installedReleaseId: 'r1',
      targetReleaseId: 'r2',
      installedVersion: '1.0',
      targetVersion: '1.1',
      confidence: 1,
      strategy: 'patch',
      estimatedDownloadBytes: 0,
      requiresFullInstall: false,
      patchCount: 1,
    },
    plan: null,
    planning: false,
    progress: 0,
    canRollback: false,
    checkedAt: '',
    ...patch,
  } as Update;
}

const plan = {
  id: 'p1',
  gameId: 'g1',
  installedReleaseId: 'r1',
  targetReleaseId: 'r2',
  sourceId: 's1',
  installedVersion: '1.0',
  targetVersion: '1.1',
  strategy: 'patch',
  steps: [],
  downloadBytes: 1024,
  reusedBytes: 0,
  requiredDiskBytes: 1024,
  backupAvailable: false,
} as unknown as NonNullable<Update['plan']>;

function release(id: string, gameId: string, title: string): ReleaseGroup {
  return {
    sourceName: 'Fixture source',
    release: {
      id, sourceId: 'fixture', rawTitle: title, title, normalizedTitle: title.toLowerCase(), canonicalGameId: gameId,
      version: '', size: 1024, uploadedAt: null, uris: [], matchStatus: 'matched', matchConfidence: 1, matchMethod: 'override',
      availability: 'available', firstSeenAt: '', lastSeenAt: '', createdAt: '',
    },
  } as ReleaseGroup;
}

/** The hero's action row. */
function actions(): HTMLElement {
  const row = document.querySelector<HTMLElement>('[data-part="game-actions"]');
  if (!row) throw new Error('the page has no action row');
  return row;
}

async function mainAction(name: string | RegExp): Promise<HTMLElement> {
  await vi.waitFor(() => expect(within(actions()).getByRole('button', { name })).toBeTruthy());
  return within(actions()).getByRole('button', { name });
}

const playName = msg('games.play');

beforeEach(() => {
  // jsdom has no ResizeObserver; the page's tabs and segmented controls measure with one.
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.mocked(getMetadataView).mockImplementation(async (id) => view({ game: { id, title: 'Hades' } as CatalogGame }));
  vi.mocked(getCatalogGame).mockResolvedValue(null);
  vi.mocked(getReleasesForGame).mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockResolvedValue([]);
  vi.mocked(playGame).mockReset().mockResolvedValue(undefined);
  vi.mocked(playGameProfile).mockReset().mockResolvedValue(true);
  vi.mocked(stopGame).mockReset().mockResolvedValue(undefined);
  vi.mocked(addCatalogGame).mockReset();
  vi.mocked(resumeDownload).mockReset().mockResolvedValue(undefined);
  vi.mocked(prepareUpdatePlan).mockReset().mockResolvedValue(undefined);
  inFlight.set(new Set());
  libraryGames.set([hades]);
});

afterEach(() => {
  // The page goes first: one left mounted would ask again when the stores below are emptied, get
  // nothing from the reset mocks and toast a metadata failure into the next test.
  cleanup();
  locale.set('ru');
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(getCatalogGame).mockReset();
  // A page left from a test can still ask after it: answer with nothing, not undefined.
  vi.mocked(getReleasesForGame).mockReset().mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockReset().mockResolvedValue([]);
  libraryGames.set([]);
  runningGames.set(new Set());
  downloads.set([]);
  installations.set([]);
  updates.set([]);
  verifications.set({});
  moves.set([]);
  gamePropertiesTarget.set(null);
  toasts.set([]);
  document.body.replaceChildren();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('GameDetails main action: a launch in flight', () => {
  it('sends one launch for a double press and says it is launching, busy, while the call runs', async () => {
    const launch = deferred<void>();
    vi.mocked(playGame).mockReturnValueOnce(launch.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);

    await user.dblClick(play);

    expect(playGame).toHaveBeenCalledTimes(1);
    expect(play.getAttribute('aria-busy')).toBe('true');
    expect(play.textContent).toContain(msg('games.mainActionLaunching'));
    expect(play.hasAttribute('disabled')).toBe(false);
    launch.resolve();
  });

  it('is busy while a launch another screen started is in flight, and a press sends nothing', async () => {
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);

    inFlight.set(new Set(['g1']));
    await vi.waitFor(() => expect(play.getAttribute('aria-busy')).toBe('true'));
    await user.click(play);

    expect(playGame).not.toHaveBeenCalled();
    expect(play.textContent).toContain(msg('games.mainActionLaunching'));
  });

  it('never reads the second click of the double click that started the game as Stop', async () => {
    // The game starts at once: Go reports it running before the second click lands.
    vi.mocked(playGame).mockImplementation(async (id) => {
      runningGames.set(new Set([id]));
    });
    renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);

    await fireEvent.click(play, { detail: 1 });
    await vi.waitFor(() => expect(play.textContent).toContain(msg('games.stop')));
    await fireEvent.click(play, { detail: 2 });

    expect(playGame).toHaveBeenCalledTimes(1);
    expect(stopGame).not.toHaveBeenCalled();
  });

  it('never reads a held Enter that started the game as Stop', async () => {
    vi.mocked(playGame).mockImplementation(async (id) => {
      runningGames.set(new Set([id]));
    });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);
    play.focus();

    await user.keyboard('{Enter>4/}');

    await vi.waitFor(() => expect(play.textContent).toContain(msg('games.stop')));
    expect(playGame).toHaveBeenCalledTimes(1);
    expect(stopGame).not.toHaveBeenCalled();
  });

  it('keeps Stop busy while the stop runs: a second press sends nothing', async () => {
    runningGames.set(new Set(['g1']));
    const stopping = deferred<void>();
    vi.mocked(stopGame).mockReturnValueOnce(stopping.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const stop = await mainAction(msg('games.stop'));

    await user.click(stop);
    await user.click(stop);

    expect(stopGame).toHaveBeenCalledTimes(1);
    expect(stop.getAttribute('aria-busy')).toBe('true');
    expect(stop.textContent).toContain(msg('games.mainActionStopping'));
    stopping.resolve();
  });

  it('says the launching state once in a live region', async () => {
    const launch = deferred<void>();
    vi.mocked(playGame).mockReturnValueOnce(launch.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);

    await user.click(play);

    const region = within(actions()).getByRole('status');
    expect(region.textContent?.trim()).toBe(msg('games.mainActionLaunching'));
    launch.resolve();
  });
});

describe('GameDetails main action: a failed stop', () => {
  // The toast can land after the page was left: it names the game, then gives the code's reason.
  it.each(['ru', 'en'] as const)("%s: says which game could not be stopped and the code's reason", async (lang) => {
    locale.set(lang);
    onTestFinished(() => locale.set('ru'));
    runningGames.set(new Set(['g1']));
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('typhon:library.process_gone: процесс не найден'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await mainAction(msg('games.stop')));

    const action = msg('games.errorStopFailedFor', { title: 'Hades' });
    const said = lang === 'ru'
      ? msg('common.failedReason', { action, reason: msg('library.process_gone') })
      : msg('common.failedReasonSentence', { action, reason: msg('library.process_gone') });
    await vi.waitFor(() => expect(get(toasts).map((item) => item.message)).toContain(said));
  });
});

// Each of the page's actions can answer after the page was left: its toast names the game and the action,
// then the code's reason.
describe('GameDetails: a failed action of the page says which and for which game', () => {
  const danger = () => get(toasts).filter((item) => item.kind === 'danger').map((item) => item.message);
  const said = (action: Parameters<typeof msg>[0], code: Parameters<typeof msg>[0]) =>
    msg('common.failedReason', { action: msg(action, { title: 'Hades' }), reason: msg(code) });

  it('Play', async () => {
    vi.mocked(playGame).mockRejectedValueOnce(new Error('typhon:library.executable_missing: нет файла'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await mainAction(playName));

    await vi.waitFor(() => expect(danger()).toContain(said('games.errorPlayFailedFor', 'library.executable_missing')));
  });

  it('Play with a profile', async () => {
    libraryGames.set([{ ...hades, profiles: [{ id: 'p1', name: 'DirectX 11', executable: 'dx11.exe' }] } as unknown as LibraryGame]);
    vi.mocked(playGameProfile).mockRejectedValueOnce(new Error('typhon:library.profile_not_found: нет профиля'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await mainAction(playName);

    await user.click(within(actions()).getByRole('button', { name: msg('games.playProfileChoose') }));
    await user.click(await screen.findByRole('menuitemradio', { name: 'DirectX 11' }));

    await vi.waitFor(() => expect(danger()).toContain(said('games.errorPlayFailedFor', 'library.profile_not_found')));
  });

  it('Add to library', async () => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    vi.mocked(addCatalogGame).mockRejectedValueOnce(new Error('typhon:library.state_unreadable: unreadable'));
    const { user } = renderDom(GameDetails, { id: 'c1' });

    await user.click(await mainAction(msg('games.detailAddToLibraryButton')));

    await vi.waitFor(() => expect(danger()).toContain(said('games.addToLibraryFailedFor', 'library.state_unreadable')));
  });

  it.each([
    ['create', {}, 'games.actionShortcutCreate', createShortcut, 'games.shortcutCreateFailedFor'],
    ['remove', { shortcutPath: '/desktop/Hades.lnk' }, 'games.actionShortcutRemove', removeShortcut, 'games.shortcutRemoveFailedFor'],
  ] as const)('the desktop shortcut: %s', async (_, patch, item, call, action) => {
    libraryGames.set([{ ...hades, ...patch } as LibraryGame]);
    vi.mocked(call).mockRejectedValueOnce(new Error('typhon:library.not_installed: не установлена'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await mainAction(playName);

    await user.click(within(actions()).getByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg(item) }));

    await vi.waitFor(() => expect(danger()).toContain(said(action, 'library.not_installed')));
  });
});

// The favourite is said by the page's toast alone: the action, then a library clause.
describe('GameDetails: a failed favourite', () => {
  it('says what failed, then the reason', async () => {
    vi.mocked(setFavorite).mockRejectedValueOnce(new Error('typhon:library.game_not_found: игра не найдена'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await mainAction(msg('games.actionFavoriteAdd')));

    const said = msg('common.failedReason', { action: msg('games.errorFavoriteFailed'), reason: msg('library.game_not_found') });
    await vi.waitFor(() => expect(get(toasts).map((item) => [item.message, item.kind])).toContainEqual([said, 'danger']));
  });
});

describe('GameDetails main action: focus stays on it when it changes', () => {
  it('stays on the same element from Play to Stop while an update is offered', async () => {
    updates.set([update()]);
    vi.mocked(playGame).mockImplementation(async (id) => {
      runningGames.set(new Set([id]));
    });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);
    play.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(play.textContent).toContain(msg('games.stop')));
    expect(play.isConnected).toBe(true);
    expect(document.activeElement).toBe(play);
  });

  it('moves from the profile chooser to the main action when the chooser goes with the launch', async () => {
    libraryGames.set([{ ...hades, profiles: [{ id: 'p1', name: 'DirectX 11', executable: 'dx11.exe' }] } as unknown as LibraryGame]);
    vi.mocked(playGameProfile).mockImplementation(async (id) => {
      runningGames.set(new Set([id]));
      return true;
    });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const play = await mainAction(playName);
    const chooser = within(actions()).getByRole('button', { name: msg('games.playProfileChoose') });
    chooser.focus();

    await user.keyboard('{Enter}');
    await user.click(await screen.findByRole('menuitemradio', { name: 'DirectX 11' }));

    await vi.waitFor(() => expect(chooser.isConnected).toBe(false));
    expect(playGameProfile).toHaveBeenCalledWith('g1', 'p1');
    await vi.waitFor(() => expect(document.activeElement).toBe(play));
  });

  it('stays on the same element when Retry download turns into the download progress', async () => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    downloads.set([download({ status: 'failed', error: '' })]);
    vi.mocked(resumeDownload).mockImplementation(async () => {
      downloads.set([download({ status: 'downloading', progress: 0.1 })]);
    });
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const retry = await mainAction(msg('games.hubRetryDownload'));
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(retry.textContent).toContain(msg('state.downloadsStatusDownloading')));
    expect(retry.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
  });

  it('moves from Update to the main action when the update starts and Update goes', async () => {
    updates.set([update({ plan })]);
    renderDom(GameDetails, { id: 'g1' });
    const lead = await mainAction(playName);
    const button = await mainAction(msg('games.mainActionUpdate'));
    button.focus();

    updates.set([update({ plan, state: 'updating', step: 'download', progress: 0.2 })]);

    await vi.waitFor(() => expect(button.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(lead));
    expect(lead.getAttribute('aria-busy')).toBe('true');
  });

  it('moves from Add to library to the main action when the game joins the library', async () => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    const added = { ...hades, id: 'g9', installedAt: '', uninstalled: true, executable: '' } as unknown as LibraryGame;
    vi.mocked(addCatalogGame).mockImplementation(async () => {
      libraryGames.set([added]);
      return added;
    });
    vi.mocked(getReleasesForGame).mockResolvedValue([release('r1', 'c1', 'Hades')]);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const lead = await mainAction(msg('games.primaryDownload'));
    const add = await mainAction(msg('games.detailAddToLibraryButton'));
    add.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(add.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(lead));
  });

  // A held main button (LeadAction's `reason`) stays focusable: it takes the focus and says why it waits.
  it.each([
    ['no source has it', undefined, 'games.primaryUnavailable', 'games.primaryUnavailableReason'],
    ['it never came out on PC', ['PlayStation 2'], 'games.primaryNotOnPc', 'games.primaryNotOnPcReason'],
  ] as const)('moves from Add to library to the held main action when %s', async (_, platforms, label, reason) => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades', platforms } as CatalogGame);
    vi.mocked(getMetadataView).mockImplementation(async (id) => view({ game: { id, title: 'Hades', platforms } as CatalogGame }));
    const added = { ...hades, id: 'g9', installedAt: '', uninstalled: true, executable: '' } as unknown as LibraryGame;
    vi.mocked(addCatalogGame).mockImplementation(async () => {
      libraryGames.set([added]);
      return added;
    });
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const lead = await mainAction(msg(label));
    const add = await mainAction(msg('games.detailAddToLibraryButton'));
    add.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(add.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(lead));
    expect(lead.textContent).toContain(msg(label));
    expect(lead.getAttribute('aria-disabled')).toBe('true');
    expect(description(lead)).toBe(msg(reason));
  });
});

describe('GameDetails main action: a game with nothing to download', () => {
  it.each([
    ['no source has it', undefined, 'games.primaryUnavailable', 'games.primaryUnavailableReason'],
    ['it never came out on PC', ['PlayStation 2'], 'games.primaryNotOnPc', 'games.primaryNotOnPcReason'],
  ] as const)('when %s, holds the main button and says why', async (_, platforms, label, reason) => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades', platforms } as CatalogGame);
    vi.mocked(getMetadataView).mockImplementation(async (id) => view({ game: { id, title: 'Hades', platforms } as CatalogGame }));
    renderDom(GameDetails, { id: 'c1' });

    const lead = await mainAction(msg(label));

    expect(tabbable(lead)).toBe(true);
    expect(lead.getAttribute('aria-disabled')).toBe('true');
    expect(description(lead)).toBe(msg(reason));
  });
});

describe('GameDetails main action: an installed game with another download of it', () => {
  it.each(['paused', 'queued', 'downloading'] as const)(
    'keeps Play while that download is %s',
    async (status) => {
      downloads.set([download({ status })]);
      renderDom(GameDetails, { id: 'g1' });

      expect(await mainAction(playName)).toBeTruthy();
    },
  );
});

describe('GameDetails main action: an installed game without an executable', () => {
  it('offers no Play without an executable, and points to choosing one in the properties', async () => {
    libraryGames.set([{ ...hades, executable: '' }]);
    const { user } = renderDom(GameDetails, { id: 'g1' });

    const choose = await mainAction(msg('games.mainActionChooseExecutable'));
    expect(within(actions()).queryByRole('button', { name: playName })).toBeNull();
    await user.click(choose);

    expect(playGame).not.toHaveBeenCalled();
    expect(get(gamePropertiesTarget)).toEqual({ gameId: 'g1' });
    expect(selectGameExecutable).not.toHaveBeenCalled();
  });
});

// The properties dialog closes at once on a card with no install folder (GamePropertiesModal), so the
// main action picks the file itself there, as the Installed list's row does: through the game's file
// write slot (lib/game/fileWrites), held while another surface writes that game's files.
describe('GameDetails main action: choosing the executable of a game with no install folder', () => {
  const loose = { ...hades, executable: '', installDir: '' } as LibraryGame;
  const path = 'C:\\Games\\Hades\\Hades.exe';
  const other = {};
  let ends: (() => void)[] = [];
  const toastsOf = (kind: string) => get(toasts).filter((item) => item.kind === kind).map((item) => item.message);

  beforeEach(() => {
    vi.mocked(selectGameExecutable).mockReset().mockResolvedValue('');
    vi.mocked(setExecutable).mockReset();
    libraryGames.set([loose]);
  });

  afterEach(() => {
    for (const end of ends) end();
    ends = [];
    expect(fileWrites.of('g1')).toBeNull();
  });

  it('opens the file picker through the slot, busy until the answer, and saves the file', async () => {
    const picking = deferred<string>();
    vi.mocked(selectGameExecutable).mockReturnValueOnce(picking.promise);
    vi.mocked(setExecutable).mockResolvedValueOnce({ ...loose, executable: path });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const choose = await mainAction(msg('games.mainActionChooseExecutable'));

    await user.click(choose);

    expect(selectGameExecutable).toHaveBeenCalledWith(msg('games.installedChooseExeDialog', { title: 'Hades' }), '', '');
    expect(get(gamePropertiesTarget)).toBeNull();
    expect(fileWrites.of('g1')).toMatchObject({ kind: 'exe' });
    expect(choose.getAttribute('aria-busy')).toBe('true');
    await user.click(choose);
    expect(selectGameExecutable).toHaveBeenCalledTimes(1);

    picking.resolve(path);

    await vi.waitFor(() => expect(setExecutable).toHaveBeenCalledWith('g1', path));
    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
    expect(toastsOf('success')).toEqual([msg('games.installedExeSavedToast', { title: 'Hades' })]);
  });

  it('says nothing and writes nothing when no file is chosen', async () => {
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await mainAction(msg('games.mainActionChooseExecutable')));

    await vi.waitFor(() => expect(fileWrites.of('g1')).toBeNull());
    expect(selectGameExecutable).toHaveBeenCalledTimes(1);
    expect(setExecutable).not.toHaveBeenCalled();
    expect(get(toasts)).toEqual([]);
  });

  it('says a refused file in the words of the Installed list, naming the game', async () => {
    vi.mocked(selectGameExecutable).mockResolvedValueOnce(path);
    vi.mocked(setExecutable).mockRejectedValueOnce(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await mainAction(msg('games.mainActionChooseExecutable')));

    await vi.waitFor(() => expect(toastsOf('danger')).toEqual([msg('games.installedChooseExeFailedFor', { title: 'Hades' })]));
    expect(fileWrites.of('g1')).toBeNull();
  });

  it.each([
    [{ kind: 'compat' }],
    [{ kind: 'exe', how: 'browse' }],
    [{ kind: 'saves', how: 'browse' }],
  ] as const)('is held with the words of the write that runs (%o); a press opens nothing', async (write: FileWrite) => {
    const end = fileWrites.start('g1', write, other);
    if (!end) throw new Error('a write of g1 already runs');
    ends.push(end);
    const { user } = renderDom(GameDetails, { id: 'g1' });

    const choose = await mainAction(msg('games.mainActionChooseExecutable'));
    expect(tabbable(choose)).toBe(true);
    expect(choose.getAttribute('aria-disabled')).toBe('true');
    expect(description(choose)).toBe(msg(fileWriteHeld[write.kind]));
    await user.click(choose);

    expect(selectGameExecutable).not.toHaveBeenCalled();
    expect(get(gamePropertiesTarget)).toBeNull();
  });
});

describe("GameDetails main action: work on an installed game's files", () => {
  it('shows a repair of its files as progress and offers no Play; a press does nothing', async () => {
    verifications.set({ g1: { gameId: 'g1', running: false, repairing: true, progress: 0.4 } as VerifyState });
    const { user } = renderDom(GameDetails, { id: 'g1' });

    const lead = await mainAction(new RegExp(msg('games.mainActionRepairing')));
    expect(within(actions()).queryByRole('button', { name: playName })).toBeNull();
    await user.click(lead);

    expect(playGame).not.toHaveBeenCalled();
  });

  it('can start the game during a read-only check, just like the library', async () => {
    verifications.set({ g1: { gameId: 'g1', running: true, repairing: false, progress: 0.4 } as VerifyState });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await user.click(await mainAction(playName));
    expect(playGame).toHaveBeenCalledExactlyOnceWith('g1');
  });

  it('keeps Stop for a game that already runs while its files are checked', async () => {
    runningGames.set(new Set(['g1']));
    verifications.set({ g1: { gameId: 'g1', running: true, repairing: false, progress: 0.4 } as VerifyState });
    renderDom(GameDetails, { id: 'g1' });

    expect(await mainAction(msg('games.stop'))).toBeTruthy();
  });

  it('shows a move of its files as progress and offers no Play; a press does nothing', async () => {
    moves.set([{ id: 'm1', scope: 'game', stage: 'copy', gameId: 'g1', title: 'Hades', copiedBytes: 50, totalBytes: 100 } as MoveJob]);
    const { user } = renderDom(GameDetails, { id: 'g1' });

    const lead = await mainAction(new RegExp(msg('games.mainActionMoving')));
    expect(within(actions()).queryByRole('button', { name: playName })).toBeNull();
    await user.click(lead);

    expect(playGame).not.toHaveBeenCalled();
  });

  it.each([
    ['its own move runs after the move of another game', { id: 'm2', scope: 'game', gameId: 'g1', title: 'Hades' }],
    ['the whole library moves after the move of another game', { id: 'm2', scope: 'library', title: '' }],
  ] as const)('holds Play while %s', async (_, held) => {
    moves.set([
      { id: 'm1', scope: 'game', stage: 'copy', gameId: 'other', title: 'Celeste', copiedBytes: 10, totalBytes: 100 } as MoveJob,
      { ...held, stage: 'copy', copiedBytes: 50, totalBytes: 100 } as MoveJob,
    ]);
    renderDom(GameDetails, { id: 'g1' });

    await mainAction(new RegExp(msg('games.mainActionMoving')));
    expect(within(actions()).queryByRole('button', { name: playName })).toBeNull();
  });

  it('keeps Play while only another game moves', async () => {
    moves.set([{ id: 'm1', scope: 'game', stage: 'copy', gameId: 'other', title: 'Celeste', copiedBytes: 10, totalBytes: 100 } as MoveJob]);
    renderDom(GameDetails, { id: 'g1' });

    expect(await mainAction(playName)).toBeTruthy();
  });
});

describe('GameDetails main action for a catalog alias', () => {
  it.each(['old-id', 'sibling-id'])('tracks a download started under %s', async (origin) => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', aliasIds: ['old-id', 'sibling-id'], title: 'Hades' } as CatalogGame);
    downloads.set([download({ origin: { gameId: origin } })]);
    renderDom(GameDetails, { id: 'old-id' });

    await vi.waitFor(() => expect(getReleasesForGame).toHaveBeenCalledWith('c1'));
    const lead = await mainAction(new RegExp(msg('state.downloadsStatusDownloading')));
    expect(lead.getAttribute('aria-busy')).toBe('true');
    expect(lead.textContent).toContain('37%');
  });
});

describe('GameDetails main action: an install in progress', () => {
  it('wins over a running download of the game, and without a known size claims no percentage', async () => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    downloads.set([download({ status: 'downloading', progress: 0.5 })]);
    installations.set([
      { id: 'i1', downloadId: 'd1', gameId: '', name: 'Hades', status: 'installing', bytesTotal: 0, bytesDone: 0, progress: 0.3, silent: false, startedAt: '2026-02-02T00:00:00Z' } as Installation,
    ]);
    renderDom(GameDetails, { id: 'c1' });

    const lead = await mainAction(msg('state.installStatusInstalling'));
    expect(lead.getAttribute('aria-busy')).toBe('true');
    expect(lead.textContent).not.toContain('%');
    expect(lead.textContent).not.toContain(msg('state.downloadsStatusDownloading'));
  });
});

describe('GameDetails main action: a finished download of a game not installed', () => {
  it('installs the newest one, not the first in the list', async () => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    downloads.set([
      download({ id: 'old', status: 'failed', addedAt: '2026-01-01T00:00:00Z', error: '' }),
      download({ id: 'new', status: 'completed', addedAt: '2026-03-01T00:00:00Z' }),
    ]);
    renderDom(GameDetails, { id: 'c1' });

    expect(await mainAction(msg('games.primaryInstall'))).toBeTruthy();
    expect(within(actions()).queryByRole('button', { name: msg('games.hubRetryDownload') })).toBeNull();
  });
});

describe('GameDetails main action in English', () => {
  it('says Downloading, not Loading, for a running download', async () => {
    locale.set('en');
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    downloads.set([download({ status: 'downloading' })]);
    renderDom(GameDetails, { id: 'c1' });

    await vi.waitFor(() => expect(actions().textContent).toContain('Downloading'));
    expect(actions().textContent).not.toContain('Loading');
  });
});

describe('GameDetails main action: Update', () => {
  it('without a plan is busy while the plan is prepared, then opens the confirm; a second press does nothing', async () => {
    updates.set([update()]);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const button = await mainAction(msg('games.mainActionUpdate'));

    await user.click(button);
    await user.click(button);

    expect(prepareUpdatePlan).toHaveBeenCalledTimes(1);
    expect(button.getAttribute('aria-busy')).toBe('true');
    updates.set([update({ planning: true })]);
    updates.set([update({ planning: false, plan })]);

    expect(await screen.findByRole('dialog', { name: msg('ui.updateGameTitle') })).toBeTruthy();
    expect(button.getAttribute('aria-busy')).toBeNull();
  });

  it('is pressable again when the plan request fails or the preparation ends without a plan', async () => {
    updates.set([update()]);
    vi.mocked(prepareUpdatePlan).mockRejectedValueOnce(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const button = await mainAction(msg('games.mainActionUpdate'));

    await user.click(button);

    await vi.waitFor(() => expect(get(toasts).map((item) => item.message)).toContain(msg('errUpdates.fallback')));
    expect(button.getAttribute('aria-busy')).toBeNull();

    await user.click(button);
    expect(button.getAttribute('aria-busy')).toBe('true');
    updates.set([update({ planning: true })]);
    updates.set([update({ planning: false, error: 'typhon:updates.no_target' })]);

    await vi.waitFor(() => expect(button.getAttribute('aria-busy')).toBeNull());
    expect(screen.queryByRole('dialog', { name: msg('ui.updateGameTitle') })).toBeNull();
    expect(prepareUpdatePlan).toHaveBeenCalledTimes(2);
  });

  it('pressed on the Screenshots tab goes to the overview and opens the confirm', async () => {
    updates.set([update({ plan })]);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const button = await mainAction(msg('games.mainActionUpdate'));
    await user.click(screen.getByRole('tab', { name: msg('games.detailTabScreenshots') }));

    await user.click(button);

    expect(await screen.findByRole('dialog', { name: msg('ui.updateGameTitle') })).toBeTruthy();
    expect(screen.getByRole('tab', { name: msg('games.detailTabOverview') }).getAttribute('aria-selected')).toBe('true');
  });
});

describe('GameDetails main action: Other versions', () => {
  const sequel: RelatedReleases = {
    game: { id: 'c2', title: 'Hades II', relation: 'sequel' as RelatedReleases['game']['relation'] },
    gameId: 'g2',
    onPc: true,
    groups: [release('r2', 'c2', 'Hades II')],
  };

  it('pressed on the Screenshots tab goes to the overview and brings the block into view', async () => {
    const scrolled: Element[] = [];
    const original = Element.prototype.scrollIntoView;
    // jsdom does not scroll: the element asked to come into view is what the test reads.
    Element.prototype.scrollIntoView = vi.fn(function (this: Element) {
      scrolled.push(this);
    });
    onTestFinished(() => {
      Element.prototype.scrollIntoView = original;
    });
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    vi.mocked(getMetadataView).mockResolvedValue(view({ screenshots: [{ id: 's1', url: 'https://example.test/s1.jpg' }] as MetadataView['screenshots'] }));
    vi.mocked(getRelatedReleases).mockResolvedValue([sequel]);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const button = await mainAction(msg('games.primaryOtherVersions'));
    await user.click(await screen.findByRole('tab', { name: msg('games.detailTabScreenshots') }));

    await user.click(button);

    await vi.waitFor(() => expect(scrolled.some((node) => node.textContent?.includes('Hades II'))).toBe(true));
  });
});
