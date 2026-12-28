// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames } from '../stores/library';
import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getProfileSnapshot } from '../services/profile';
import { msg } from '../i18n';
import type { LibraryGame } from '../services/library';
import { getMetadataView, type MetadataView } from '../services/metadata';
import { getCatalogGame, getReleasesForGame, type CatalogGame, type ReleaseGroup } from '../services/sources';
import { DEFAULT_PROFILE } from '../services/account';
import { authState, currentUser } from '../stores/user';
import { user } from '../testing/dom';
import GamePage from './components/GamePage.svelte';
import ProfilePage from './components/ProfilePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/profile', async (original) => {
  const service = await original<typeof import('../services/profile')>();
  return { ...service, getProfileSnapshot: vi.fn(service.getProfileSnapshot) };
});
vi.mock('../services/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/metadata')>()),
  getMetadataView: vi.fn(),
  ensureMetadataFresh: vi.fn(async () => false),
}));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  getCatalogGame: vi.fn(),
  getReleasesForGame: vi.fn(),
}));

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  document.body.append(app);
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(() => [{}] as unknown as DOMRectList);
});

afterEach(() => {
  app.remove();
  libraryGames.set([]);
  currentUser.set(null);
  authState.set('bootstrapping');
  vi.mocked(getCatalogGame).mockReset();
  vi.mocked(getMetadataView).mockReset();
  vi.mocked(getReleasesForGame).mockReset();
  vi.restoreAllMocks();
});

// The setup file speaks Russian: an English word left in the markup shows up against it.
describe('Big Picture says its words in the interface language', () => {
  it('keeps missing profile figures out of the stats section while loading and after a failure', async () => {
    authState.set('guest');
    vi.mocked(getProfileSnapshot).mockRejectedValueOnce(new Error('offline'));
    render(ProfilePage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), onaccount: vi.fn(), requestText: vi.fn(async () => null) } });
    expect(app.querySelector('.stat-grid')).toBeNull();
    expect(screen.getByText(msg('profile.loadingStats'))).toBeTruthy();
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(app.querySelector('.stat-grid')).toBeNull();
    expect(screen.queryByText(msg('profile.loadingStats'))).toBeNull();
  });

  it('Profile: a game without playtime shows its status label, not the status code', async () => {
    authState.set('guest');
    libraryGames.set([{ id: 'g1', title: 'Hades', status: 'backlog', playtimeSeconds: 0, lastPlayed: null } as unknown as LibraryGame]);
    render(ProfilePage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), onaccount: vi.fn(), requestText: vi.fn(async () => null) } });

    const card = await screen.findByRole('button', { name: /^Hades/ });

    expect(msg('games.statusBacklog')).not.toBe('backlog');
    expect(card.querySelector('.game-meta')?.textContent?.trim()).toBe(msg('games.statusBacklog'));
  });

  it('Game page: the new-release badge and the opened screenshot carry no English text', async () => {
    vi.mocked(getCatalogGame).mockResolvedValue({ id: 'c1', title: 'Hades' } as CatalogGame);
    vi.mocked(getMetadataView).mockResolvedValue({
      game: { id: 'c1', title: 'Hades' } as CatalogGame,
      cover: '', hero: '', heroIsPoster: false,
      screenshots: [{ id: 's1', url: '/media/s1.png' }],
      resolved: true, stale: false, provider: 'igdb', match: 'idle', storeLinks: {},
    } as unknown as MetadataView);
    vi.mocked(getReleasesForGame).mockResolvedValue([{
      sourceName: 'Source',
      release: { id: 'r1', sourceId: 's1', rawTitle: 'Hades', title: 'Hades', normalizedTitle: 'hades', canonicalGameId: 'c1', version: '1.0', size: 150, uploadedAt: null, uris: [], new: true } as unknown as ReleaseGroup['release'],
    } as ReleaseGroup]);
    render(GamePage, { target: app, props: { id: 'c1', onback: vi.fn(), ondownloads: vi.fn(), onlaunch: vi.fn(async () => false), requestText: vi.fn(async () => null) } });

    const keys = user();
    await keys.click(await screen.findByRole('button', { name: msg('bp.game.screenshotOpen', { number: 1 }) }));
    const shown = await vi.waitFor(() => {
      const img = document.querySelector<HTMLImageElement>('.screenshot-viewer img');
      expect(img).not.toBeNull();
      return img!;
    });
    expect(shown.alt).not.toMatch(/screenshot/i);
    await keys.click(screen.getByRole('button', { name: msg('bp.game.screenshotClose') }));

    await keys.click(document.querySelector<HTMLButtonElement>('[data-bp-focus="game:tab:releases"]')!);
    await vi.waitFor(() => expect(document.querySelector('.new-badge')).not.toBeNull());
    expect(msg('release.new')).not.toBe('New');
    expect(document.querySelector('.new-badge')?.textContent?.trim()).toBe(msg('release.new'));
  });
});

it('shows the account badges in Big Picture without changing the heading', () => {
  authState.set('authenticated');
  currentUser.set({
    id: 'u1', username: 'ann', displayName: 'Ann', email: '', avatarUrl: '', bio: '',
    profile: DEFAULT_PROFILE, createdAt: '', badgeDetails: [
      { id: 'developer', name: 'Developer', names: { ru: 'Разработчик' }, url: 'https://api.test/v1/profile-badges/dev.svg' },
      { id: 'storm', name: 'Typhon Storm', url: 'https://api.test/v1/profile-badges/bolt.svg' },
    ],
  });
  render(ProfilePage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), onaccount: vi.fn(), requestText: vi.fn(async () => null) } });
  expect(screen.getByRole('heading', { name: 'Ann' })).toBeTruthy();
  expect(screen.queryByRole('img', { name: 'Разработчик' })).toBeTruthy();
  expect(screen.queryByRole('img', { name: 'Typhon Storm' })).toBeTruthy();
});
