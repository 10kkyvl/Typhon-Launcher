import { screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { AccountError, type CurrentUser } from '../../lib/services/account';
import type { Settings } from '../../lib/services/settings';
import { accountErrorText, accountMessage } from '../../lib/services/accountMessages';
import {
  blocks,
  profile as fetchProfile,
  sendRequest,
  unblock,
  type CommonGame,
  type SendResult,
  type UserCard,
} from '../../lib/services/social';
import { openChat } from '../../lib/stores/messaging';
import { resetHistory } from '../../lib/stores/router';
import { settings } from '../../lib/stores/settings';
import { toasts } from '../../lib/stores/toasts';
import { get } from 'svelte/store';
import { authState, currentUser } from '../../lib/stores/user';
import { renderDom } from '../../lib/testing/dom';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';
import { description } from '../../lib/testing/hints';
import UserProfile from './UserProfile.svelte';
import { draftStorage, player } from './userTesting';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../../bindings/typhon/internal/social', async (original) => (await import('./userTesting')).fakeService(await original(), 'social'));
vi.mock('../../../bindings/typhon/internal/messaging', async (original) => (await import('./userTesting')).fakeService(await original(), 'messaging'));
vi.mock('../../lib/services/social', async (original) => (await import('./userTesting')).socialService(await original()));
vi.mock('../../lib/stores/messaging', async (original) => (await import('./userTesting')).messagingStore(await original()));

beforeEach(() => {
  settings.set({ accountSync: true } as Settings);
  authState.set('authenticated');
  resetBindings();
  toasts.set([]);
});

afterEach(() => {
  expect(calls).toEqual([]);
  vi.mocked(fetchProfile).mockReset();
  vi.mocked(sendRequest).mockReset();
  vi.mocked(blocks).mockReset();
  vi.mocked(unblock).mockReset();
  vi.mocked(openChat).mockReset();
  settings.set(null);
  document.body.replaceChildren();
  currentUser.set(null);
  authState.set('bootstrapping');
  resetHistory();
});

// The server answers a profile of a player either of the two has blocked as "user not found"
// (typhon-backend social.Service.profile → ErrNotFound → 404 user_not_found): the page cannot tell
// it from a name nobody has, so it says both.
describe("a user's page: a player it cannot show", () => {
  it('"not found" from the server says the name may be wrong or one of the two blocked the other', async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    renderDom(UserProfile, { username: 'ann' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.userNotFoundTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.userNotFoundHiddenDesc'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('a page opened without a name says only that there is no such player', async () => {
    renderDom(UserProfile, { username: '' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.userNotFoundTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.userNotFoundDesc'))).toBeTruthy();
    expect(vi.mocked(fetchProfile)).not.toHaveBeenCalled();
  });
});

// The viewer's own block list tells one case apart: a player the viewer blocked.
describe("a user's page: a player the viewer blocked", () => {
  const card = (patch: Partial<UserCard> = {}) => ({ id: 'u1', username: 'ann', displayName: 'Ann', avatarUrl: '', ...patch }) as UserCard;
  const bob = card({ id: 'u2', username: 'bob', displayName: 'Bob' });
  const unblockButton = () => screen.getByRole('button', { name: msg('social.unblockButton') });
  const blockedTitle = () => screen.queryByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
  const toastLines = () => get(toasts).map((t) => [t.kind, t.message]);

  function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (err: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  }

  it('says the viewer blocked the player and offers Unblock, without the "not found" words', async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    vi.mocked(blocks).mockResolvedValue([bob, card({ username: 'Ann' })]);
    renderDom(UserProfile, { username: 'ann' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.userBlockedByYouDesc'))).toBeTruthy();
    expect(unblockButton()).toBeTruthy();
    expect(screen.queryByText(msg('social.userNotFoundTitle'))).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('a name the block list does not have keeps "not found" as it was', async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    vi.mocked(blocks).mockResolvedValue([bob]);
    renderDom(UserProfile, { username: 'ann' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.userNotFoundTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.userNotFoundHiddenDesc'))).toBeTruthy();
    expect(vi.mocked(blocks)).toHaveBeenCalledTimes(1);
    expect(blockedTitle()).toBeNull();
    expect(screen.queryByRole('button', { name: msg('social.unblockButton') })).toBeNull();
  });

  it('a block list that cannot be read keeps "not found" and says nothing more', async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    vi.mocked(blocks).mockRejectedValue(new AccountError('network'));
    renderDom(UserProfile, { username: 'ann' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.userNotFoundTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.userNotFoundHiddenDesc'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(toastLines()).toEqual([]);
  });

  it('a profile that loads is not looked up in the block list', async () => {
    vi.mocked(fetchProfile).mockResolvedValue(player());
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    expect(vi.mocked(blocks)).not.toHaveBeenCalled();
  });

  it('does not name a blocked player in another session', async () => {
    currentUser.set({ id: 'first' } as CurrentUser);
    vi.mocked(fetchProfile).mockRejectedValueOnce(new AccountError('user_not_found'));
    vi.mocked(blocks).mockResolvedValue([card()]);
    const call = deferred<void>();
    vi.mocked(unblock).mockReturnValueOnce(call.promise);
    const view = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
    await view.user.click(unblockButton());
    expect(unblock).toHaveBeenCalledTimes(1);
    view.unmount();
    currentUser.set(null);
    call.resolve();
    await call.promise;
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(toastLines()).toEqual([]);
  });

  it('Unblock is busy while it runs; then the profile loads, says so and takes the focus', async () => {
    vi.mocked(fetchProfile).mockRejectedValueOnce(new AccountError('user_not_found')).mockResolvedValue(player());
    vi.mocked(blocks).mockResolvedValue([card()]);
    const call = deferred<void>();
    vi.mocked(unblock).mockReturnValue(call.promise);
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });

    await user.click(unblockButton());
    expect(unblockButton().getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(unblockButton());
    await user.click(unblockButton());
    expect(vi.mocked(unblock)).toHaveBeenCalledTimes(1);
    expect(vi.mocked(unblock)).toHaveBeenCalledWith('u1');

    call.resolve();
    expect(await screen.findByText('@ann', { selector: '.username' })).toBeTruthy();
    expect(blockedTitle()).toBeNull();
    expect(toastLines()).toEqual([['success', msg('social.userUnblocked')]]);
    expect(vi.mocked(fetchProfile)).toHaveBeenCalledTimes(2);
    await vi.waitFor(() => expect(document.activeElement?.hasAttribute('data-relation-control')).toBe(true));
  });

  it('a failed Unblock says so on the page in its words and the page stays', async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    vi.mocked(blocks).mockResolvedValue([card()]);
    const err = new AccountError('rate_limited');
    vi.mocked(unblock).mockRejectedValue(err);
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });

    await user.click(unblockButton());

    expect((await screen.findByRole('alert')).textContent).toContain(accountErrorText(err, msg('social.unblockFailed')));
    expect(blockedTitle()).toBeTruthy();
    expect(unblockButton().hasAttribute('aria-busy')).toBe(false);
    expect(vi.mocked(fetchProfile)).toHaveBeenCalledTimes(1);
  });

  it('the block list answering for a player the page has left changes nothing', async () => {
    vi.mocked(fetchProfile).mockImplementation(async (name: string) => {
      if (name === 'ann') throw new AccountError('user_not_found');
      return player({ id: 'u2', username: 'bob', displayName: 'Bob' });
    });
    const list = deferred<UserCard[]>();
    vi.mocked(blocks).mockReturnValue(list.promise);
    const { rerender } = renderDom(UserProfile, { username: 'ann' });
    await vi.waitFor(() => expect(vi.mocked(blocks)).toHaveBeenCalledTimes(1));

    await rerender({ username: 'bob' });
    await screen.findByText('@bob', { selector: '.username' });
    list.resolve([card()]);
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));

    expect(screen.getByText('@bob', { selector: '.username' })).toBeTruthy();
    expect(blockedTitle()).toBeNull();
  });

  it('an Unblock that ends after the page has left says so naming the player and reads nothing', async () => {
    vi.mocked(fetchProfile).mockImplementation(async (name: string) => {
      if (name === 'ann') throw new AccountError('user_not_found');
      return player({ id: 'u2', username: 'bob', displayName: 'Bob' });
    });
    vi.mocked(blocks).mockResolvedValue([card()]);
    const call = deferred<void>();
    vi.mocked(unblock).mockReturnValue(call.promise);
    const { user, rerender } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
    await user.click(unblockButton());

    await rerender({ username: 'bob' });
    await screen.findByText('@bob', { selector: '.username' });
    call.resolve();

    await vi.waitFor(() => expect(toastLines()).toEqual([['success', msg('social.userUnblockedNamed', { name: 'Ann' })]]));
    expect(vi.mocked(fetchProfile).mock.calls.map(([name]) => name)).toEqual(['ann', 'bob']);
    expect(screen.getByText('@bob', { selector: '.username' })).toBeTruthy();
  });

  it('an Unblock that fails after the page has left says so once, naming the player with the reason, and nothing on the page', async () => {
    vi.mocked(fetchProfile).mockImplementation(async (name: string) => {
      if (name === 'ann') throw new AccountError('user_not_found');
      return player({ id: 'u2', username: 'bob', displayName: 'Bob' });
    });
    vi.mocked(blocks).mockResolvedValue([card()]);
    const call = deferred<void>();
    vi.mocked(unblock).mockReturnValue(call.promise);
    const { user, rerender } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
    await user.click(unblockButton());

    await rerender({ username: 'bob' });
    await screen.findByText('@bob', { selector: '.username' });
    call.reject(new AccountError('rate_limited'));

    const what = msg('social.userUnblockFailedNamed', { name: 'Ann' });
    const why = accountMessage('rate_limited', '');
    expect(why).not.toBe('');
    await vi.waitFor(() => expect(toastLines()).toEqual([['danger', msg('social.userActionFailedWhy', { what, why })]]));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText('@bob', { selector: '.username' })).toBeTruthy();
  });

  it('an Unblock whose profile read then fails shows the failure and hands the focus to its Retry', async () => {
    vi.mocked(fetchProfile).mockRejectedValueOnce(new AccountError('user_not_found')).mockRejectedValue(new AccountError('rate_limited'));
    vi.mocked(blocks).mockResolvedValue([card()]);
    vi.mocked(unblock).mockResolvedValue();
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });

    await user.click(unblockButton());

    const retry = await screen.findByRole('button', { name: msg('common.retry') });
    expect(screen.getByRole('alert').textContent).toContain(accountErrorText(new AccountError('rate_limited'), msg('social.userLoadFailed')));
    await vi.waitFor(() => expect(document.activeElement).toBe(retry));
  });

  it("a second blocked player's Unblock works while the first one's still runs", async () => {
    vi.mocked(fetchProfile).mockRejectedValue(new AccountError('user_not_found'));
    vi.mocked(blocks).mockResolvedValue([card(), bob]);
    const first = deferred<void>();
    vi.mocked(unblock).mockReturnValueOnce(first.promise).mockReturnValue(new Promise<void>(() => {}));
    const { user, rerender } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
    await user.click(unblockButton());

    await rerender({ username: 'bob' });
    await vi.waitFor(() => expect(vi.mocked(blocks)).toHaveBeenCalledTimes(2));
    await screen.findByRole('heading', { level: 2, name: msg('social.userBlockedByYouTitle') });
    expect(unblockButton().hasAttribute('aria-busy')).toBe(false);

    await user.click(unblockButton());
    expect(vi.mocked(unblock).mock.calls).toEqual([['u1'], ['u2']]);
    expect(unblockButton().getAttribute('aria-busy')).toBe('true');
  });
});

