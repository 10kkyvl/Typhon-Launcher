import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CurrentUser } from '../services/account';
import { friends, type FriendsPage, type FriendView } from '../services/social';
import { getSettings } from '../services/settings';
import { settings } from '../stores/settings';
import { friendsPage } from '../stores/social';
import { authState, currentUser } from '../stores/user';
import SocialPage from './components/SocialPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/social', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/social')>()),
  friends: vi.fn(),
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
});

function renderSocial() {
  render(SocialPage, { props: { onback: vi.fn(), ongame: vi.fn(), onaccount: vi.fn(), requestText: vi.fn(async () => null) } });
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

  it('reads the list of the account that signed in instead', async () => {
    renderSocial();
    expect(await screen.findByText('Alice')).toBeTruthy();
    vi.mocked(friends).mockResolvedValue(page(friend('f3', 'Carol')));

    currentUser.set(account({ id: 'u2' }));

    expect(await screen.findByText('Carol')).toBeTruthy();
    expect(friends).toHaveBeenCalledTimes(2);
  });
});
