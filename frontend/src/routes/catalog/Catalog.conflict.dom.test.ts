import { screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { CloudGameStatus, CloudStatus } from '../../lib/services/cloudsaves';
import type { LibraryGame } from '../../lib/services/library';
import { defaultPreferences, emptyProfile, getDiscovery, getRecommendationPreferences, getRecommendationProfile } from '../../lib/services/recommendations';
import { queryCatalogGames, type CatalogGame } from '../../lib/services/sources';
import { cloudStatus } from '../../lib/stores/cloudsaves';
import { libraryGames } from '../../lib/stores/library';
import { resetHistory } from '../../lib/stores/router';
import { catalogView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import Catalog from './Catalog.svelte';

// A catalog game the library has, whose saves are in conflict: its card and its row mark it, as the
// library's do. A game the library does not have, or one with no conflict, carries no mark.

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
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

const owned = (id: string, title: string, canonicalGameId: string) =>
  ({ id, title, canonicalGameId, installDir: '', executable: '', sizeBytes: 0, uninstalled: true, tags: [] }) as unknown as LibraryGame;
const inConflict = (gameId: string): CloudGameStatus => ({ gameId, state: 'conflict', code: '', message: '', at: '', syncedAt: '' });
const cloud = (...games: CloudGameStatus[]): CloudStatus => ({ enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games });

const CATALOG = [
  { id: 'c-hades', title: 'Hades' },
  { id: 'c-celeste', title: 'Celeste' },
  { id: 'c-tunic', title: 'Tunic' },
] as CatalogGame[];

beforeEach(() => {
  resetHistory();
  vi.mocked(getRecommendationPreferences).mockResolvedValue(defaultPreferences());
  vi.mocked(getRecommendationProfile).mockResolvedValue(emptyProfile());
  vi.mocked(getDiscovery).mockResolvedValue({ items: [], fallback: false, profile: emptyProfile() });
  vi.mocked(queryCatalogGames).mockResolvedValue({ items: CATALOG, total: CATALOG.length, page: 1, pageSize: 60 });
  // Hades and Celeste are in the library; only Hades is in conflict. Tunic is not in the library.
  libraryGames.set([owned('l-hades', 'Hades', 'c-hades'), owned('l-celeste', 'Celeste', 'c-celeste')]);
  cloudStatus.set(cloud(inConflict('l-hades'), inConflict('c-tunic')));
});

afterEach(() => {
  catalogView.set('grid');
  cloudStatus.set(null);
  libraryGames.set([]);
  document.body.replaceChildren();
});

describe('Catalog: a library game in a save conflict', () => {
  it('the grid marks its card, by the library id, and no other', async () => {
    catalogView.set('grid');
    renderDom(Catalog);
    await screen.findByText('Tunic');

    const marks = screen.getAllByRole('img', { name: msg('ui.liveIslandSaveConflict') });
    expect(marks).toHaveLength(1);
    expect(marks[0].closest('.cell')?.textContent).toContain('Hades');
  });

  it('the list says it in the row, and in no other', async () => {
    catalogView.set('list');
    renderDom(Catalog);
    await screen.findByText('Tunic');

    const rows = [...document.querySelectorAll<HTMLElement>('.list-entry')];
    const marked = rows.filter((row) => within(row).queryByText(msg('ui.liveIslandSaveConflict')));
    expect(marked.map((row) => row.querySelector('.list-title')?.textContent)).toEqual(['Hades']);
  });
});