describe("a user's page: account sync not consented", () => {
  it('shows the consent picture of the friends screen and asks the server nothing', async () => {
    settings.set({ accountSync: false } as Settings);
    renderDom(UserProfile, { username: 'ann' });

    expect(await screen.findByRole('heading', { level: 2, name: msg('social.friendsConsentTitle') })).toBeTruthy();
    expect(screen.getByText(msg('social.friendsConsentDesc'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(vi.mocked(fetchProfile)).not.toHaveBeenCalled();
  });

  it('its button opens the consent dialog', async () => {
    settings.set({ accountSync: false } as Settings);
    const { user } = renderDom(UserProfile, { username: 'ann' });

    await user.click(await screen.findByRole('button', { name: msg('social.friendsEnableSync') }));

    expect(within(screen.getByRole('dialog')).getByRole('heading', { name: msg('modals.socialConsentTitle') })).toBeTruthy();
  });

  it('once consented, the page reads the profile', async () => {
    settings.set({ accountSync: false } as Settings);
    vi.mocked(fetchProfile).mockResolvedValue(player());
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByRole('heading', { level: 2, name: msg('social.friendsConsentTitle') });

    settings.set({ accountSync: true } as Settings);

    expect(await screen.findByText('@ann', { selector: '.username' })).toBeTruthy();
    expect(vi.mocked(fetchProfile)).toHaveBeenCalledWith('ann');
  });
});

describe("a user's page: offline", () => {
  const add = () => screen.getByRole('button', { name: msg('social.relationNone') });

  it('the relation actions say before the press that they need the server, and a press asks nothing', async () => {
    authState.set('offline');
    vi.mocked(fetchProfile).mockResolvedValue(player());
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    expect(add().getAttribute('aria-disabled')).toBe('true');
    expect(description(add())).toBe(msg('social.userActionsNeedConnection'));
    expect(description(screen.getByRole('button', { name: msg('social.moreLabel') }))).toBe(msg('social.userActionsNeedConnection'));
    await user.click(add());
    expect(vi.mocked(sendRequest)).not.toHaveBeenCalled();
  });

  it("on a friend's page the friend menu says why it waits", async () => {
    authState.set('offline');
    vi.mocked(fetchProfile).mockResolvedValue(player({ relation: 'friend' }));
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    const more = screen.getByRole('button', { name: msg('social.moreLabel') });
    expect(more.getAttribute('aria-disabled')).toBe('true');
    expect(description(more)).toBe(msg('social.userActionsNeedConnection'));
  });

  it("on a friend's page Write and Invite say why they wait, and a press opens no chat and writes no draft", async () => {
    authState.set('offline');
    const drafts = draftStorage();
    const game = { igdbId: 7, title: 'Hades', coverUrl: '', viewerOwned: true, targetOwned: true } as CommonGame;
    vi.mocked(fetchProfile).mockResolvedValue(player({ relation: 'friend', common: { count: 1, games: [game] } }));
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    for (const name of [msg('social.chatWrite'), msg('social.userCommonInvite')]) {
      const control = screen.getByRole('button', { name });
      expect(control.getAttribute('aria-disabled'), name).toBe('true');
      expect(description(control), name).toBe(msg('social.userActionsNeedConnection'));
      await user.click(control);
      control.focus();
      await user.keyboard('{Enter}');
    }
    expect(vi.mocked(openChat)).not.toHaveBeenCalled();
    expect([...drafts.values()]).toEqual([]);
  });

  it('a request from the player: Accept and Decline each say why they wait', async () => {
    authState.set('offline');
    vi.mocked(fetchProfile).mockResolvedValue(player({ relation: 'incoming' }));
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    for (const name of [msg('social.relationIncoming'), msg('social.declineButton')]) {
      const control = screen.getByRole('button', { name });
      expect(control.getAttribute('aria-disabled'), name).toBe('true');
      expect(description(control), name).toBe(msg('social.userActionsNeedConnection'));
    }
  });

  it('a request sent to the player: Cancel request says why it waits', async () => {
    authState.set('offline');
    vi.mocked(fetchProfile).mockResolvedValue(player({ relation: 'outgoing' }));
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    const cancel = screen.getByRole('button', { name: msg('social.cancelRequestButton') });
    expect(cancel.getAttribute('aria-disabled')).toBe('true');
    expect(description(cancel)).toBe(msg('social.userActionsNeedConnection'));
  });

  it('going offline keeps the profile read last and holds its actions; back online they work again', async () => {
    vi.mocked(fetchProfile).mockResolvedValue(player());
    vi.mocked(sendRequest).mockResolvedValue({ accepted: false } as SendResult);
    const { user } = renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    authState.set('offline');

    await vi.waitFor(() => expect(add().getAttribute('aria-disabled')).toBe('true'));
    expect(screen.getByText('@ann', { selector: '.username' })).toBeTruthy();
    expect(vi.mocked(fetchProfile)).toHaveBeenCalledTimes(1);

    authState.set('authenticated');
    await vi.waitFor(() => expect(add().hasAttribute('aria-disabled')).toBe(false));
    await user.click(add());
    expect(vi.mocked(sendRequest)).toHaveBeenCalledWith('ann');
  });
});

describe("a user's page: headings", () => {
  // One h1 names the player from the first frame (the shell moves focus to it on arrival, before the
  // profile has come); the display name heads the profile; its cards are h3, as the kit's Card draws them.
  it('one h1, the @name; then the display name; no level skipped', async () => {
    vi.mocked(fetchProfile).mockResolvedValue(
      player({
        relation: 'friend',
        recentlyPlayed: [{ igdbId: 1, title: 'Hades', coverUrl: '', status: '', favorite: false, lastPlayedAt: null }],
        mutualFriends: [{ id: 'u3', username: 'cid', displayName: 'Cid', avatarUrl: '' }],
        mutualCount: 1,
      }),
    );
    renderDom(UserProfile, { username: 'ann' });
    await screen.findByText('@ann', { selector: '.username' });

    const headings = screen.getAllByRole('heading').map((h) => [Number(h.tagName.slice(1)), h.textContent?.trim()] as const);
    expect(headings.filter(([level]) => level === 1)).toEqual([[1, '@ann']]);
    expect(headings[1]).toEqual([2, 'Ann']);
    expect(headings.length).toBeGreaterThan(2);
    headings.forEach(([level], i) => expect(level - (headings[i - 1]?.[0] ?? 0), `${i}`).toBeLessThanOrEqual(1));
  });
});

it.each(['bootstrapping', 'unauthenticated', 'unavailable'] as const)(
  'does not ask for a player while the session is %s',
  async (state) => {
    authState.set(state);
    vi.mocked(fetchProfile).mockResolvedValue(player());
    const view = renderDom(UserProfile, { username: 'ann' });
    await view.rerender({ username: 'bob' });
    expect(fetchProfile).not.toHaveBeenCalled();
    expect(blocks).not.toHaveBeenCalled();
  },
);

it('discards a lookup from before the viewer left and reopened the same profile', async () => {
  const first = Promise.withResolvers<ReturnType<typeof player>>();
  vi.mocked(fetchProfile)
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce(player({ username: 'bob', id: 'u2' }))
    .mockResolvedValueOnce(player({ relation: 'friend' }));
  const view = renderDom(UserProfile, { username: 'ann' });
  await view.rerender({ username: 'bob' });
  await screen.findByText('@bob', { selector: '.username' });
  await view.rerender({ username: 'ann' });
  await screen.findByText('@ann', { selector: '.username' });
  expect(vi.mocked(fetchProfile).mock.calls.map(([name]) => name)).toEqual(['ann', 'bob', 'ann']);
  first.reject(new AccountError('user_not_found'));
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(blocks).not.toHaveBeenCalled();
  expect(screen.getByText('@ann', { selector: '.username' })).toBeTruthy();
});
