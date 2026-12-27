import { screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { LibraryGame } from '../../lib/services/library';
import { Events } from '@wailsio/runtime';
import { tick } from 'svelte';
import { dismissMetadataMatch, ensureMetadataFresh, getMetadataView, refreshMetadata, type MetadataView } from '../../lib/services/metadata';
import {
  getCatalogGame,
  getRelatedReleases,
  getReleasesForGame,
  type CatalogGame,
  type RelatedReleases,
  type ReleaseGroup,
} from '../../lib/services/sources';
import { libraryGames } from '../../lib/stores/library';
import { metadataAvailable } from '../../lib/stores/metadata';
import { resetHistory, route } from '../../lib/stores/router';
import { toasts } from '../../lib/stores/toasts';
import { unwatchGame, watchGame, type Entry } from '../../lib/services/watchlist';
import { watchlist } from '../../lib/stores/watchlist';
import { renderDom } from '../../lib/testing/dom';
import GameDetails from './GameDetails.svelte';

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
}));
vi.mock('../../lib/services/watchlist', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/watchlist')>()),
  watchGame: vi.fn(),
  unwatchGame: vi.fn(),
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
  // jsdom has no ResizeObserver; the page's tabs and segmented controls measure with one.
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.mocked(getMetadataView).mockImplementation(async (id) => view({ game: { id, title: '' } as CatalogGame, resolved: false, match: 'idle' }));
  vi.mocked(getCatalogGame).mockResolvedValue(null);
  vi.mocked(getReleasesForGame).mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockResolvedValue([]);
  libraryGames.set([hades]);
});


// Said again after a failed retry: the same words come into the notice's live region again as new
// nodes, and new words (a reason the page gives) change there in place; either is heard. Read before
// the press; the getter answers what the region holds after its last such change, '' until then.
function sayingAgain(notice: Element): () => string {
  const region = notice.querySelector('.body') as Element;
  let said = '';
  const observer = new MutationObserver(() => {
    const message = region.firstElementChild;
    if (!region.getAttribute('role') || !message) return;
    // Each part of the message (its title, its text) once, a space between them.
    said = [...message.children].map((part) => (part.textContent ?? '').replace(/\s+/g, ' ').trim()).join(' ');
  });
  observer.observe(region, { subtree: true, childList: true, characterData: true });
  return () => said;
}

