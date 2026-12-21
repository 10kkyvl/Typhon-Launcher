import { cleanup, screen, within } from '@testing-library/svelte';
import { Events } from '@wailsio/runtime';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg, type MessageKey } from '../../lib/i18n';
import { libraryGames } from '../../lib/stores/library';
import { findEmulatedCover, setExecutable, type LibraryGame } from '../../lib/services/library';
import { missingImages as fetchMissingImages, selectImageFile } from '../../lib/services/emulators';
import {
  cancelDownload,
  deleteDownloadData,
  fetchMetadata,
  removeDownload,
  startDownloadFrom,
  type Download as DownloadItem,
  type DownloadOrigin,
} from '../../lib/services/downloads';
import { downloads } from '../../lib/stores/downloads';
import {
  dismissMetadataMatch,
  ensureMetadataFresh,
  getMetadataView,
  refreshMetadata,
  type MetadataView,
} from '../../lib/services/metadata';
import { metadataAvailable } from '../../lib/stores/metadata';
import { missingImages as missingImagesStore } from '../../lib/stores/missingImages';
import { get } from 'svelte/store';
import {
  getCatalogGame,
  getRelatedReleases,
  getReleasesForGame,
  prepareReleaseDownload,
  type CatalogGame,
  type RelatedReleases,
  type Release,
  type ReleaseGroup,
  type Source,
} from '../../lib/services/sources';
import type { Settings } from '../../lib/services/settings';
import { getVerifyState } from '../../lib/services/updates';
import { inspectDownload, inspectRemoval, removeGame, type RemovalInfo } from '../../lib/services/install';
import { navigate, resetHistory, route } from '../../lib/stores/router';
import { settings } from '../../lib/stores/settings';
import { sources } from '../../lib/stores/sources';
import { toasts } from '../../lib/stores/toasts';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import GameRouteHarness from '../../lib/testing/GameRouteHarness.svelte';
import GameDetails from './GameDetails.svelte';

// A release row's Download is named with its release and source.
const downloadName = new RegExp(`^${msg('ui.download')}`);

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/metadata')>()),
  getMetadataView: vi.fn(),
  refreshMetadata: vi.fn(),
  dismissMetadataMatch: vi.fn(),
  ensureMetadataFresh: vi.fn(),
}));
vi.mock('../../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/sources')>()),
  getCatalogGame: vi.fn(),
  getReleasesForGame: vi.fn(),
  getRelatedReleases: vi.fn(),
  prepareReleaseDownload: vi.fn(),
}));
vi.mock('../../lib/services/downloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/downloads')>()),
  fetchMetadata: vi.fn(),
  startDownloadFrom: vi.fn(),
  cancelDownload: vi.fn(),
  deleteDownloadData: vi.fn(),
  removeDownload: vi.fn(),
  discardMetadata: vi.fn(async () => {}),
}));
vi.mock('../../lib/services/emulators', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/emulators')>()),
  missingImages: vi.fn(async () => []),
  selectImageFile: vi.fn(),
}));
vi.mock('../../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/library')>()),
  setExecutable: vi.fn(),
  findEmulatedCover: vi.fn(),
}));
vi.mock('../../lib/services/install', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/install')>()),
  inspectRemoval: vi.fn(),
  removeGame: vi.fn(),
  inspectDownload: vi.fn(),
}));
vi.mock('../../lib/services/updates', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/updates')>()),
  getVerifyState: vi.fn(async () => null),
}));
vi.mock('../../lib/services/system', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/system')>()),
  appInfo: vi.fn(async () => ({ platform: 'darwin', devMock: false })),
}));

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function view(patch: Partial<MetadataView>): MetadataView {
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

function release(patch: Partial<Release>): Release {
  return {
    id: 'r1', sourceId: 'fixture', rawTitle: 'Raw', title: 'Raw', normalizedTitle: 'raw', canonicalGameId: 'c1',
    version: '', size: 1024, uploadedAt: null, uris: [], matchStatus: 'matched', matchConfidence: 1, matchMethod: 'override',
    availability: 'available', firstSeenAt: '', lastSeenAt: '', createdAt: '',
    ...patch,
  } as Release;
}

const group = (patch: Partial<Release>): ReleaseGroup => ({ sourceName: 'Fixture source', release: release(patch) }) as ReleaseGroup;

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
} as unknown as LibraryGame;

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.mocked(getMetadataView).mockImplementation(async (id) => view({ game: { id, title: '' } as CatalogGame, resolved: false }));
  vi.mocked(getCatalogGame).mockResolvedValue(null);
  vi.mocked(getReleasesForGame).mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockResolvedValue([]);
  libraryGames.set([hades]);
});

