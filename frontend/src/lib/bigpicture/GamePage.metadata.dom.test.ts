import { Events } from '@wailsio/runtime';
import { screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { LibraryGame } from '../services/library';
import { getMetadataView, ensureMetadataFresh, type MetadataView } from '../services/metadata';
import { getCatalogGame, type CatalogGame } from '../services/sources';
import { libraryGames } from '../stores/library';
import { renderDom } from '../testing/dom';
import GamePage from './components/GamePage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/metadata', async (original) => ({
  ...(await original<typeof import('../services/metadata')>()),
  getMetadataView: vi.fn(), ensureMetadataFresh: vi.fn(),
}));
vi.mock('../services/sources', async (original) => ({
  ...(await original<typeof import('../services/sources')>()),
  getCatalogGame: vi.fn(), getReleasesForGame: vi.fn(async () => []),
}));

const game = { id: 'c1', title: 'Catalog title' } as CatalogGame;
const metadata = (title: string, id = game.id) => ({ game: { ...game, id, title }, resolved: true, screenshots: [] } as unknown as MetadataView);
const failure = () => msg('bp.game.loadFailed');
const show = () => renderDom(GamePage, {
  id: game.id, onback: vi.fn(), ondownloads: vi.fn(), onlaunch: vi.fn(async () => false), requestText: vi.fn(async () => null),
});

beforeEach(() => {
  vi.mocked(getCatalogGame).mockResolvedValue(game);
  vi.mocked(getMetadataView).mockResolvedValue(metadata('Detailed title'));
  vi.mocked(ensureMetadataFresh).mockResolvedValue(true);
});

afterEach(() => {
  libraryGames.set([]);
  vi.clearAllMocks();
});

describe('Big Picture game details', () => {
  it('keeps the local game when the catalog fails', async () => {
    libraryGames.set([{ id: 'local', title: 'Installed title', canonicalGameId: game.id } as LibraryGame]);
    vi.mocked(getCatalogGame).mockRejectedValueOnce(new Error('offline'));
    show();
    expect((await screen.findByRole('alert')).textContent).toBe(failure());
    expect(screen.getByRole('heading', { name: 'Installed title' })).toBeTruthy();
  });

  it('keeps the catalog entry after a failed read and clears the alert on the next game', async () => {
    vi.mocked(getMetadataView).mockRejectedValueOnce(new Error('disk'));
    const { rerender } = show();
    expect((await screen.findByRole('alert')).textContent).toBe(failure());
    expect(screen.getByRole('heading', { name: game.title })).toBeTruthy();
    expect(ensureMetadataFresh).not.toHaveBeenCalled();
    vi.mocked(getCatalogGame).mockResolvedValueOnce({ ...game, id: 'c2' });
    vi.mocked(getMetadataView).mockResolvedValueOnce(metadata('Next', 'c2'));
    await rerender({ id: 'c2' });
    expect(await screen.findByRole('heading', { name: 'Next' })).toBeTruthy();
    expect(screen.queryByText(failure())).toBeNull();
    expect(ensureMetadataFresh).toHaveBeenCalledWith('c2');
  });

  it('reports a failed freshness check without replacing the view', async () => {
    vi.mocked(ensureMetadataFresh).mockRejectedValueOnce(new Error('offline'));
    show();
    expect((await screen.findByRole('alert')).textContent).toBe(failure());
    expect(screen.getByRole('heading', { name: 'Detailed title' })).toBeTruthy();
  });

  it('offers a new attempt when neither catalog nor library has the game', async () => {
    vi.mocked(getCatalogGame).mockResolvedValueOnce(null);
    const { user } = show();
    expect(await screen.findByRole('heading', { name: failure() })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: msg('bp.game.retry') }));
    expect(await screen.findByRole('heading', { name: 'Detailed title' })).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(getCatalogGame).toHaveBeenCalledTimes(2);
  });

  it('refreshes once, accepts events for this game only and stops listening on teardown', async () => {
    const off = vi.fn();
    vi.mocked(Events.On).mockReturnValue(off);
    const { unmount } = show();
    expect(await screen.findByRole('heading', { name: 'Detailed title' })).toBeTruthy();
    expect(ensureMetadataFresh).toHaveBeenCalledExactlyOnceWith('c1');
    expect(screen.queryByRole('alert')).toBeNull();
    const call = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'metadata:updated');
    const receive = call![1] as (event: { data: MetadataView }) => void;
    receive({ data: metadata('Other', 'c2') });
    await tick();
    expect(screen.queryByText('Other')).toBeNull();
    receive({ data: metadata('Fresh') });
    expect(await screen.findByRole('heading', { name: 'Fresh' })).toBeTruthy();
    await unmount();
    expect(off).toHaveBeenCalledOnce();
  });
});
