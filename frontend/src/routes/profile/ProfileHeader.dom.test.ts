import { screen } from '@testing-library/svelte';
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
  leaveGuest: vi.fn(),
}));

import { locale, msg } from '../../lib/i18n';
import { AccountError, DEFAULT_PROFILE, type CurrentUser } from '../../lib/services/account';
import { accountErrorText } from '../../lib/services/accountMessages';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import { authState, currentUser, leaveGuest, saveProfile } from '../../lib/stores/user';
import Profile from './Profile.svelte';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';

// The profile page of a signed-in user with the header's own editor open (More → Edit): name, username,
// about.
const me: CurrentUser = {
  id: 'u1',
  username: 'ann',
  displayName: 'Ann',
  email: 'ann@example.com',
  avatarUrl: '',
  bio: '',
  profile: DEFAULT_PROFILE,
  createdAt: '2025-01-01T00:00:00Z',
};

beforeEach(() => {
  resetBindings();
  locale.set('en');
  authState.set('authenticated');
  currentUser.set(me);
  vi.mocked(saveProfile).mockReset();
  vi.mocked(leaveGuest).mockReset();
});

afterEach(() => {
  expect(calls).toEqual([]);
  currentUser.set(null);
  authState.set('bootstrapping');
  document.body.replaceChildren();
});

async function headerEditor() {
  const view = renderDom(Profile);
  await view.user.click(screen.getByRole('button', { name: 'More' }));
  await view.user.click(screen.getByRole('menuitem', { name: 'Edit' }));
  return view;
}

describe('the profile header editor', () => {
  it('names each field by its label alone, and a refused username marks that field and is tied to it', async () => {
    vi.mocked(saveProfile).mockRejectedValue(new AccountError('username_taken'));
    const { user } = await headerEditor();
    const username = screen.getByRole('textbox', { name: 'Username' });
    const displayName = screen.getByRole('textbox', { name: 'Display name' });
    expect(screen.getByRole('textbox', { name: 'About' })).toBeTruthy();

    await user.clear(username);
    await user.type(username, 'neo');
    await user.click(screen.getByRole('button', { name: 'Save' }));

    const text = accountErrorText(new AccountError('username_taken'));
    expect(screen.getByRole('textbox', { name: 'Username' })).toBe(username);
    expect(username.getAttribute('aria-invalid')).toBe('true');
    // Described by its hint and then by the error, the error last.
    const error = document.getElementById((username.getAttribute('aria-describedby') ?? '').split(' ').at(-1) ?? '');
    expect(error?.textContent).toBe(text);
    expect(error?.getAttribute('role')).toBe('alert');
    expect(displayName.getAttribute('aria-invalid')).not.toBe('true');
    expect(displayName.hasAttribute('aria-describedby')).toBe(false);
  });

  it('a save that is refused as a whole says so in a danger notice', async () => {
    vi.mocked(saveProfile).mockResolvedValue(false);
    const { user } = await headerEditor();
    await user.type(screen.getByRole('textbox', { name: 'About' }), 'Hi');

    await user.click(screen.getByRole('button', { name: 'Save' }));

    const alert = screen.getByRole('alert');
    expect(alert.textContent?.trim()).toBe('The previous save is still running. Try again in a moment.');
    expect(alert.closest('[data-tone="danger"]')).not.toBeNull();
  });
});

describe("the guest's sign in and create account", () => {
  it('while one of them runs, both stay reachable, say why they wait, and a press starts nothing more', async () => {
    let finish = () => {};
    vi.mocked(leaveGuest).mockReturnValue(new Promise<void>((resolve) => (finish = resolve)));
    authState.set('guest');
    currentUser.set(null);
    const { user } = renderDom(Profile);
    const signIn = screen.getByRole('button', { name: msg('social.signInButton') });
    const register = screen.getByRole('button', { name: msg('social.createAccountButton') });

    await user.click(signIn);

    for (const control of [signIn, register]) {
      expect(tabbable(control)).toBe(true);
      expect(control.getAttribute('aria-disabled')).toBe('true');
      expect(description(control)).toBe(msg('modals.actionRunning'));
      await user.click(control);
      expect(document.activeElement).toBe(control);
    }
    expect(leaveGuest).toHaveBeenCalledTimes(1);
    finish();
  });
});

it('shows only granted roles in order, describes them on focus and clears them on account change', async () => {
  currentUser.set({ ...me, tester: true, badges: ['admin', 'founder', 'admin', 'unknown', 'developer', 'storm', 'spark', 'storm'] });
  const { user } = renderDom(Profile);
  const icons = screen.queryAllByRole('img', { name: /^(Founder|Developer|Admin|Tester|Typhon Spark|Typhon Storm)$/ });
  expect(icons.map((icon) => icon.getAttribute('aria-label'))).toEqual(['Developer', 'Admin', 'Typhon Storm']);
  expect(screen.getByRole('heading', { name: 'Ann' })).toBeTruthy();
  await user.tab();
  expect(document.activeElement).toBe(icons[0]);
  expect(document.querySelector('[data-part="tooltip"]')?.textContent?.trim()).toBe('Developer');
  await user.keyboard('{Escape}');
  expect(document.querySelector('[data-part="tooltip"]')).toBeNull();
  currentUser.set({ ...me, id: 'other', displayName: 'Other', tester: true });
  await screen.findByRole('heading', { name: 'Other' });
  expect(screen.queryByRole('img', { name: /^(Founder|Developer|Admin|Tester|Typhon Spark|Typhon Storm)$/ })).toBeNull();
});

it('updates the single plan icon on a downgrade and hides a retired grant', async () => {
  currentUser.set({ ...me, badges: ['storm'] });
  const { user } = renderDom(Profile);
  expect(screen.queryByRole('img', { name: 'Typhon Storm' })).toBeTruthy();
  currentUser.set({ ...me, badges: ['spark'] });
  const spark = await screen.findByRole('img', { name: 'Typhon Spark' });
  expect(screen.queryByRole('img', { name: 'Typhon Storm' })).toBeNull();
  await user.tab();
  expect(document.activeElement).toBe(spark);
  expect(document.querySelector('[data-part="tooltip"]')?.textContent?.trim()).toBe('Typhon Spark');
  currentUser.set({ ...me, badges: ['founder'] });
  await vi.waitFor(() => expect(spark.isConnected).toBe(false));
  expect(document.querySelector('[data-part="tooltip"]')).toBeNull();
  expect(document.querySelector('.badges')).toBeNull();
});