afterEach(() => {
  // The page goes first: one left mounted would ask again when the stores below are emptied.
  cleanup();
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(ensureMetadataFresh).mockReset();
  vi.mocked(dismissMetadataMatch).mockReset();
  vi.mocked(refreshMetadata).mockReset();
  metadataAvailable.set(false);
  vi.mocked(getCatalogGame).mockReset();
  vi.mocked(getReleasesForGame).mockReset().mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockReset().mockResolvedValue([]);
  vi.mocked(prepareReleaseDownload).mockReset();
  vi.mocked(fetchMetadata).mockReset();
  vi.mocked(startDownloadFrom).mockReset();
  vi.mocked(selectImageFile).mockReset();
  vi.mocked(setExecutable).mockReset();
  vi.mocked(findEmulatedCover).mockReset();
  vi.mocked(fetchMissingImages).mockReset().mockResolvedValue([]);
  missingImagesStore.set(new Set());
  vi.mocked(cancelDownload).mockReset();
  vi.mocked(deleteDownloadData).mockReset();
  vi.mocked(removeDownload).mockReset();
  vi.mocked(inspectDownload).mockReset();
  vi.mocked(inspectRemoval).mockReset();
  vi.mocked(removeGame).mockReset();
  libraryGames.set([]);
  sources.set([]);
  settings.set(null);
  toasts.set([]);
  resetHistory();
  document.body.replaceChildren();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// Presses Download on a release row, then Start in the add-download dialog it opens, and answers the
// origin the download was started with: what Go records as the game it belongs to.
async function downloadFrom(row: HTMLElement, user: ReturnType<typeof renderDom>['user']): Promise<DownloadOrigin> {
  settings.set({ language: 'ru', libraryPath: '/library', downloadsPath: '/downloads' } as Settings);
  vi.mocked(fetchMetadata).mockResolvedValue({ infoHash: 'hash', name: 'image', totalBytes: 1, files: [{ path: 'game.iso', size: 1 }] } as never);
  vi.mocked(startDownloadFrom).mockResolvedValue(undefined as never);
  await user.click(within(row).getByRole('button', { name: downloadName }));
  const dialog = await screen.findByRole('dialog');
  await user.click(await within(dialog).findByRole('button', { name: msg('modals.addDownloadStart') }));
  await vi.waitFor(() => expect(startDownloadFrom).toHaveBeenCalledTimes(1));
  return vi.mocked(startDownloadFrom).mock.calls[0][3] as DownloadOrigin;
}

describe('GameDetails: whose game a console download from the page is', () => {
  beforeEach(() => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades', coverUrl: 'https://img/hades.jpg' } as CatalogGame);
  });

  it("records the page's own console release under the page's game, its title and cover", async () => {
    vi.mocked(getReleasesForGame).mockResolvedValue([group({ id: 'own', platform: 'ps2', canonicalGameId: 'c1-alias' })]);
    vi.mocked(prepareReleaseDownload).mockResolvedValue({ uri: 'magnet:?xt=urn:btih:own', name: 'Raw', releaseId: 'own', sourceId: 'fixture', gameId: 'c1-alias' });
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const list = (await screen.findAllByRole('button', { name: downloadName }))[0].closest('section') as HTMLElement;

    const origin = await downloadFrom(list, user);

    expect(origin).toMatchObject({ gameId: 'c1', title: 'Hades', cover: 'https://img/hades.jpg', platform: 'ps2', releaseId: 'own' });
  });

  it('records a console release of another version under that version, its title and cover', async () => {
    const original: RelatedReleases = {
      game: { id: 'server-2', title: 'Hades PS2', relation: 'original', coverUrl: 'https://img/ps2.jpg' },
      gameId: 'c2',
      onPc: false,
      groups: [group({ id: 'other', platform: 'ps2', canonicalGameId: 'c2' })],
    };
    vi.mocked(getRelatedReleases).mockResolvedValue([original]);
    vi.mocked(prepareReleaseDownload).mockResolvedValue({ uri: 'magnet:?xt=urn:btih:other', name: 'Raw', releaseId: 'other', sourceId: 'fixture', gameId: 'c2' });
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const section = (await screen.findByRole('heading', { level: 2, name: msg('games.otherVersionsHeading') })).closest('section') as HTMLElement;

    const origin = await downloadFrom(section, user);

    expect(origin).toMatchObject({ gameId: 'c2', title: 'Hades PS2', cover: 'https://img/ps2.jpg', platform: 'ps2', releaseId: 'other' });
  });
});

describe('GameDetails: the sources changing while the page is open', () => {
  const feed = {
    id: 'feed', name: 'Feed', type: 'url', url: 'https://feed', enabled: true, status: 'idle', health: 'healthy',
    lastUpdatedAt: null, lastError: '', fingerprint: 'v1', feedVersion: 1, entries: 1, invalid: 0, matched: 1,
    review: 0, unmatched: 0, createdAt: '',
  } as unknown as Source;
  const lead = () => within(document.querySelector('[data-part="game-actions"]') as HTMLElement).getByRole('button', { name: msg('games.primaryDownload') });

  // A card that is not installed: its title is known at once, so the releases are asked once.
  beforeEach(() => {
    libraryGames.set([{ ...hades, uninstalled: true }]);
    sources.set([feed]);
    vi.mocked(getReleasesForGame).mockResolvedValue([group({ id: 'r1', rawTitle: 'Hades v1' })]);
  });

  it('keeps a retry when sources change before the very first answer', async () => {
    const old = deferred<ReleaseGroup[]>();
    const oldRelated = deferred<RelatedReleases[]>();
    vi.mocked(getReleasesForGame)
      .mockReturnValueOnce(old.promise)
      .mockRejectedValueOnce(new Error('offline'));
    vi.mocked(getRelatedReleases)
      .mockReturnValueOnce(oldRelated.promise)
      .mockRejectedValueOnce(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await vi.waitFor(() => expect(getReleasesForGame).toHaveBeenCalledTimes(1));

    sources.set([{ ...feed, fingerprint: 'v2', entries: 2 } as Source]);
    await vi.waitFor(() => expect(getReleasesForGame).toHaveBeenCalledTimes(2));
    old.resolve([group({ rawTitle: 'Stale release' })]);
    oldRelated.resolve([]);
    await tick();

    const notice = (await screen.findByText(msg('games.detailReleasesFailed'))).closest('.notice') as HTMLElement;
    expect(screen.getByText(msg('games.otherVersionsFailed'))).toBeTruthy();
    expect(screen.queryByText('Stale release')).toBeNull();
    expect(screen.queryByText(msg('games.detailNoReleases'))).toBeNull();
    await user.click(within(notice).getByRole('button', { name: msg('games.catalogRetry') }));
    await vi.waitFor(() => expect(screen.getAllByText('Hades v1').length).toBeGreaterThan(0));
    expect(screen.queryByText(msg('games.detailReleasesFailed'))).toBeNull();
  });

  it('reloads nothing when a refresh sends the same set of sources again', async () => {
    renderDom(GameDetails, { id: 'g1' });
    await vi.waitFor(() => expect(lead()).toBeTruthy());
    expect(getReleasesForGame).toHaveBeenCalledTimes(1);
    expect(getRelatedReleases).toHaveBeenCalledTimes(1);

    sources.set([{ ...feed, status: 'updating' } as Source]);
    await tick();
    sources.set([{ ...feed, lastUpdatedAt: '2026-11-14T10:00:00Z' } as Source]);
    await tick();

    expect(getReleasesForGame).toHaveBeenCalledTimes(1);
    expect(getRelatedReleases).toHaveBeenCalledTimes(1);
  });

  it('reloads on a real change and keeps the list, Download and its focus until the answer', async () => {
    renderDom(GameDetails, { id: 'g1' });
    await vi.waitFor(() => expect(lead()).toBeTruthy());
    const download = lead();
    download.focus();
    const answer = deferred<ReleaseGroup[]>();
    vi.mocked(getReleasesForGame).mockReturnValueOnce(answer.promise);

    sources.set([{ ...feed, fingerprint: 'v2', entries: 2 } as Source]);
    await tick();

    expect(getReleasesForGame).toHaveBeenCalledTimes(2);
    expect(screen.getAllByText('Hades v1')[0]).toBeTruthy();
    expect(download.isConnected).toBe(true);
    expect(download.hasAttribute('disabled')).toBe(false);
    expect(screen.queryByText(msg('games.primaryResolving'))).toBeNull();
    expect(document.activeElement).toBe(download);

    answer.resolve([group({ id: 'r1', rawTitle: 'Hades v1' }), group({ id: 'r2', rawTitle: 'Hades v2' })]);
    expect((await screen.findAllByText('Hades v2'))[0]).toBeTruthy();
    expect(document.activeElement).toBe(download);
  });
});

const toastsOf = (kind: string) => get(toasts).filter((item) => item.kind === kind).map((item) => item.message);
const metaNotice = async () => (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;

describe('GameDetails: a metadata refresh that answers "failed"', () => {
  beforeEach(() => metadataAvailable.set(true));

  it('from the menu says the failure, not "updated"', async () => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: true, match: 'idle' }));
    vi.mocked(refreshMetadata).mockResolvedValueOnce(view({ resolved: true, match: 'failed' }));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await user.click(await screen.findByRole('button', { name: msg('games.moreLabel') }));

    await user.click(await screen.findByRole('menuitem', { name: msg('games.detailMetaRefreshLabel') }));

    await vi.waitFor(() => expect(toastsOf('danger')).toContain(msg('games.detailMetaRefreshError')));
    expect(toastsOf('success')).not.toContain(msg('games.detailMetaRefreshedToast'));
  });

  it("from the failed notice's Retry keeps the notice and its Retry, and says no success", async () => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'failed' }));
    const answer = deferred<MetadataView>();
    vi.mocked(refreshMetadata).mockReturnValueOnce(answer.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = await metaNotice();
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    retry.focus();

    await user.keyboard('{Enter}');
    answer.resolve(view({ resolved: false, match: 'failed' }));

    await vi.waitFor(() => expect(retry.getAttribute('aria-busy')).not.toBe('true'));
    expect(toastsOf('success')).toEqual([]);
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
  });
});

