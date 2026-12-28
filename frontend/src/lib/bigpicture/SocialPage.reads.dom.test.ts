import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import type { CurrentUser } from '../services/account';
import { msg } from '../i18n';
import { openByIGDB, type CatalogGame } from '../services/sources';
import { friends, profile, userGames, type FriendsPage, type FriendView } from '../services/social';
import { held } from '../testing/gameDialogsTesting';
import { getSettings, saveSettingsPatch, type Settings } from '../services/settings';
import { settings } from '../stores/settings';
import { friendsPage } from '../stores/social';
import { authState, currentUser } from '../stores/user';
import type { RequestText } from './contracts';
import SocialPage from './components/SocialPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/settings')>()),
  saveSettingsPatch: vi.fn(),
}));
vi.mock('../services/social', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/social')>()),
  friends: vi.fn(),
  profile: vi.fn(),
  userGames: vi.fn(),
}));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  openByIGDB: vi.fn(),
}));

function friend(id: string, name: string): FriendView {
  return { id, username: id, displayName: name, avatarUrl: '', since: '2026-01-01T00:00:00Z', presence: null };
}

const page = (...list: FriendView[]): FriendsPage => ({ friends: list, incoming: [], outgoing: [] });

function account(patch: Partial<CurrentUser> = {}): CurrentUser {
  return {
    id: 'u1', username: 'player', displayName: 'Player', email: '', avatarUrl: '', bio: '',
    profile: {} as CurrentUser['profile'], createdAt: '2026-01-01T00:00:00Z', ...patch,
  };
}

beforeEach(async () => {
  settings.set({ ...(await getSettings()), accountSync: true });
  currentUser.set(account());
  authState.set('authenticated');
  vi.mocked(friends).mockResolvedValue(page(friend('f1', 'Alice')));
});

afterEach(() => {
  authState.set('bootstrapping');
  currentUser.set(null);
  friendsPage.set(page());
  settings.set(null);
  vi.mocked(friends).mockReset();
  vi.mocked(profile).mockReset();
  vi.mocked(userGames).mockReset();
  vi.mocked(openByIGDB).mockReset();
  vi.mocked(saveSettingsPatch).mockReset();
});

function renderSocial(requestText: RequestText = async () => null) {
  const ongame = vi.fn();
  render(SocialPage, { props: { onback: vi.fn(), ongame, onaccount: vi.fn(), requestText } });
  return { ongame };
}

