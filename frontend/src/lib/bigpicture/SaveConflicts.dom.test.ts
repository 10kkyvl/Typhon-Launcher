import { tick } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { LibraryGame } from '../services/library';
import { cloudStatus } from '../stores/cloudsaves';
import { libraryGames } from '../stores/library';
import { renderDom } from '../testing/dom';
import CatalogPage from './components/CatalogPage.svelte';
import HomePage from './components/HomePage.svelte';
import LibraryPage from './components/LibraryPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/sources', async (original) => ({
  ...(await original<typeof import('../services/sources')>()),
  queryCatalogGames: async () => ({ items: [{ id: 'new', aliasIds: ['old'], title: 'Hades' }], page: 1, total: 1, facets: [] }),
}));

afterEach(() => {
  libraryGames.set([]);
  cloudStatus.set(null);
  document.body.replaceChildren();
});

it.each(['home', 'library', 'catalog'])('marks the correct %s card until sign-out', async (page) => {
  libraryGames.set([{ id: 'local', canonicalGameId: 'old', title: 'Hades', installDir: '/games', executable: 'game.exe', lastPlayed: '2026-11-01T10:00:00Z' } as LibraryGame]);
  const props = { ongame: vi.fn(), onlaunch: async () => false, oncatalog: vi.fn(), onback: vi.fn(), requestText: async () => null };
  if (page === 'catalog') renderDom(CatalogPage, props);
  else if (page === 'home') renderDom(HomePage, props);
  else renderDom(LibraryPage, props);
  const card = () => document.querySelector('button[data-game-id="local"], .library-card, .catalog-card');
  await vi.waitFor(() => expect(card()?.textContent).toContain('Hades'));
  const status = { signedIn: true, enabled: true, error: '', usedBytes: 0, quotaBytes: 0, maxBytes: 0,
    games: [{ gameId: 'local', state: 'conflict' as const, code: '', message: '', at: '', syncedAt: '' }] };
  cloudStatus.set(status);
  await tick();
  expect(card()?.textContent).toContain(msg('ui.liveIslandSaveConflict'));
  cloudStatus.set({ ...status, signedIn: false });
  await tick();
  expect(card()?.textContent).not.toContain(msg('ui.liveIslandSaveConflict'));
});
