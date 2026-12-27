// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames } from '../stores/library';
import { render, screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { installErrorText } from '../install/installErrors';
import { focusControl } from './navigation';
import { startDownloadFrom, pauseDownload, resumeDownload, cancelDownload, forceStartDownload, removeDownload, fetchMetadata, type Download, type TorrentInfo } from '../services/downloads';
import type { Installation, InstallStatus } from '../services/install';
import type { LibraryGame } from '../services/library';
import { getMetadataView, type MetadataView } from '../services/metadata';
import { getSettings, proposeLibraryPath, setupLibrary, type Settings } from '../services/settings';
import { getCatalogGame, getReleasesForGame, prepareReleaseDownload, type CatalogGame, type ReleaseGroup } from '../services/sources';
import { appInfo, type AppInfo } from '../services/system';
import { downloads, requestDownloadAction } from '../stores/downloads';
import { installations } from '../stores/install';
import { settings } from '../stores/settings';
import { toasts } from '../stores/toasts';
import { user } from '../testing/dom';
import DownloadsPage from './components/DownloadsPage.svelte';
import GamePage from './components/GamePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/metadata')>()),
  getMetadataView: vi.fn(),
  ensureMetadataFresh: vi.fn(async () => false),
}));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  getCatalogGame: vi.fn(),
  getReleasesForGame: vi.fn(),
  prepareReleaseDownload: vi.fn(),
}));
vi.mock('../services/downloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/downloads')>()),
  fetchMetadata: vi.fn(),
  pauseDownload: vi.fn(), resumeDownload: vi.fn(), cancelDownload: vi.fn(), forceStartDownload: vi.fn(), removeDownload: vi.fn(),
  startDownloadFrom: vi.fn(),
  discardMetadata: vi.fn(async () => {}),
  cancelFetchMetadata: vi.fn(async () => {}),
}));
vi.mock('../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/settings')>()),
  setupLibrary: vi.fn(),
  proposeLibraryPath: vi.fn(async (parent: string) => `${parent}/Typhon Library`),
}));
vi.mock('../services/system', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/system')>()),
  appInfo: vi.fn(),
}));

const image: TorrentInfo = {
  infoHash: 'feed123',
  name: 'Hades (PS2)',
  totalBytes: 100,
  files: [{ path: 'hades.iso', size: 100, selected: true, bytesDone: 0 }],
};

function release(platform = ''): ReleaseGroup {
  return {
    sourceName: 'Source',
    release: {
      id: 'r1', sourceId: 's1', rawTitle: 'Hades', title: 'Hades', normalizedTitle: 'hades', canonicalGameId: 'c1',
      version: '1.0', size: 100, uploadedAt: null, uris: ['magnet:?xt=urn:btih:feed123'], platform,
    } as ReleaseGroup['release'],
  };
}

function download(status: Download['status']): Download {
  return {
    id: 'd1', name: 'Hades', type: 'torrent', source: '', infoHash: 'feed123', destination: '/downloads/hades',
    status, progress: status === 'completed' ? 1 : 0.4, downloaded: 40, total: 100, downloadSpeed: 0, uploadSpeed: 0,
    etaSeconds: -1, seeders: 0, peers: 0, files: [], seeding: false, stalled: false, stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z', completedAt: null, error: '', origin: { gameId: 'c1' },
  };
}

function install(status: InstallStatus, error = ''): Installation {
  return {
    id: 'i1', downloadId: 'd1', gameId: '', name: 'Hades', type: 'portable', status, mode: '',
    sourcePath: '', contentRoot: '', destination: '', installerPath: '', workingDir: '', archivePath: '',
    progress: 0, currentFile: '', bytesDone: 0, bytesTotal: 0, executable: '', candidates: [], detectedVersion: '',
    versionSource: '', startedAt: '2026-09-08T01:00:01Z', completedAt: null, error, engine: '', silent: false,
  };
}

let app: HTMLDivElement;

