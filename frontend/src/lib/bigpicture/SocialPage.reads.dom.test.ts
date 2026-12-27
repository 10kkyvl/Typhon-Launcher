import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CurrentUser } from '../services/account';
import { friends, type FriendsPage, type FriendView } from '../services/social';
import { get } from 'svelte/store';
import { held } from '../testing/gameDialogsTesting';
import { getSettings, saveSettingsPatch, type Settings } from '../services/settings';
import { settings } from '../stores/settings';
import { friendsPage } from '../stores/social';
import { authState, currentUser } from '../stores/user';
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
  vi.mocked(saveSettingsPatch).mockReset();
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