describe('Big Picture friends page: when it reads the list', () => {
  it('reads the list once on entry, and a page Go sends is shown without another read', async () => {
    renderSocial();
    expect(await screen.findByText('Alice')).toBeTruthy();
    expect(friends).toHaveBeenCalledTimes(1);

    friendsPage.set(page(friend('f1', 'Alice'), friend('f2', 'Bob')));

    expect(await screen.findByText('Bob')).toBeTruthy();
    await Promise.resolve();
    expect(friends).toHaveBeenCalledTimes(1);
  });

  it('does not read the list again when the signed-in account only changes its own details', async () => {
    renderSocial();
    expect(await screen.findByText('Alice')).toBeTruthy();

    currentUser.set(account({ displayName: 'Player One', avatarUrl: '/a.png' }));
    await Promise.resolve();
    await Promise.resolve();

    expect(friends).toHaveBeenCalledTimes(1);
  });

  it('reads nothing while the account sync consent is missing, and reads once it is given', async () => {
    settings.set({ ...(await getSettings()), accountSync: false });
    renderSocial();
    await Promise.resolve();
    expect(friends).not.toHaveBeenCalled();

    settings.set({ ...(await getSettings()), accountSync: true });

    expect(await screen.findByText('Alice')).toBeTruthy();
    expect(friends).toHaveBeenCalledTimes(1);
  });

  it('waits for saved consent, offers a retry after a refusal and reads only on confirmation', async () => {
    const initial = { ...(await getSettings()), accountSync: false };
    settings.set(initial);
    const first = held<Settings>();
    vi.mocked(saveSettingsPatch).mockReturnValueOnce(first.promise).mockResolvedValueOnce({ ...initial, accountSync: true });
    renderSocial();
    const enable = () => document.querySelector<HTMLButtonElement>('[data-bp-focus="social-enable-sync"]')!;
    await fireEvent.click(enable());
    await fireEvent.click(enable());
    const before = get(settings)?.accountSync;
    const reads = vi.mocked(friends).mock.calls.length;
    first.resolve(initial);
    await screen.findByRole('alert');
    expect(before).toBe(false);
    expect(reads).toBe(0);
    expect(friends).not.toHaveBeenCalled();
    expect(saveSettingsPatch).toHaveBeenCalledTimes(1);
    expect(get(settings)?.accountSync).toBe(false);
    await fireEvent.click(enable());
    expect(await screen.findByText('Alice')).toBeTruthy();
    expect(friends).toHaveBeenCalledTimes(1);
    expect(saveSettingsPatch).toHaveBeenCalledTimes(2);
  });

  it('reads the list of the account that signed in instead', async () => {
    renderSocial();
    expect(await screen.findByText('Alice')).toBeTruthy();
    vi.mocked(friends).mockResolvedValue(page(friend('f3', 'Carol')));

    currentUser.set(account({ id: 'u2' }));

    expect(await screen.findByText('Carol')).toBeTruthy();
    expect(friends).toHaveBeenCalledTimes(2);
  });
});

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="social-${key}"]`)!;

it('keeps a newer friends event when the initial read answers late', async () => {
  const first = held<FriendsPage>();
  vi.mocked(friends).mockReturnValueOnce(first.promise);
  renderSocial();
  expect(friends).toHaveBeenCalledOnce();
  friendsPage.set(page(friend('f2', 'Bob')));
  await screen.findByText('Bob');
  first.resolve(page(friend('f1', 'Alice')));
  await first.promise;
  await tick();
  expect(screen.queryByText('Alice')).toBeNull();
  expect(screen.getByText('Bob')).toBeTruthy();
});

it('drops a friend search entered before the account changed', async () => {
  const input = held<string | null>();
  renderSocial(() => input.promise);
  await screen.findByText('Alice');
  await fireEvent.click(control('add'));
  currentUser.set(account({ id: 'u2' }));
  await tick();
  input.resolve('@oldname');
  await input.promise;
  await tick();
  expect(profile).not.toHaveBeenCalled();
});

describe('Big Picture friend games', () => {
  const game = { igdbId: 1, title: 'Orbit', coverUrl: '', status: '', favorite: false, lastPlayedAt: null };

  beforeEach(() => {
    vi.mocked(profile).mockResolvedValue({
      ...friend('f1', 'Alice'), bio: '', relation: 'friend', visibility: 'public', stats: null,
      favorites: [], showcase: [], recentlyPlayed: [], recentActivity: [], common: null,
      mutualFriends: [], mutualCount: 0, createdAt: '',
    });
    vi.mocked(userGames).mockResolvedValue({ games: [game], next: '' });
  });

  it('distinguishes a failed first page from no games and retries it once', async () => {
    const retry = held<Awaited<ReturnType<typeof userGames>>>();
    vi.mocked(userGames).mockRejectedValueOnce(new Error('unavailable')).mockReturnValueOnce(retry.promise);
    renderSocial();
    await fireEvent.click(await screen.findByText('Alice'));
    expect((await screen.findByRole('alert')).textContent).toBe(msg('bp.social.gamesLoadFailed'));
    expect(screen.queryByText(msg('bp.social.noGamesTitle'))).toBeNull();
    const button = screen.getByText(msg('bp.social.retry'));
    button.focus();
    await fireEvent.click(button);
    expect(document.activeElement).toBe(button);
    expect(button.getAttribute('aria-busy')).toBe('true');
    await fireEvent.click(button);
    retry.resolve({ games: [game], next: '' });
    expect(await screen.findByText('Orbit')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(userGames).toHaveBeenCalledTimes(2);
    expect(userGames).toHaveBeenLastCalledWith('f1', '');
  });

  it('keeps earlier games and retries the same cursor after a failed next page', async () => {
    vi.mocked(userGames)
      .mockResolvedValueOnce({ games: [game], next: 'page-two' })
      .mockRejectedValueOnce(new Error('unavailable'))
      .mockResolvedValueOnce({ games: [{ ...game, igdbId: 2, title: 'Sky' }], next: '' });
    renderSocial();
    await fireEvent.click(await screen.findByText('Alice'));
    await fireEvent.click(await screen.findByText(msg('bp.social.loadMore')));
    await screen.findByRole('alert');
    expect(screen.getByText('Orbit')).toBeTruthy();
    await fireEvent.click(screen.getByText(msg('bp.social.retry')));
    expect(await screen.findByText('Sky')).toBeTruthy();
    expect(screen.getByText('Orbit')).toBeTruthy();
    expect(userGames).toHaveBeenLastCalledWith('f1', 'page-two');
  });

  it('ignores a late game selection after Back and allows opening the game again', async () => {
    const pending = held<Partial<CatalogGame>>();
    vi.mocked(openByIGDB, { partial: true }).mockReturnValueOnce(pending.promise).mockResolvedValueOnce({ id: 'new' });
    const { ongame } = renderSocial();
    await fireEvent.click(await screen.findByText('Alice'));
    await fireEvent.click(await screen.findByText('Orbit'));
    expect(openByIGDB).toHaveBeenCalledOnce();
    await fireEvent.click(control('back'));
    await fireEvent.click(await screen.findByText('Alice'));
    await fireEvent.click(await screen.findByText('Orbit'));
    pending.resolve({ id: 'old' });
    await pending.promise;
    await tick();
    expect(ongame).toHaveBeenCalledExactlyOnceWith('new');
  });
});