afterEach(() => {
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(refreshMetadata).mockReset();
  vi.mocked(dismissMetadataMatch).mockReset();
  vi.mocked(ensureMetadataFresh).mockReset();
  vi.mocked(getCatalogGame).mockReset();
  // A page left from a test can still ask after it: answer with nothing, not undefined.
  vi.mocked(getReleasesForGame).mockReset().mockResolvedValue([]);
  vi.mocked(getRelatedReleases).mockReset().mockResolvedValue([]);
  metadataAvailable.set(false);
  libraryGames.set([]);
  toasts.set([]);
  resetHistory();
  document.body.replaceChildren();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('GameDetails: the breadcrumb', () => {
  it('leads back through a muted text link that the keyboard presses', async () => {
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const crumbs = screen.getByRole('navigation');
    const back = within(crumbs).getByRole('button', { name: msg('games.installedStatusWord') });
    expect(back.classList.contains('text-link')).toBe(true);
    expect(back.classList.contains('muted')).toBe(true);
    back.focus();

    await user.keyboard('{Enter}');

    expect(get(route).name).toBe('installed');
  });
});

describe('GameDetails: a long summary', () => {
  it('opens the rest of its text with a disclosure button tied to the text', async () => {
    const summary = 'A rogue-like dungeon crawler. '.repeat(30).trim();
    vi.mocked(getMetadataView).mockResolvedValue(view({ game: { id: 'c1', title: 'Hades', summary } as MetadataView['game'] }));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const more = await screen.findByRole('button', { name: msg('games.detailExpandSummary') });
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(more.hasAttribute('aria-pressed')).toBe(false);
    const text = document.getElementById(more.getAttribute('aria-controls') ?? '');
    expect(text?.textContent?.endsWith('…')).toBe(true);
    more.focus();

    await user.keyboard('{Enter}');

    expect(more.getAttribute('aria-expanded')).toBe('true');
    expect(text?.textContent).toBe(summary);
  });
});

describe('GameDetails: retrying what failed to load', () => {
  it('keeps the downloads notice and the focus on its busy Retry, then moves the focus on, not to the page', async () => {
    const again = deferred<ReleaseGroup[]>();
    vi.mocked(getReleasesForGame).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(again.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailReleasesFailed'))).closest('.notice') as HTMLElement;
    expect(notice).toBeInstanceOf(HTMLElement);
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    retry.focus();

    await user.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);

    again.resolve([]);
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    // No download to focus in an empty list: the notice's fallback, the game's title.
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
  });

  it('says the downloads failure again when the retry fails again', async () => {
    vi.mocked(getReleasesForGame).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailReleasesFailed'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    const said = sayingAgain(notice);
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(said()).toBe(msg('games.detailReleasesFailed')));
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
  });

  it('keeps the metadata notice and the focus on its busy Retry, then focuses the game title', async () => {
    metadataAvailable.set(true);
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'failed' }));
    const again = deferred<MetadataView>();
    vi.mocked(refreshMetadata).mockReturnValueOnce(again.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    expect(notice).toBeInstanceOf(HTMLElement);
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    retry.focus();

    await user.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);

    again.resolve(view({}));
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
  });

  it('says the metadata failure again, once, when the retry fails again', async () => {
    metadataAvailable.set(true);
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'failed' }));
    vi.mocked(refreshMetadata).mockRejectedValueOnce(new Error('offline'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    const said = sayingAgain(notice);
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(said()).toBe(`${msg('games.detailMetaFailedTitle')} ${msg('games.detailMetaFailedHint')}`));
    expect(get(toasts).map((item) => item.message)).not.toContain(msg('games.detailMetaRefreshError'));
    expect(document.activeElement).toBe(retry);
  });

  it('keeps the page error and the focus on its busy Retry, then focuses the game title', async () => {
    libraryGames.set([]);
    const again = deferred<CatalogGame | null>();
    vi.mocked(getCatalogGame).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(again.promise);
    const { user } = renderDom(GameDetails, { id: 'c9' });
    const failed = await screen.findByRole('heading', { level: 1, name: msg('games.detailCatalogLoadError') });
    const retry = screen.getByRole('button', { name: msg('common.retry') });
    retry.focus();

    await user.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(failed.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);

    again.resolve({ id: 'c9', title: 'Celeste' } as CatalogGame);
    await vi.waitFor(() => expect(failed.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Celeste' })));
  });
});

describe('GameDetails: genres and themes', () => {
  it('are neutral status badges', async () => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ game: { id: 'c1', title: 'Hades', genres: ['Roguelike'] } as MetadataView['game'] }));
    renderDom(GameDetails, { id: 'g1' });

    const tag = await screen.findByText('Roguelike', { selector: '[data-part="game-section"] *' });

    expect(tag.classList.contains('badge')).toBe(true);
    expect(tag.classList.contains('neutral')).toBe(true);
  });
});

describe('GameDetails: an uninstalled game', () => {
  it('states that it was uninstalled in an info notice read with the page', async () => {
    libraryGames.set([{ ...hades, uninstalled: true }]);
    renderDom(GameDetails, { id: 'g1' });

    const note = (await screen.findByText(msg('games.detailUninstalledNote'))).closest('.notice');

    expect(note?.getAttribute('data-tone')).toBe('info');
    expect(note?.querySelector('[role="status"], [role="alert"]')).toBeNull();
  });
});