describe('GameDetails: the metadata view that could not be read', () => {
  beforeEach(() => metadataAvailable.set(true));

  it('says so in a notice with Retry, not a toast over a page that looks as if the game had none', async () => {
    vi.mocked(getMetadataView).mockRejectedValueOnce(new Error('typhon:metadata.read_failed: disk'));
    renderDom(GameDetails, { id: 'g1' });

    const notice = await metaNotice();

    expect(notice.textContent).toContain(msg('games.detailMetaLoadError'));
    expect(within(notice).getByRole('button', { name: msg('common.retry') })).toBeTruthy();
    expect(notice.textContent).not.toContain('typhon:');
    expect(toastsOf('danger')).toEqual([]);
  });

  it('reads it again on Retry and shows it, focus on the title', async () => {
    const summary = 'A rogue-like dungeon crawler.';
    vi.mocked(getMetadataView)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(view({ game: { id: 'c1', title: 'Hades', summary } as MetadataView['game'] }));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = await metaNotice();
    within(notice).getByRole('button', { name: msg('common.retry') }).focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    expect(await screen.findByText(summary)).toBeTruthy();
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
    expect(getMetadataView).toHaveBeenCalledTimes(2);
  });

  it('says the failure again when the read fails again, with the focus kept on the busy-then-free Retry', async () => {
    vi.mocked(getMetadataView).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = await metaNotice();
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    const said = notice.querySelector('.message') as HTMLElement;
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(getMetadataView).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(notice.querySelector('.body')?.getAttribute('role')).toBe('status'));
    // A failure that repeats is said afresh: the notice draws its message anew.
    await vi.waitFor(() => expect(said.isConnected).toBe(false));
    expect(notice.querySelector('.message')).not.toBeNull();
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    expect(toastsOf('danger')).toEqual([]);
  });
});

