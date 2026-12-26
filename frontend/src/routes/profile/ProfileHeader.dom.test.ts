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

const badge = (id: string, name: string) => ({ id, name, url: 'https://api.test/v1/profile-badges/' + id + '.svg' });

it('shows server art and translated names in server order, independently of beta access', async () => {
  const custom = { ...badge('pioneer', 'First wave'), names: { ru: 'Первая волна' } };
  currentUser.set({ ...me, tester: true, badges: ['founder'], badgeDetails: [custom, custom, badge('admin', 'Moderator')] });
  const { user } = renderDom(Profile);
  const icons = screen.queryAllByRole('img', { name: /^(Founder|First wave|Moderator|Admin|Tester)$/ });
  expect(icons.map((icon) => icon.getAttribute('aria-label'))).toEqual(['First wave', 'Moderator']);
  expect(icons[0].querySelector('img')?.getAttribute('src')).toBe(custom.url);
  expect(screen.getByRole('heading', { name: 'Ann' })).toBeTruthy();
  await user.tab();
  expect(document.activeElement).toBe(icons[0]);
  expect(document.querySelector('[data-part="tooltip"]')?.textContent?.trim()).toBe('First wave');
  await user.keyboard('{Escape}');
  expect(document.querySelector('[data-part="tooltip"]')).toBeNull();
  locale.set('ru');
  expect(await screen.findByRole('img', { name: 'Первая волна' })).toBe(icons[0]);
  expect(screen.getByRole('img', { name: 'Moderator' })).toBeTruthy();
  currentUser.set({ ...me, id: 'other', displayName: 'Other', tester: true, badges: ['admin'] });
  await screen.findByRole('heading', { name: 'Other' });
  expect(document.querySelector('.badges')).toBeNull();
});

it('drops broken artwork, retries a new profile read and replaces changed art without stale hints', async () => {
  const original = badge('storm', 'Typhon Storm');
  currentUser.set({ ...me, badgeDetails: [original] });
  const { user } = renderDom(Profile);
  const icon = screen.getByRole('img', { name: original.name });
  await user.tab();
  expect(document.activeElement).toBe(icon);
  icon.querySelector('img')!.dispatchEvent(new Event('error'));
  await vi.waitFor(() => expect(document.querySelector('.badges')).toBeNull());
  expect(document.querySelector('[data-part="tooltip"]')).toBeNull();
  currentUser.set({ ...me, badgeDetails: [{ ...original }] });
  await screen.findByRole('img', { name: original.name });
  const updated = { ...original, url: 'https://api.test/v1/profile-badges/v2.svg', name: 'Storm II' };
  currentUser.set({ ...me, badgeDetails: [updated] });
  const changed = await screen.findByRole('img', { name: updated.name });
  expect(changed.querySelector('img')?.src).toBe(updated.url);
  currentUser.set({ ...me, badgeDetails: [badge('spark', 'Typhon Spark')] });
  await screen.findByRole('img', { name: 'Typhon Spark' });
  expect(changed.isConnected).toBe(false);
  currentUser.set(me);
  await vi.waitFor(() => expect(document.querySelector('.badges')).toBeNull());
});