// The page's own listener for metadata pushed by the backend while it is open.
function pushMetadata(next: MetadataView) {
  const call = vi.mocked(Events.On).mock.calls.findLast(([name]) => name === 'metadata:updated');
  if (!call) throw new Error('the page does not listen for metadata');
  (call[1] as (event: { data: MetadataView }) => void)({ data: next });
}

describe('GameDetails: the outcome of a metadata search', () => {
  beforeEach(() => metadataAvailable.set(true));

  it('is read with the page when the page opens on it', async () => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'unmatched' }));
    renderDom(GameDetails, { id: 'g1' });

    const notice = (await screen.findByText(msg('games.detailMetaUnmatchedTitle'))).closest('.notice') as HTMLElement;

    expect(notice.querySelector('[role="status"], [role="alert"]')).toBeNull();
  });

  it('is announced when the search ran while the page was open', async () => {
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'searching' }));
    renderDom(GameDetails, { id: 'g1' });
    await screen.findByText(msg('games.detailMetaSearchingTitle'));

    pushMetadata(view({ resolved: false, match: 'unmatched' }));
    await tick();

    const notice = (await screen.findByText(msg('games.detailMetaUnmatchedTitle'))).closest('.notice') as HTMLElement;
    expect(notice.querySelector('[role="status"]')?.textContent).toContain(msg('games.detailMetaUnmatchedTitle'));
  });
});

describe('GameDetails: retrying the other versions', () => {
  const sequel: RelatedReleases = {
    game: { id: 'c2', title: 'Hades II', relation: 'sequel' as RelatedReleases['game']['relation'] },
    gameId: 'g2',
    onPc: true,
    groups: [
      {
        sourceName: 'Fixture source',
        release: {
          id: 'r2', sourceId: 'fixture', rawTitle: 'Hades II', title: 'Hades II', normalizedTitle: 'hades ii', canonicalGameId: 'c2',
          version: '', size: 1024, uploadedAt: null, uris: [], matchStatus: 'matched', matchConfidence: 1, matchMethod: 'override',
          availability: 'available', firstSeenAt: '', lastSeenAt: '', createdAt: '',
        },
      } as ReleaseGroup,
    ],
  };

  it('keeps the section and its notice while the busy Retry runs, then focuses the first other version', async () => {
    const again = deferred<RelatedReleases[]>();
    vi.mocked(getRelatedReleases).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(again.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.otherVersionsFailed'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    retry.focus();

    await user.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);

    again.resolve([sequel]);
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Hades II' })));
  });
});

describe('GameDetails: a metadata retry that fails with a reason', () => {
  beforeEach(() => {
    metadataAvailable.set(true);
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'failed' }));
  });

  it('says the reason in the notice and, where retrying cannot help, drops Retry for "Choose manually"', async () => {
    vi.mocked(refreshMetadata).mockRejectedValueOnce(new Error('typhon:metadata.no_match'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    within(notice).getByRole('button', { name: msg('common.retry') }).focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(notice.textContent).toContain(msg('errMetadata.metadataNoMatch')));
    // Said in the live region the press opened, and never hidden while it is said.
    expect(notice.querySelector('.body')?.getAttribute('role')).toBe('status');
    expect(notice.querySelectorAll('.unseen')).toHaveLength(0);
    expect(notice.textContent).not.toContain(msg('games.detailMetaFailedHint'));
    expect(within(notice).queryByRole('button', { name: msg('common.retry') })).toBeNull();
    await vi.waitFor(() => expect(document.activeElement).toBe(within(notice).getByRole('button', { name: msg('games.detailChooseManually') })));
    expect(get(toasts).map((item) => item.message)).not.toContain(msg('errMetadata.metadataNoMatch'));
  });

  it('forgets that reason once another search runs: a new failure has the generic cause and Retry again', async () => {
    vi.mocked(refreshMetadata).mockRejectedValueOnce(new Error('typhon:metadata.no_match'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const first = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    within(first).getByRole('button', { name: msg('common.retry') }).focus();
    await user.keyboard('{Enter}');
    await vi.waitFor(() => expect(within(first).queryByRole('button', { name: msg('common.retry') })).toBeNull());

    pushMetadata(view({ resolved: false, match: 'searching' }));
    await screen.findByText(msg('games.detailMetaSearchingTitle'));
    pushMetadata(view({ resolved: false, match: 'failed' }));

    const again = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    expect(again.textContent).toContain(msg('games.detailMetaFailedHint'));
    expect(again.textContent).not.toContain(msg('errMetadata.metadataNoMatch'));
    expect(within(again).getByRole('button', { name: msg('common.retry') })).toBeTruthy();
  });

  it('keeps Retry when retrying can help, and says the reason again through the notice', async () => {
    vi.mocked(refreshMetadata).mockRejectedValueOnce(new Error('typhon:metadata.rate_limited'));
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailMetaFailedTitle'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    const said = sayingAgain(notice);
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(said()).toBe(`${msg('games.detailMetaFailedTitle')} ${msg('errMetadata.metadataRateLimited')}`));
    expect(document.activeElement).toBe(retry);
    expect(get(toasts).map((item) => item.message)).not.toContain(msg('errMetadata.metadataRateLimited'));
  });
});