beforeEach(async () => {
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(function (this: Element) {
    return [{ left: 0, top: 0, right: 10, bottom: 10, width: 10, height: 10, x: 0, y: 0, toJSON: () => ({}) }] as unknown as DOMRectList;
  });
  app = document.createElement('div');
  document.body.append(app);
  libraryGames.set([]);
  settings.set({ ...(await getSettings()), libraryPath: '/library', downloadsPath: '/downloads' });
  vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
  vi.mocked(getMetadataView).mockResolvedValue({
    game: { id: 'c1', title: 'Hades' } as CatalogGame, cover: '', hero: '', heroIsPoster: false, screenshots: [],
    resolved: true, stale: false, provider: 'igdb', match: 'idle', storeLinks: {},
  } as MetadataView);
  vi.mocked(getReleasesForGame).mockResolvedValue([release()]);
  vi.mocked(prepareReleaseDownload).mockResolvedValue({ uri: 'magnet:?xt=urn:btih:feed123', name: 'Hades', releaseId: 'r1', sourceId: 's1', gameId: 'c1' });
  vi.mocked(fetchMetadata).mockResolvedValue(image);
  vi.mocked(appInfo).mockResolvedValue({ version: '2.0.0', platform: 'darwin', arch: 'arm64', devMock: true, portable: false, dataDir: '/data' } satisfies AppInfo);
});

afterEach(() => {
  app.remove();
  settings.set(null);
  downloads.set([]);
  installations.set([]);
  libraryGames.set([]);
  toasts.set([]);
  vi.mocked(getCatalogGame).mockReset();
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(getReleasesForGame).mockReset();
  vi.mocked(prepareReleaseDownload).mockReset();
  vi.mocked(fetchMetadata).mockReset();
  vi.mocked(startDownloadFrom).mockReset();
  vi.mocked(setupLibrary).mockReset();
  vi.restoreAllMocks();
});

function renderPage(props: Partial<{ id: string; ondownloads: () => void; onlaunch: (id: string) => Promise<boolean>; requestText: () => Promise<string | null> }> = {}) {
  return render(GamePage, {
    target: app,
    props: { id: 'c1', onback: vi.fn(), ondownloads: vi.fn(), onlaunch: vi.fn(async () => true), requestText: vi.fn(async () => null), ...props },
  });
}

const installCard = () => document.querySelector<HTMLElement>('.install-card');

async function releaseCard() {
  await user().click(await screen.findByRole('tab', { name: new RegExp(msg('bp.game.tabReleases')) }));
  return vi.waitFor(() => {
    const found = document.querySelector<HTMLButtonElement>('[data-bp-focus="game:release:r1"]');
    expect(found).not.toBeNull();
    return found!;
  });
}

describe('Big Picture game page: the install card', () => {
  it.each([
    ['cancelled', 'downloads.done.cancelled'],
    ['interrupted', 'downloads.done.interrupted'],
  ] as const)('says a %s install as stopped, as the desktop does, without an error box', async (status, words) => {
    downloads.set([download('completed')]);
    installations.set([install(status)]);
    renderPage();

    const card = await vi.waitFor(() => {
      expect(installCard()).not.toBeNull();
      return installCard()!;
    });
    expect(card.textContent).toContain(msg(words));
    expect(card.textContent).not.toContain(msg('bp.game.installFailed'));
    expect(card.querySelector('[role="alert"], .install-error')).toBeNull();
  });

  it('says a failed install with its reason in the error box, worded as the desktop rows', async () => {
    const error = 'typhon:install.installer_failed: exit 4';
    downloads.set([download('completed')]);
    installations.set([install('failed', error)]);
    renderPage();

    const box = await vi.waitFor(() => {
      const found = installCard()?.querySelector('[role="alert"]');
      expect(found).toBeTruthy();
      return found!;
    });
    expect(box.textContent?.trim()).toBe(msg('downloads.done.failed', { error: installErrorText(error) }));
  });
});