describe('GameDetails: a catalog game that failed to load', () => {
  beforeEach(() => libraryGames.set([]));

  it('is said once, by the page, with the reason its code gives', async () => {
    vi.mocked(getCatalogGame).mockRejectedValue(new Error('typhon:catalog.save_failed: disk'));
    renderDom(GameDetails, { id: 'c9' });

    const failed = await screen.findByRole('heading', { level: 1, name: msg('games.detailCatalogLoadError') });

    expect(failed.closest('.empty')?.textContent).toContain(msg('errMetadata.catalogSaveFailed'));
    expect(toastsOf('danger')).toEqual([]);
  });

  it('does not stack a toast for each Retry that fails again', async () => {
    vi.mocked(getCatalogGame).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'c9' });
    await screen.findByRole('heading', { level: 1, name: msg('games.detailCatalogLoadError') });
    const retry = screen.getByRole('button', { name: msg('common.retry') });

    await user.click(retry);
    await vi.waitFor(() => expect(getCatalogGame).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(retry.getAttribute('aria-busy')).not.toBe('true'));
    await user.click(retry);
    await vi.waitFor(() => expect(getCatalogGame).toHaveBeenCalledTimes(3));
    await vi.waitFor(() => expect(retry.getAttribute('aria-busy')).not.toBe('true'));

    expect(get(toasts)).toEqual([]);
    expect(screen.getByRole('heading', { level: 1, name: msg('games.detailCatalogLoadError') })).toBeTruthy();
  });
});

describe('GameDetails: a page held by its own download whose catalog read failed', () => {
  const own = { id: 'd1', name: 'Hades', status: 'downloading', progress: 0.4, error: '', addedAt: '', completedAt: null, files: [], origin: { gameId: 'c9' } } as unknown as DownloadItem;
  const catalogNotice = async () => (await screen.findByText(msg('games.detailCatalogLoadError'))).closest('.notice') as HTMLElement;

  beforeEach(() => {
    libraryGames.set([]);
    downloads.set([own]);
  });

  afterEach(() => downloads.set([]));

  it('keeps the page and says the failure in a notice with Retry, in the words of the full-page failure', async () => {
    vi.mocked(getCatalogGame).mockRejectedValue(new Error('typhon:catalog.save_failed: disk'));
    renderDom(GameDetails, { id: 'c9' });

    const notice = await catalogNotice();

    expect(screen.getByRole('heading', { level: 1, name: 'Hades' })).toBeTruthy();
    expect(within(notice).getByRole('alert').textContent).toContain(msg('errMetadata.catalogSaveFailed'));
    expect(within(notice).getByRole('button', { name: msg('common.retry') })).toBeTruthy();
    expect(toastsOf('danger')).toEqual([]);
  });

  it('leaves when the retry brings the game, focus on its title', async () => {
    vi.mocked(getCatalogGame)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ id: 'c9', title: 'Hades' } as CatalogGame);
    const { user } = renderDom(GameDetails, { id: 'c9' });
    const notice = await catalogNotice();
    within(notice).getByRole('button', { name: msg('common.retry') }).focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    expect(getCatalogGame).toHaveBeenCalledTimes(2);
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
  });

  it("leaves the metadata notice's Retry its own answer: a refresh that works moves the focus to the title", async () => {
    metadataAvailable.set(true);
    vi.mocked(getCatalogGame).mockRejectedValue(new Error('offline'));
    vi.mocked(getMetadataView).mockResolvedValue(view({ game: { id: 'c9', title: 'Hades' } as CatalogGame, resolved: false, match: 'failed' }));
    vi.mocked(refreshMetadata).mockResolvedValueOnce(view({ game: { id: 'c9', title: 'Hades' } as CatalogGame, resolved: true, match: 'idle' }));
    const { user } = renderDom(GameDetails, { id: 'c9' });
    const catalog = await catalogNotice();
    const meta = await metaNotice();
    within(meta).getByRole('button', { name: msg('common.retry') }).focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(meta.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
    expect(catalog.isConnected).toBe(true);
  });

  it('stays, with its Retry focused, when the retry fails again', async () => {
    vi.mocked(getCatalogGame).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'c9' });
    const notice = await catalogNotice();
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    const said = notice.querySelector('.message') as HTMLElement;
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(getCatalogGame).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(said.isConnected).toBe(false));
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    expect(toastsOf('danger')).toEqual([]);
  });
});

describe('GameDetails: the state of the last file check that could not be read', () => {
  it('is said in a danger toast, with no rejection left unhandled', async () => {
    vi.mocked(getVerifyState).mockRejectedValueOnce(new Error('typhon:updates.not_tracked'));
    renderDom(GameDetails, { id: 'g1' });

    await vi.waitFor(() => expect(toastsOf('danger')).toEqual([msg('errUpdates.updatesNotTracked')]));
  });

  it('falls back to its own words when the code has no text', async () => {
    vi.mocked(getVerifyState).mockRejectedValueOnce(new Error('typhon:updates.something_new: диск'));
    renderDom(GameDetails, { id: 'g1' });

    await vi.waitFor(() => expect(toastsOf('danger')).toEqual([msg('verify.stateReadFailed')]));
  });
});

describe('GameDetails: removing the card from the library', () => {
  const removable = { gameId: 'g1', title: 'Hades', installDir: '', installType: '', method: 'record', owned: false, uninstallUnknown: false, sizeBytes: 0, sizeUnknown: false, dirMissing: true, quietUninstall: false, running: false, busy: false, downloadId: '', downloadPresent: false, downloadSeeding: false, downloadBytes: 0, downloadPath: '' } as RemovalInfo;

  // The page is opened from the library's game route, so where it leaves to is a navigation of its own.
  beforeEach(() => navigate('game', { id: 'g1' }));

  // `goneFirst`: Go announces the card gone (library:updated, which carries the list) before RemoveGame
  // answers; otherwise the list arrives after the answer.
  async function removeFromLibrary(user: ReturnType<typeof renderDom>['user'], goneFirst: boolean) {
    vi.mocked(inspectRemoval).mockResolvedValue(removable);
    vi.mocked(removeGame).mockImplementation(async () => {
      if (goneFirst) libraryGames.set([]);
      else setTimeout(() => libraryGames.set([]));
    });
    await user.click(await screen.findByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg('games.actionRemoveLibrary') }));
    const dialog = await screen.findByRole('dialog');
    const confirm = await within(dialog).findByRole('button', { name: msg('modals.removeGameModeLibraryLabel') });
    await vi.waitFor(() => expect(confirm.hasAttribute('disabled')).toBe(false));
    await user.click(confirm);
    await vi.waitFor(() => expect(removeGame).toHaveBeenCalledTimes(1));
  }

  it.each([true, false])('leaves to the library for a card that was never installed (card gone first: %s)', async (goneFirst) => {
    libraryGames.set([{ ...hades, uninstalled: true, installedAt: null } as unknown as LibraryGame]);
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await removeFromLibrary(user, goneFirst);

    await vi.waitFor(() => expect(get(route).name).toBe('library'));
  });

  it.each([true, false])('leaves to Installed for an installed game (card gone first: %s)', async (goneFirst) => {
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await removeFromLibrary(user, goneFirst);

    await vi.waitFor(() => expect(get(route).name).toBe('installed'));
  });
});