describe('GameDetails: skipping the metadata search', () => {
  it('shows no search while it skips, keeps the focus on the busy Skip, then focuses the title', async () => {
    metadataAvailable.set(true);
    vi.mocked(getMetadataView).mockResolvedValue(view({ resolved: false, match: 'unmatched' }));
    const answer = deferred<MetadataView>();
    vi.mocked(dismissMetadataMatch).mockReturnValueOnce(answer.promise);
    const { user } = renderDom(GameDetails, { id: 'g1' });
    const notice = (await screen.findByText(msg('games.detailMetaUnmatchedTitle'))).closest('.notice') as HTMLElement;
    const skip = within(notice).getByRole('button', { name: msg('games.detailSkipSearch') });
    skip.focus();

    await user.keyboard('{Enter}');

    expect(skip.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(skip);
    expect(screen.queryByText(msg('games.detailMetaSearchingTitle'))).toBeNull();

    answer.resolve(view({ resolved: false, match: 'skipped' }));
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1, name: 'Hades' })));
  });
});

describe('GameDetails: Watch', () => {
  const entry = { gameId: 'c1', title: 'Hades' } as Entry;
  const watchButton = () => screen.findByRole('button', { name: msg('games.watchButton') });

  beforeEach(() => {
    libraryGames.set([]);
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
  });

  afterEach(() => {
    vi.mocked(watchGame).mockReset();
    vi.mocked(unwatchGame).mockReset();
    watchlist.set([]);
  });

  it('watches once on a double click, and does not stop watching on its second click', async () => {
    vi.mocked(watchGame).mockResolvedValue(entry);
    const { user } = renderDom(GameDetails, { id: 'c1' });

    await user.dblClick(await watchButton());

    await vi.waitFor(() => expect(get(watchlist)).toEqual([entry]));
    expect(watchGame).toHaveBeenCalledTimes(1);
    expect(unwatchGame).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: msg('games.watchingButton') })).toBeTruthy();
  });

  it('is busy while Go answers: a second press sends nothing and the button keeps focus', async () => {
    const answer = deferred<Entry>();
    vi.mocked(watchGame).mockReturnValue(answer.promise);
    const { user } = renderDom(GameDetails, { id: 'c1' });
    const button = await watchButton();
    button.focus();

    await user.keyboard('{Enter}');
    expect(button.getAttribute('aria-busy')).toBe('true');
    await user.keyboard('{Enter}');
    await user.click(button);

    expect(watchGame).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(button);
    answer.resolve(entry);
    await vi.waitFor(() => expect(button.hasAttribute('aria-busy')).toBe(false));
    expect(button.textContent).toContain(msg('games.watchingButton'));
    expect(document.activeElement).toBe(button);
    expect(unwatchGame).not.toHaveBeenCalled();
  });
});
