import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { getMetadataView, type MetadataView } from '../services/metadata';
import { libraryGames } from '../stores/library';
import type { LibraryGame } from '../services/library';
import { user } from '../testing/dom';
import LibraryPage from './components/LibraryPage.svelte';
import HomePage from './components/HomePage.svelte';
import { getCatalogGame, getCatalogGenres, queryCatalogGames, type CatalogGame, type CatalogPage as Page } from '../services/sources';
import CatalogPage from './components/CatalogPage.svelte';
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
  getCatalogGenres: vi.fn(),
  getReleasesForGame: vi.fn(async () => []),
  queryCatalogGames: vi.fn(),
}));

// The catalog names genres in English; the desktop screens say them in the player's language, and
// Big Picture must say the same words.
const action = msg('games.genreAction');

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  document.body.append(app);
});

afterEach(() => {
  app.remove();
  libraryGames.set([]);
  vi.mocked(getCatalogGenres).mockReset();
  vi.mocked(getCatalogGame).mockReset();
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(queryCatalogGames).mockReset();
});

describe('Big Picture genres', () => {
  it.each(['library', 'home'])('retries failed genres in the %s with the keyboard and restores focus', async (page) => {
    libraryGames.set([{
      id: '1', title: 'Hades', canonicalGameId: page, executable: 'game.exe', installDir: '/games/hades',
    } as LibraryGame]);
    vi.mocked(getCatalogGenres).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([]);
    const props = { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch: vi.fn(async () => false) };
    if (page === 'library') {
      render(LibraryPage, { target: app, props: { ...props, onback: vi.fn(), requestText: vi.fn(async () => null) } });
    } else {
      render(HomePage, { target: app, props });
    }
    const button = await screen.findByRole('button', { name: msg('common.retry') });
    expect(button.dataset.bpFocus).toBe('genres-retry');
    button.focus();
    await user().keyboard('{Enter}');
    await vi.waitFor(() => expect(document.activeElement).toBe(app.querySelector('[data-bp-default]')));
    expect(button.isConnected).toBe(false);
    expect(getCatalogGenres).toHaveBeenCalledTimes(2);
  });

  it('says a catalog genre filter in the interface language', async () => {
    vi.mocked(queryCatalogGames).mockResolvedValue({ items: [], total: 0, facets: [{ label: 'Action', count: 3 }] } as unknown as Page);
    render(CatalogPage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });

    const chip = await screen.findByRole('button', { name: new RegExp(`^${action}`) });

    expect(action).not.toBe('Action');
    expect(chip.textContent).not.toContain('Action');
  });

  it("says a game's genres in the interface language", async () => {
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades', genres: ['Action'] } as CatalogGame);
    vi.mocked(getMetadataView).mockResolvedValue({
      game: { id: 'c1', title: 'Hades', genres: ['Action'] } as CatalogGame,
      cover: '', hero: '', heroIsPoster: false, screenshots: [], resolved: true, stale: false, provider: 'igdb', match: 'idle',
    } as unknown as MetadataView);
    render(GamePage, {
      target: app,
      props: { id: 'c1', onback: vi.fn(), ondownloads: vi.fn(), onlaunch: vi.fn(async () => false), requestText: vi.fn(async () => null) },
    });

    expect(await screen.findByText(action)).toBeTruthy();
    expect(screen.queryByText('Action')).toBeNull();
  });
});