// The page's own listener for metadata pushed by the backend while it is open.
function pushMetadata(next: MetadataView) {
  const call = vi.mocked(Events.On).mock.calls.findLast(([name]) => name === 'metadata:updated');
  if (!call) throw new Error('the page does not listen for metadata');
  (call[1] as (event: { data: MetadataView }) => void)({ data: next });
}

describe('GameDetails: a new hero while the screenshot viewer is open', () => {
  const shots = [1, 2, 3, 4, 5].map((n) => ({ id: `s${n}`, url: `https://img/s${n}.jpg` })) as MetadataView['screenshots'];
  // Without motion the viewer holds the one picture it shows (no fade keeps the previous one).
  const shown = () => [...screen.getByRole('dialog').querySelectorAll('img')].map((img) => img.getAttribute('src')).join(' ');

  beforeEach(() => document.documentElement.classList.add('no-anim'));
  afterEach(() => document.documentElement.classList.remove('no-anim'));

  async function openFourth(user: ReturnType<typeof renderDom>['user']) {
    await user.click(await screen.findByRole('tab', { name: msg('games.detailTabScreenshots') }));
    await vi.waitFor(() => expect(document.querySelectorAll('.shots .shot').length).toBeGreaterThan(3));
    await user.click(document.querySelectorAll<HTMLElement>('.shots .shot')[3]);
    expect(shown()).toBe('https://img/s4.jpg');
  }

  it.each([
    ['a picture outside the gallery', 'https://img/hero.jpg'],
    ['one of the screenshots before it, which leaves the gallery', 'https://img/s1.jpg'],
  ])('keeps the viewer on the same screenshot when the hero becomes %s', async (_, hero) => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ hero: '', screenshots: shots }));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    await openFourth(user);

    pushMetadata(view({ hero, screenshots: shots }));
    await tick();

    expect(shown()).toBe('https://img/s4.jpg');
    await user.keyboard('{ArrowRight}');
    expect(shown()).toBe('https://img/s5.jpg');
  });
});