describe('Big Picture game page: a release pressed while the game downloads', () => {
  it.each([
    ['a download', () => downloads.set([download('downloading')])],
    ['an install', () => { downloads.set([download('completed')]); installations.set([install('installing')]); }],
  ] as const)('leads to the running transfer and says so on the card while %s of the game runs, instead of ignoring the press', async (_, arrange) => {
    arrange();
    const ondownloads = vi.fn();
    renderPage({ ondownloads });

    const card = await releaseCard();
    expect(card.textContent).toContain(msg('bp.game.installContinue'));
    card.focus();
    await user().keyboard('{Enter}');

    expect(ondownloads).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(prepareReleaseDownload).not.toHaveBeenCalled();
  });

  it.each(['download', 'installation'])('continues an active %s even when a newer row already finished', async (kind) => {
    downloads.set([
      download(kind === 'installation' ? 'completed' : 'paused'),
      { ...download('completed'), id: 'd2', addedAt: '2026-09-09T00:00:00Z' },
    ]);
    if (kind === 'installation') {
      installations.set([
        { ...install('installing'), startedAt: '2026-09-08T00:00:00Z' },
        { ...install('failed'), id: 'i2', downloadId: 'd2', startedAt: '2026-09-09T00:00:00Z' },
      ]);
    }
    const ondownloads = vi.fn();
    renderPage({ ondownloads });

    const card = await releaseCard();
    expect(card.textContent).toContain(msg('bp.game.installContinue'));
    await user().click(card);
    expect(ondownloads).toHaveBeenCalledOnce();
    expect(prepareReleaseDownload).not.toHaveBeenCalled();
  });

  it('continues the existing download of a catalog alias', async () => {
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', aliasIds: ['old-id'], title: 'Hades' } as CatalogGame);
    downloads.set([{ ...download('downloading'), origin: { gameId: 'old-id' } }]);
    const ondownloads = vi.fn();
    renderPage({ ondownloads });

    const card = await releaseCard();
    expect(card.textContent).toContain(msg('bp.game.installContinue'));
    await user().click(card);
    expect(ondownloads).toHaveBeenCalledOnce();
    expect(prepareReleaseDownload).not.toHaveBeenCalled();
  });

  it('opens the download dialog as before when nothing of the game runs', async () => {
    const ondownloads = vi.fn();
    renderPage({ ondownloads });

    const card = await releaseCard();
    expect(card.textContent).toContain(msg('bp.game.releaseDownload'));
    await user().click(card);

    expect(await screen.findByRole('dialog')).toBeTruthy();
    expect(ondownloads).not.toHaveBeenCalled();
  });
});

