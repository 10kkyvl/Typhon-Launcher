import { screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../../bindings/typhon/internal/account', async (original) => (await import('./profileTesting')).fakeService(await original(), 'account'));
vi.mock('../../../bindings/typhon/internal/profile', async (original) => (await import('./profileTesting')).fakeService(await original(), 'profile'));
vi.mock('../../../bindings/typhon/internal/messaging', async (original) => (await import('./profileTesting')).fakeService(await original(), 'messaging'));
vi.mock('../../lib/services/account', async (original) => (await import('./profileTesting')).accountService(await original()));
vi.mock('../../lib/services/profile', async (original) => (await import('./profileTesting')).profileService(await original()));
vi.mock('../../lib/services/profileCover', async (original) => (await import('./profileTesting')).coverService(await original()));
vi.mock('../../lib/stores/messaging', async (original) => (await import('./profileTesting')).messagingStore(await original()));
vi.mock('../../lib/stores/user', async (actual) => ({
  ...(await actual<typeof import('../../lib/stores/user')>()),
  saveProfile: vi.fn(),
}));

import { locale } from '../../lib/i18n';
import { DEFAULT_PROFILE, type CurrentUser, type ProfileSettings } from '../../lib/services/account';
import { EMPTY_SNAPSHOT, getProfileSnapshot } from '../../lib/services/profile';
import { profileSnapshot } from '../../lib/stores/profile';
import { navigate, route } from '../../lib/stores/router';
import { authState, currentUser, saveProfile } from '../../lib/stores/user';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import Profile from './Profile.svelte';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';

// The profile page of a signed-in user, as it is shown (not edited).
function signIn(profile: Partial<ProfileSettings> = {}) {
  const me: CurrentUser = {
    id: 'u1',
    username: 'ann',
    displayName: 'Ann',
    email: 'ann@example.com',
    avatarUrl: '',
    bio: '',
    profile: { ...DEFAULT_PROFILE, ...profile },
    createdAt: '2025-01-01T00:00:00Z',
  };
  currentUser.set(me);
}

beforeEach(() => {
  resetBindings();
  locale.set('en');
  authState.set('authenticated');
  vi.mocked(getProfileSnapshot).mockResolvedValue(EMPTY_SNAPSHOT);
  vi.mocked(saveProfile).mockReset();
  navigate('profile');
});

afterEach(() => {
  expect(calls).toEqual([]);
  currentUser.set(null);
  authState.set('bootstrapping');
  profileSnapshot.set(EMPTY_SNAPSHOT);
  document.body.replaceChildren();
});

describe('the profile page', () => {
  it('asks for the signed-in profile effect and leaves the page usable without a grant', async () => {
    signIn();
    const request = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubEnv('VITE_LOCAL_PROFILE_EFFECTS', '1');
    vi.stubGlobal('fetch', request);
    try {
      const view = renderDom(Profile);
      await vi.waitFor(() => expect(request).toHaveBeenCalledWith(
        'http://127.0.0.1:19737/profiles/ann', expect.objectContaining({ credentials: 'omit' }),
      ));
      expect(view.container.querySelector('.print')).toBeNull();
      expect(view.container.querySelector('.coast')).toBeTruthy();
      expect(screen.getByRole('button', { name: 'More' }).hasAttribute('disabled')).toBe(false);
    } finally {
      vi.unstubAllGlobals();
      vi.unstubAllEnvs();
    }
  });

  it('leaves no empty column when the last sidebar section disappears', async () => {
    signIn();
    const genres = { genres: [{ name: 'Strategy', share: 1 }], other: 0, unknown: 0 };
    vi.mocked(getProfileSnapshot).mockResolvedValue({ ...EMPTY_SNAPSHOT, genres });
    const { container } = renderDom(Profile);
    await vi.waitFor(() => expect(container.querySelector('.overview aside section')).not.toBeNull());
    expect(container.querySelector('.overview aside:empty')).toBeNull();
    profileSnapshot.set(EMPTY_SNAPSHOT);
    await vi.waitFor(() => expect(container.querySelector('.overview aside:empty')).not.toBeNull());
  });

  it('stats hidden from others carry the status badge "Hidden", a Tab stop described by who it is hidden from', async () => {
    signIn({ showStats: false });
    renderDom(Profile);

    // The figures, and the badge beside them, come with the first read.
    const badges = (await screen.findAllByText('Hidden')).filter((element) => description(element) === 'Stats hidden from others. You can see them.');
    expect(badges).toHaveLength(1);
    expect(tabbable(badges[0])).toBe(true);
    expect(badges[0].classList.contains('badge')).toBe(true);
  });

  it('the game being played is an accent status badge with its gamepad, holding the whole title', async () => {
    signIn({ layout: { version: 1, blocks: [] } });
    const title = 'The Legend of a Game Whose Title Runs Far Longer Than Any Header Line';
    const running = { id: 'g1', title, cover: '', playtimeSeconds: 0, status: '' };
    vi.mocked(getProfileSnapshot).mockResolvedValue({ ...EMPTY_SNAPSHOT, running: [running] });
    renderDom(Profile);

    const label = await screen.findByText(`Playing ${title}`);
    const badge = label.closest('.badge.accent.wrap');
    expect(badge).not.toBeNull();
    expect(badge?.querySelector('.icon svg')).toBeTruthy();
  });

  it('"View all activity" is a text link under the activity; Enter on it opens the history', async () => {
    signIn({ layout: { version: 1, blocks: [{ id: 'a', type: 'activity', width: 'half', config: {} }] } });
    const played = { id: 'g1', title: 'Hades', cover: '', playtimeSeconds: 3600, status: '' };
    vi.mocked(getProfileSnapshot).mockResolvedValue({ ...EMPTY_SNAPSHOT, activity: [{ date: '2026-11-10', entries: [{ game: played, seconds: 3600 }] }] });
    const { user } = renderDom(Profile);
    const all = await screen.findByRole('button', { name: 'View all activity' });
    expect(all.classList.contains('text-link')).toBe(true);
    all.focus();

    await user.keyboard('{Enter}');

    expect(get(route).name).toBe('history');
  });

  it('the privacy dialog says it needs the connection in a warning notice, and a refused save in a danger notice', async () => {
    signIn();
    const { user } = renderDom(Profile);
    await user.click(screen.getByRole('button', { name: 'More' }));
    await user.click(screen.getByRole('menuitem', { name: 'Profile privacy' }));
    const dialog = screen.getByRole('dialog', { name: 'Profile settings' });
    expect(within(dialog).queryByText('Profile settings can only change while connected to the server.')).toBeNull();
    vi.mocked(saveProfile).mockResolvedValue(false);

    await user.click(within(dialog).getByRole('button', { name: 'Save' }));

    const alert = within(dialog).getByRole('alert');
    expect(alert.textContent?.trim()).toBe('The previous save is still running. Try again in a moment.');
    expect(alert.closest('[data-tone="danger"]')).not.toBeNull();

    authState.set('offline');
    // Said in the notice, and as the reason of the refused Save.
    const offline = await within(dialog).findAllByText('Profile settings can only change while connected to the server.');
    expect(offline.some((text) => text.closest('[data-tone="warning"]'))).toBe(true);
  });
});