describe('GameDetails: the image of an emulated game', () => {
  const image = { ...hades, emulation: { platform: 'ps2' }, owned: true, installType: 'console_image', executable: '' } as unknown as LibraryGame;
  let missing: string[];

  beforeEach(() => {
    libraryGames.set([image]);
    missing = ['g1'];
    vi.mocked(fetchMissingImages).mockImplementation(async () => missing);
  });

  it('keeps Pick image focused and busy, not disabled, while the file dialog is open', async () => {
    const picked = deferred<string>();
    vi.mocked(selectImageFile).mockReturnValueOnce(picked.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const pick = await screen.findByRole('button', { name: msg('emul.pickImage') });
    pick.focus();

    await user.keyboard('{Enter}');

    expect(pick.getAttribute('aria-busy')).toBe('true');
    expect(pick.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(pick);
    const find = screen.getByRole('button', { name: msg('emul.coverFind') });
    expect(tabbable(find)).toBe(true);
    expect(find.getAttribute('aria-disabled')).toBe('true');
    expect(description(find)).toBe(msg('modals.actionRunning'));
    await user.click(find);
    expect(findEmulatedCover).not.toHaveBeenCalled();
    pick.focus();
    picked.resolve('');
    await vi.waitFor(() => expect(pick.getAttribute('aria-busy')).toBeNull());
    expect(document.activeElement).toBe(pick);
  });

  it('hands the focus on to Find cover when a picked image takes Pick image away', async () => {
    vi.mocked(selectImageFile).mockResolvedValueOnce('/images/game.iso');
    vi.mocked(setExecutable).mockImplementationOnce(async () => {
      missing = [];
      return image;
    });
    // jsdom sends no focusout while a focused node is removed; Chromium drops the focus to the page.
    const remove = Element.prototype.remove;
    vi.spyOn(Element.prototype, 'remove').mockImplementation(function (this: Element) {
      if (this.contains(document.activeElement)) (document.activeElement as HTMLElement).blur();
      remove.call(this);
    });
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const pick = await screen.findByRole('button', { name: msg('emul.pickImage') });
    pick.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(pick.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: msg('emul.coverFind') })));
  });

  it('keeps Find cover focused and busy while it searches', async () => {
    const search = deferred<LibraryGame>();
    vi.mocked(findEmulatedCover).mockReturnValueOnce(search.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const find = await screen.findByRole('button', { name: msg('emul.coverFind') });
    find.focus();

    await user.keyboard('{Enter}');

    expect(find.getAttribute('aria-busy')).toBe('true');
    expect(find.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(find);
    const pick = screen.getByRole('button', { name: msg('emul.pickImage') });
    expect(tabbable(pick)).toBe(true);
    expect(pick.getAttribute('aria-disabled')).toBe('true');
    expect(description(pick)).toBe(msg('modals.actionRunning'));
    await user.click(pick);
    expect(selectImageFile).not.toHaveBeenCalled();
    find.focus();
    search.resolve(image);
    await vi.waitFor(() => expect(find.getAttribute('aria-busy')).toBeNull());
    expect(document.activeElement).toBe(find);
  });

  it('says a failed cover search as a danger toast that names the game', async () => {
    vi.mocked(findEmulatedCover).mockRejectedValueOnce(new Error('typhon:library.something_new: сохранить'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await screen.findByRole('button', { name: msg('emul.coverFind') }));

    await vi.waitFor(() => expect(toastsOf('danger')).toEqual([msg('emul.coverFailedFor', { title: 'Hades' })]));
  });

  // The search can answer after the page was left: the toast names the game, then the code's reason.
  it('says which game a refused cover search was for and why', async () => {
    vi.mocked(findEmulatedCover).mockRejectedValueOnce(new Error('typhon:library.game_not_found: игра не найдена'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await screen.findByRole('button', { name: msg('emul.coverFind') }));

    await vi.waitFor(() =>
      expect(toastsOf('danger')).toEqual([
        msg('common.failedReason', { action: msg('emul.coverFailedFor', { title: 'Hades' }), reason: msg('library.game_not_found') }),
      ]),
    );
  });
  // SetExecutable of an image can answer after the page was left: the toast names the game, then the reason.
  it('says which game a refused image was for and why', async () => {
    vi.mocked(selectImageFile).mockResolvedValueOnce('/roms/hades.iso');
    vi.mocked(setExecutable).mockRejectedValueOnce(new Error('typhon:library.image_outside_dir: вне папки'));
    const { user } = renderDom(GameDetails, { id: 'g1' });

    await user.click(await screen.findByRole('button', { name: msg('emul.pickImage') }));

    await vi.waitFor(() =>
      expect(toastsOf('danger')).toEqual([
        msg('common.failedReason', { action: msg('emul.imageSaveFailedFor', { title: 'Hades' }), reason: msg('library.image_outside_dir') }),
      ]),
    );
  });
});

// G-24 was read as "the page is not keyed on its id": App.svelte renders it without a key. The shell
// is: AppShell renders every page inside `{#key $route}`, and each navigation is a new route entry,
// so going from one game to another builds the page again. This pins that, through the shell.
describe('GameDetails: going from one game to another in the shell', () => {
  const zagreus = { ...hades, id: 'g2', title: 'Zagreus', canonicalGameId: 'c2', installDir: '/games/zagreus' } as LibraryGame;
  const long = (word: string) => `${word} crawls a dungeon. `.repeat(30).trim();

  beforeEach(() => {
    metadataAvailable.set(true);
    libraryGames.set([hades, zagreus]);
    vi.mocked(getMetadataView).mockImplementation(async (id) =>
      view({ game: { id, title: id === 'c1' ? 'Hades' : 'Zagreus', summary: long(id) } as MetadataView['game'] }),
    );
    navigate('game', { id: 'g1' });
  });

  it.each(['leave', 'switch', 'newer view', 'stay'])('reports a late background failure only for the current view (%s)', async (action) => {
    const pending = deferred<boolean>();
    vi.mocked(ensureMetadataFresh).mockReturnValueOnce(pending.promise);
    renderDom(GameRouteHarness, {});
    await vi.waitFor(() => expect(ensureMetadataFresh).toHaveBeenCalledWith('c1'));

    if (action === 'leave') cleanup();
    if (action === 'switch') {
      navigate('game', { id: 'g2' });
      await screen.findByRole('heading', { level: 1, name: 'Zagreus' });
    }
    if (action === 'newer view') pushMetadata(view({ resolved: true, match: 'idle' }));

    pending.reject(new Error('background request failed'));
    await tick();
    expect(toastsOf('danger')).toEqual(action === 'stay' ? [msg('games.detailMetaLoadError')] : []);
  });

  it.each(['refresh', 'skip'])('drops a failed manual %s after navigation', async (action) => {
    const pending = deferred<MetadataView>();
    const request = action === 'refresh' ? refreshMetadata : dismissMetadataMatch;
    vi.mocked(request).mockReturnValueOnce(pending.promise);
    if (action === 'skip') vi.mocked(getMetadataView).mockResolvedValueOnce(view({ resolved: false, match: 'unmatched' }));
    const { user } = renderDom(GameRouteHarness, {});
    await screen.findByRole('heading', { level: 1, name: 'Hades' });
    if (action === 'refresh') {
      await user.click(screen.getByRole('button', { name: msg('games.moreLabel') }));
      await user.click(await screen.findByRole('menuitem', { name: msg('games.detailMetaRefreshLabel') }));
    } else {
      await user.click(await screen.findByRole('button', { name: msg('games.detailSkipSearch') }));
    }
    expect(request).toHaveBeenCalledWith('c1');
    navigate('game', { id: 'g2' });
    await screen.findByRole('heading', { level: 1, name: 'Zagreus' });
    pending.reject(new Error('request failed'));
    await tick();
    expect(toastsOf('danger')).toEqual([]);
  });

  it('starts the next game from scratch: summary, tab, a refresh still running for the first', async () => {
    const pending = deferred<MetadataView>();
    vi.mocked(refreshMetadata).mockReturnValueOnce(pending.promise).mockResolvedValue(view({ game: { id: 'c2', title: 'Zagreus' } as MetadataView['game'] }));
    const { user } = renderDom(GameRouteHarness, {});
    const first = await screen.findByRole('heading', { level: 1, name: 'Hades' });
    await user.click(await screen.findByRole('button', { name: msg('games.detailExpandSummary') }));
    await user.click(screen.getByRole('tab', { name: msg('games.detailTabScreenshots') }));
    await user.click(screen.getByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg('games.detailMetaRefreshLabel') }));
    expect(refreshMetadata).toHaveBeenCalledWith('c1');

    navigate('game', { id: 'g2' });

    expect(await screen.findByRole('heading', { level: 1, name: 'Zagreus' })).toBeTruthy();
    expect(first.isConnected).toBe(false);
    expect(screen.getByRole('tab', { name: msg('games.detailTabOverview') }).getAttribute('aria-selected')).toBe('true');
    expect((await screen.findByRole('button', { name: msg('games.detailExpandSummary') })).getAttribute('aria-expanded')).toBe('false');
    await user.click(screen.getByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg('games.detailMetaRefreshLabel') }));
    await vi.waitFor(() => expect(refreshMetadata).toHaveBeenLastCalledWith('c2'));

    pending.resolve(view({ game: { id: 'c1', title: 'Hades' } as MetadataView['game'] }));
    await tick();
    expect(screen.getByRole('heading', { level: 1, name: 'Zagreus' })).toBeTruthy();
  });
});