describe('Big Picture game page: a console image without a library folder', () => {
  it('says the library folder is missing and creates one through the on-screen keyboard', async () => {
    settings.set({ ...(await getSettings()), libraryPath: '', downloadsPath: '/downloads' });
    vi.mocked(getReleasesForGame).mockResolvedValue([release('ps2')]);
    vi.mocked(setupLibrary).mockImplementation(async (parent: string) => ({ ...(get(settings) as Settings), libraryPath: `${parent}/Typhon Library` }));
    const requestText = vi.fn(async () => '/games');
    renderPage({ requestText });

    await user().click(await releaseCard());
    const dialog = await screen.findByRole('dialog');
    await vi.waitFor(() => expect(dialog.textContent).toContain(msg('bp.game.consoleNote')));
    const start = screen.getByRole('button', { name: msg('bp.game.downloadStart') });
    expect(start.hasAttribute('disabled') || start.getAttribute('aria-disabled') === 'true').toBe(true);
    expect(dialog.textContent).toContain(msg('modals.librarySetupIntro'));

    expect(screen.queryByRole('button', { name: msg('modals.librarySetupCreate') })).toBeNull();
    await user().click(screen.getByRole('button', { name: msg('modals.librarySetupTypePath') }));
    expect(requestText).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(dialog.textContent).toContain('/games/Typhon Library'));
    expect(setupLibrary).not.toHaveBeenCalled();

    const create = screen.getByRole('button', { name: msg('modals.librarySetupCreate') });
    create.focus();
    await user().keyboard('{Enter}');

    expect(setupLibrary).toHaveBeenCalledWith('/games');
    await vi.waitFor(() => expect(dialog.textContent).not.toContain(msg('modals.librarySetupIntro')));
    expect(start.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(start);
  });

  it('uses the new downloads folder immediately when creating the first PC library', async () => {
    settings.set({ ...(await getSettings()), libraryPath: '', downloadsPath: '' });
    vi.mocked(setupLibrary).mockImplementation(async () => ({
      ...(get(settings) as Settings), libraryPath: '/games/Typhon Library', downloadsPath: '/games/Typhon Library/Downloads',
    }));
    renderPage({ requestText: vi.fn(async () => '/games') });
    const keys = user();
    await keys.click(await releaseCard());
    await keys.click(await screen.findByRole('button', { name: msg('modals.librarySetupTypePath') }));
    await keys.click(await screen.findByRole('button', { name: msg('modals.librarySetupCreate') }));
    const start = screen.getByRole('button', { name: msg('bp.game.downloadStart') });
    expect(start.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(start);
    expect(screen.getByRole('dialog').textContent).toContain('/games/Typhon Library/Downloads');
  });

  it('hands focus to Start when settings:updated arrives before the setup call returns', async () => {
    const next = { ...(await getSettings()), libraryPath: '/games', downloadsPath: '/games/Downloads' };
    settings.set({ ...next, libraryPath: '', downloadsPath: '' });
    let finish!: (value: Settings) => void;
    vi.mocked(setupLibrary).mockReturnValueOnce(new Promise<Settings>((resolve) => { finish = resolve; }));
    renderPage({ requestText: vi.fn(async () => '/games') });
    const keys = user();
    await keys.click(await releaseCard());
    await keys.click(await screen.findByRole('button', { name: msg('modals.librarySetupTypePath') }));
    await keys.click(await screen.findByRole('button', { name: msg('modals.librarySetupCreate') }));
    settings.set(next);
    const start = screen.getByRole('button', { name: msg('bp.game.downloadStart') });
    try {
      await vi.waitFor(() => expect(document.activeElement === start).toBe(true));
    } finally {
      finish(next);
    }
  });

  it('offers the same setup for a PC release, whose Start waits for the library', async () => {
    settings.set({ ...(await getSettings()), libraryPath: '', downloadsPath: '/downloads' });
    renderPage();

    await user().click(await releaseCard());
    const dialog = await screen.findByRole('dialog');
    await vi.waitFor(() => expect(dialog.textContent).toContain(msg('modals.librarySetupIntro')));
    expect(screen.getByRole('button', { name: msg('modals.librarySetupTypePath') })).toBeTruthy();
    expect(screen.getByRole('button', { name: msg('modals.librarySetupBrowse') })).toBeTruthy();
    const start = screen.getByRole('button', { name: msg('bp.game.downloadStart') });
    expect(start.hasAttribute('disabled')).toBe(false);
    expect(start.getAttribute('aria-disabled')).toBe('true');
    const reasonText = document.getElementById(start.getAttribute('aria-describedby')!);
    expect(reasonText?.hidden).toBe(false);
    expect(reasonText?.textContent).toBe(msg('bp.game.librarySetupRequired'));
    focusControl(start);
    expect(document.activeElement).toBe(start);
    await user().keyboard('{Enter}');
    expect(startDownloadFrom).not.toHaveBeenCalled();
  });

  it('says a library that could not be created, and keeps the choice open', async () => {
    settings.set({ ...(await getSettings()), libraryPath: '', downloadsPath: '/downloads' });
    vi.mocked(getReleasesForGame).mockResolvedValue([release('ps2')]);
    vi.mocked(setupLibrary).mockRejectedValue(new Error('read-only'));
    renderPage({ requestText: vi.fn(async () => '/games') });

    await user().click(await releaseCard());
    await screen.findByRole('dialog');
    await user().click(await screen.findByRole('button', { name: msg('modals.librarySetupTypePath') }));
    await user().click(await screen.findByRole('button', { name: msg('modals.librarySetupCreate') }));

    expect((await screen.findByRole('alert')).textContent?.trim()).toBe(msg('modals.librarySetupCreateFailed'));
    expect(screen.getByRole('button', { name: msg('modals.librarySetupCreate') })).toBeTruthy();
  });
});

describe('Big Picture game page: left while Play starts the game', () => {
  it('says a launch that failed after the page was left in a toast, not on the page that is gone', async () => {
    libraryGames.set([{ id: 'g1', title: 'Hades', canonicalGameId: 'c1', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe' } as LibraryGame]);
    let fail!: (error: unknown) => void;
    const onlaunch = vi.fn(() => new Promise<boolean>((_, reject) => { fail = reject; }));
    const page = renderPage({ id: 'g1', onlaunch });
    await user().click(await screen.findByRole('button', { name: msg('bp.game.launch') }));

    page.unmount();
    fail(new Error('typhon:library.executable_missing: gone'));

    await vi.waitFor(() => expect(get(toasts).length).toBe(1));
    expect(get(toasts)[0].message).toBe(msg('common.failedReasonSentence', { action: msg('games.errorPlayFailedFor', { title: 'Hades' }), reason: msg('library.executable_missing') }));
  });

  it('says nothing more when the launch the left page made was refused without an error', async () => {
    libraryGames.set([{ id: 'g1', title: 'Hades', canonicalGameId: 'c1', uninstalled: false, installDir: '/games/hades', executable: 'Hades.exe' } as LibraryGame]);
    let answer!: (value: boolean) => void;
    const page = renderPage({ id: 'g1', onlaunch: vi.fn(() => new Promise<boolean>((resolve) => { answer = resolve; })) });
    await user().click(await screen.findByRole('button', { name: msg('bp.game.launch') }));

    page.unmount();
    answer(false);
    await Promise.resolve();

    expect(get(toasts)).toEqual([]);
  });
});

describe('Big Picture and desktop share each pending download command', () => {
  const button = (key: string) => document.querySelector<HTMLButtonElement>('[data-bp-focus="' + key + '"]')!;

  it.each([
    ['downloading', 'pause', pauseDownload, 'download:d1:toggle'],
    ['paused', 'resume', resumeDownload, 'download:d1:toggle'],
    ['failed', 'resume', resumeDownload, 'failed:d1:retry'],
    ['downloading', 'cancel', cancelDownload, 'download:d1:cancel'],
    ['queued', 'forceStart', forceStartDownload, 'queue:d1:start'],
    ['completed', 'remove', removeDownload, 'download:d1:remove'],
  ] as const)('shares %s / %s across the queue and game card, including failure feedback', async (status, action, run, focus) => {
    const pending = Promise.withResolvers<void>();
    vi.mocked(run).mockClear().mockReturnValue(pending.promise);
    downloads.set([download(status)]);
    render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
    renderPage();
    const keys = user();
    const desktop = requestDownloadAction('d1', action, { toast: false });
    await keys.click(button(focus));
    if (action === 'cancel' || action === 'remove') await keys.click(button('confirm:accept'));
    if (action === 'pause' || action === 'resume') await keys.click(button('game:download-toggle'));
    if (action === 'cancel') {
      await keys.click(button('game:download-cancel'));
      await keys.click(button('game:dialog:cancel-download-confirm'));
    }

    pending.reject(new Error('offline'));
    expect((await desktop).ok).toBe(false);
    await vi.waitFor(() => expect(screen.queryAllByRole('alert').length).toBeGreaterThan(0));
    expect(run).toHaveBeenCalledExactlyOnceWith('d1');
    expect(get(toasts)).toHaveLength(0);
  });

  it('does not close a second confirmation when the first cancellation finishes', async () => {
    const pending = Promise.withResolvers<void>();
    vi.mocked(cancelDownload).mockReturnValueOnce(pending.promise);
    downloads.set([download('downloading')]);
    renderPage();
    const keys = user();
    await screen.findByRole('heading', { name: 'Hades', level: 1 });
    await keys.click(button('game:download-cancel'));
    await keys.click(button('game:dialog:cancel-download-confirm'));
    await keys.click(button('game:dialog:cancel-download-close'));
    await keys.click(button('game:download-cancel'));
    const next = button('game:dialog:cancel-download-close');
    pending.resolve();
    await vi.waitFor(() => expect(button('game:dialog:cancel-download-confirm').matches(':disabled, [aria-busy=true]')).toBe(false));
    expect(document.activeElement).toBe(next);
  });

  it.each(['metadata', 'verifying', 'completed'] as const)('does not offer a pause or resume rejected during %s', async (status) => {
    downloads.set([download(status)]);
    renderPage();
    await screen.findByRole('heading', { name: 'Hades', level: 1 });
    expect(button('game:download-toggle')).toBeNull();
  });

  it('offers Pause for a queued item', async () => {
    downloads.set([download('queued')]);
    renderPage();
    await screen.findByRole('heading', { name: 'Hades', level: 1 });
    expect(button('game:download-toggle').textContent).toBe(msg('bp.game.downloadPause'));
  });
});
