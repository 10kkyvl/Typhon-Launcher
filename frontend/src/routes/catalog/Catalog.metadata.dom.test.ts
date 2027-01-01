import { screen } from '@testing-library/svelte';
import { Events } from '@wailsio/runtime';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { getAppInfo } from '../../lib/services/system';
import type { LibraryGame } from '../../lib/services/library';
import type { MetadataView } from '../../lib/services/metadata';
import { defaultPreferences, emptyProfile, getDiscovery, getRecommendationPreferences, getRecommendationProfile } from '../../lib/services/recommendations';
import { queryCatalogGames, type CatalogGame } from '../../lib/services/sources';
import { libraryGames } from '../../lib/stores/library';
import { resetHistory } from '../../lib/stores/router';
import { toasts } from '../../lib/stores/toasts';
import { catalogView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import Catalog from './Catalog.svelte';

// In Wails: the page hears `metadata:updated` only there. A binding no test here answers (the metadata
// language sent on import) resolves with nothing.
vi.mock('@wailsio/runtime', async () => ({
  ...(await import('../../lib/testing/dom')).wailsRuntime(),
  Call: { ByID: vi.fn(async () => undefined) },
}));
vi.mock('../../lib/services/backend', () => ({ inWails: true }));
vi.mock('../../lib/services/system', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/system')>()),
  getAppInfo: vi.fn(async () => ({ platform: 'windows' })),
}));
vi.mock('../../lib/services/recommendations', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/recommendations')>()),
  getRecommendationPreferences: vi.fn(),
  getRecommendationProfile: vi.fn(),
  getDiscovery: vi.fn(),
}));
vi.mock('../../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/sources')>()),
  queryCatalogGames: vi.fn(),
}));

const hades: Partial<CatalogGame> = { id: 'c-hades', serverId: 's-hades', title: 'Hades', aliasIds: ['c-hades-old'], externalIds: { igdb: '113112' } };
const tunic: Partial<CatalogGame> = { id: 'c-tunic', serverId: 's-tunic', title: 'Tunic' };
const page = (items: Partial<CatalogGame>[]) => ({ items: items as CatalogGame[], total: items.length, page: 1, pageSize: 60, revision: 1, snapshot: 'first' });

// Go's `metadata:updated`, as the page hears it.
function metadataUpdated(view: Partial<MetadataView>) {
  const call = vi.mocked(Events.On).mock.calls.findLast(([name]) => name === 'metadata:updated');
  (call?.[1] as (event: { data: unknown }) => void)({ data: view });
}

const flush = async () => {
  for (let i = 0; i < 20; i++) await Promise.resolve();
};

beforeEach(() => {
  resetHistory();
  catalogView.set('list');
  libraryGames.set([]);
  vi.mocked(queryCatalogGames).mockReset();
  vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideLibrary: true });
  vi.mocked(getRecommendationProfile).mockResolvedValue(emptyProfile());
  vi.mocked(getDiscovery).mockResolvedValue({ items: [], fallback: false, profile: emptyProfile() });
});

afterEach(() => {
  catalogView.set('grid');
  libraryGames.set([]);
  toasts.set([]);
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

it('keeps the Mac compatibility badge when returning to the grid and its refresh fails', async () => {
  catalogView.set('grid');
  const mac = { version: '', platform: 'darwin', arch: 'arm64', devMock: false, portable: false, dataDir: '' };
  vi.mocked(getAppInfo).mockResolvedValueOnce(mac).mockResolvedValueOnce(mac);
  vi.mocked(queryCatalogGames)
    .mockResolvedValueOnce({ ...page([hades]), compat: { 'c-hades': { works: 3, total: 4 } } })
    .mockRejectedValueOnce(new Error('offline'));
  const badge = msg('games.compatBadgeWorks', { works: '3', total: '4' });
  const { unmount } = renderDom(Catalog);
  expect(await screen.findByText(badge)).toBeTruthy();
  unmount();

  renderDom(Catalog);
  await flush();
  expect(queryCatalogGames).toHaveBeenCalledTimes(2);
  expect(screen.getByText('Hades')).toBeTruthy();
  expect(screen.queryByText(badge)).not.toBeNull();
});

// The player adds a game from its page while the catalog hides the library's games, and its metadata
// search fails: Go reports that state with the record it has, not the page's entry, which carries other
// identity fields. The loaded pages are the server's frozen sequence: asked again, the first page would
// be built for the library as it is now, without the game just added.
describe('Catalog: a metadata state report about a game in the list', () => {
  it('keeps a game just added to the library in the list when its search failed', async () => {
    vi.mocked(queryCatalogGames).mockResolvedValueOnce(page([hades, tunic])).mockResolvedValue(page([tunic]));
    renderDom(Catalog);
    expect(await screen.findByText('Hades')).toBeTruthy();

    libraryGames.set([{ id: 'g-hades', title: 'Hades', canonicalGameId: 'c-hades', uninstalled: true } as LibraryGame]);
    for (const match of ['searching', 'failed', 'unmatched'] as const) {
      metadataUpdated({ game: { id: 'c-hades', title: 'Hades' } as CatalogGame, match, cover: '', hero: '', screenshots: [] });
      await flush();
    }

    expect(screen.queryByText('Hades')).not.toBeNull();
    expect(queryCatalogGames).toHaveBeenCalledTimes(1);
  });

  it('asks the loaded pages again when a found match brings new identity for the game', async () => {
    vi.mocked(queryCatalogGames).mockResolvedValueOnce(page([hades, tunic])).mockResolvedValue(page([hades, tunic]));
    renderDom(Catalog);
    expect(await screen.findByText('Hades')).toBeTruthy();

    metadataUpdated({
      game: { ...hades, providerLinks: { steam: ['1145360'] } } as CatalogGame,
      match: 'idle', cover: '', hero: '', screenshots: [],
    });

    await vi.waitFor(() => expect(queryCatalogGames).toHaveBeenCalledTimes(2));
  });
});