describe('GameDetails: late answers for the game the page showed before', () => {
  it('do not write into the next game when its id changes in place', async () => {
    libraryGames.set([]);
    const a = {
      catalog: deferred<CatalogGame | null>(),
      meta: deferred<MetadataView>(),
      releases: deferred<ReleaseGroup[]>(),
      related: deferred<RelatedReleases[]>(),
    };
    vi.mocked(getCatalogGame).mockImplementation((id) =>
      id === 'cA' ? a.catalog.promise : Promise.resolve({ id: 'cB', title: 'Bastion' } as CatalogGame),
    );
    vi.mocked(getMetadataView).mockImplementation((id) =>
      id === 'cA' ? a.meta.promise : Promise.resolve(view({ game: { id: 'cB', title: 'Bastion' } as MetadataView['game'] })),
    );
    vi.mocked(getReleasesForGame).mockImplementation((id) =>
      id === 'cA' ? a.releases.promise : Promise.resolve([group({ id: 'rB', rawTitle: 'Bastion v1', canonicalGameId: 'cB' })]),
    );
    vi.mocked(getRelatedReleases).mockImplementation((id) => (id === 'cA' ? a.related.promise : Promise.resolve([])));
    const page = renderDom(GameDetails, { id: 'cA' });

    await page.rerender({ id: 'cB' });
    expect(await screen.findByRole('heading', { level: 1, name: 'Bastion' })).toBeTruthy();
    expect((await screen.findAllByText('Bastion v1'))[0]).toBeTruthy();

    a.catalog.resolve({ id: 'cA', title: 'Transistor' } as CatalogGame);
    a.meta.resolve(view({ game: { id: 'cA', title: 'Transistor' } as MetadataView['game'] }));
    a.releases.resolve([group({ id: 'rA', rawTitle: 'Transistor v1', canonicalGameId: 'cA' })]);
    a.related.resolve([
      { game: { id: 'server-a', title: 'Transistor PS4', relation: 'port' }, gameId: 'cA2', onPc: false, groups: [group({ id: 'rA2', rawTitle: 'Transistor PS4', platform: 'ps4' })] },
    ]);
    await tick();
    await tick();

    expect(screen.getByRole('heading', { level: 1, name: 'Bastion' })).toBeTruthy();
    expect(screen.getAllByText('Bastion v1')[0]).toBeTruthy();
    expect(screen.queryByText('Transistor v1')).toBeNull();
    expect(screen.queryByText('Transistor PS4')).toBeNull();
    expect(screen.queryByText('Transistor')).toBeNull();
  });
});

// A card whose releases and other versions were listed becomes an image of its own: a sideloaded game
// has neither, and what was listed before must not lead the page.
describe('GameDetails: a card that turns into a sideloaded image', () => {
  const port: RelatedReleases = {
    game: { id: 'server-2', title: 'Hades PS4', relation: 'port' },
    gameId: 'c2',
    onPc: false,
    groups: [group({ id: 'other', rawTitle: 'Hades PS4', platform: 'ps4', canonicalGameId: 'c2' })],
  };
  const lead = () => within(document.querySelector('[data-part="game-actions"]') as HTMLElement).getAllByRole('button')[0];

  it('drops the other versions it listed, so they no longer lead the page', async () => {
    libraryGames.set([{ ...hades, uninstalled: true }]);
    vi.mocked(getRelatedReleases).mockResolvedValue([port]);
    renderDom(GameDetails, { id: 'g1' });
    await vi.waitFor(() => expect(lead().textContent).toContain(msg('games.primaryOtherVersions')));

    libraryGames.set([{ ...hades, uninstalled: true, emulation: { platform: 'ps2' }, installType: 'console_image', executable: '' } as unknown as LibraryGame]);
    await tick();
    await tick();

    expect(lead().textContent).not.toContain(msg('games.primaryOtherVersions'));
    expect(lead().textContent).toContain(msg('games.primaryUnavailable'));
  });
});

describe('GameDetails: the releases notice', () => {
  it('moves the focus from its Retry into the release list the answer brings', async () => {
    const again = deferred<ReleaseGroup[]>();
    vi.mocked(getReleasesForGame).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(again.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailReleasesFailed'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    retry.focus();

    await user.keyboard('{Enter}');
    expect(retry.getAttribute('aria-busy')).toBe('true');
    again.resolve([group({ id: 'r1', rawTitle: 'Hades v1' })]);

    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    const row = ((await screen.findAllByText('Hades v1'))[0]).closest('.release-row') as HTMLElement;
    await vi.waitFor(() => expect(document.activeElement).toBe(within(row).getByRole('button', { name: downloadName })));
  });
});

describe('GameDetails: a download of the game that ended without an install', () => {
  const ended = (status: 'failed' | 'completed') =>
    ({ id: 'd1', name: 'Hades', status, progress: status === 'completed' ? 1 : 0.4, error: '', addedAt: '', completedAt: null, files: [], origin: { gameId: 'c1' } }) as unknown as DownloadItem;

  beforeEach(() => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
  });

  afterEach(() => downloads.set([]));

  it.each([
    ['failed', cancelDownload],
    ['completed', deleteDownloadData],
  ] as const)('a %s one is discarded through its own call, behind a confirmation', async (status, call) => {
    downloads.set([ended(status)]);
    vi.mocked(call).mockResolvedValueOnce(undefined);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    await user.click(await screen.findByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg('games.detailDiscardDownloadLabel') }));
    const dialog = await screen.findByRole('dialog');

    await user.click(within(dialog).getByRole('button', { name: msg('games.detailDiscardDownloadLabel') }));

    await vi.waitFor(() => expect(call).toHaveBeenCalledWith('d1'));
    expect(status === 'failed' ? deleteDownloadData : cancelDownload).not.toHaveBeenCalled();
  });

  it('a completed one opens the install dialog on that download', async () => {
    downloads.set([ended('completed')]);
    vi.mocked(inspectDownload).mockReturnValueOnce(new Promise(() => {}));
    const { user } = renderDom(GameDetails, { id: 'c1' });

    await user.click(await screen.findByRole('button', { name: msg('games.primaryInstall') }));

    await vi.waitFor(() => expect(inspectDownload).toHaveBeenCalledWith('d1'));
  });
});

describe('GameDetails: a confirmation about an ended download acts on the download it names', () => {
  const item = (id: string, status: DownloadItem['status'], addedAt: string) =>
    ({ id, name: `Hades ${id}`, status, progress: 0.4, error: '', addedAt, completedAt: null, files: [], origin: { gameId: 'c1' } }) as unknown as DownloadItem;
  const failedA = item('a', 'failed', '2026-01-01T00:00:00Z');
  const runningB = item('b', 'downloading', '2026-01-02T00:00:00Z');

  beforeEach(() => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
  });

  afterEach(() => downloads.set([]));

  const asks = [
    ['remove', 'games.detailRemoveDownloadLabel', 'games.detailRemoveDownloadConfirm', removeDownload],
    ['discard', 'games.detailDiscardDownloadLabel', 'games.detailDiscardDownloadConfirm', cancelDownload],
  ] as const;

  async function ask(user: ReturnType<typeof renderDom>['user'], label: MessageKey, text: MessageKey) {
    await user.click(await screen.findByRole('button', { name: msg('games.moreLabel') }));
    await user.click(await screen.findByRole('menuitem', { name: msg(label) }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(msg(text, { name: 'Hades a' }))).toBeTruthy();
    return dialog;
  }

  it.each(asks)('%s keeps the named download and offers a retry on failure', async (kind, label, text, call) => {
    downloads.set([failedA, runningB]);
    vi.mocked(call).mockRejectedValueOnce(new Error('internal failure')).mockResolvedValueOnce(undefined);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const dialog = await ask(user, label, text);
    const confirm = within(dialog).getByRole('button', { name: msg(label) });
    await user.click(confirm);
    const fallback = kind === 'remove' ? 'games.detailRemoveDownloadError' : 'games.detailDiscardDownloadError';
    await vi.waitFor(() => expect(within(dialog).getByRole('alert').textContent).toBe(msg(fallback)));
    expect(dialog.textContent).not.toContain('internal failure');
    expect(toastsOf('danger')).toEqual([]);
    expect(document.activeElement).toBe(confirm);

    downloads.set([failedA, { ...runningB, status: 'completed', progress: 1 } as DownloadItem]);
    await tick();
    await user.click(confirm);
    await vi.waitFor(() => expect(dialog.isConnected).toBe(false));
    expect(vi.mocked(call).mock.calls).toEqual([['a'], ['a']]);
  });

  it.each(asks)('%s still reports a late failure when the prompt has disappeared', async (kind, label, text, call) => {
    downloads.set([failedA, runningB]);
    const reply = deferred<void>();
    vi.mocked(call).mockReturnValueOnce(reply.promise);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const dialog = await ask(user, label, text);
    await user.click(within(dialog).getByRole('button', { name: msg(label) }));
    downloads.set([runningB]);
    await vi.waitFor(() => expect(dialog.isConnected).toBe(false));
    reply.reject(new Error('internal failure'));
    const fallback = kind === 'remove' ? 'games.detailRemoveDownloadError' : 'games.detailDiscardDownloadError';
    await vi.waitFor(() => expect(toastsOf('danger')).toEqual([msg(fallback)]));
  });

  it.each(asks)('%s reaches the download the dialog named when a newer one finishes meanwhile', async (_, label, text, call) => {
    downloads.set([failedA, runningB]);
    vi.mocked(call).mockResolvedValueOnce(undefined);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const dialog = await ask(user, label, text);

    downloads.set([failedA, { ...runningB, status: 'completed', progress: 1 } as DownloadItem]);
    await tick();
    await user.click(within(dialog).getByRole('button', { name: msg(label) }));

    await vi.waitFor(() => expect(vi.mocked(call).mock.calls).toEqual([['a']]));
    expect(deleteDownloadData).not.toHaveBeenCalled();
    expect(call === removeDownload ? cancelDownload : removeDownload).not.toHaveBeenCalled();
  });

  it.each(asks)('%s closes without acting when the download it names leaves the list', async (_, label, text, call) => {
    downloads.set([failedA, runningB]);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    await ask(user, label, text);

    downloads.set([runningB]);

    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(call).not.toHaveBeenCalled();
    expect(deleteDownloadData).not.toHaveBeenCalled();
  });
});
