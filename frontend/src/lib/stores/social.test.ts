import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { msg } from '../i18n';

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn(() => vi.fn()) },
  Call: { ByID: vi.fn() },
  CancellablePromise: class {},
}));
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));
vi.mock('./settings', async () => {
  const { writable } = await import('svelte/store');
  return { settings: writable({ accountSync: true }), initSettings: vi.fn(), updateSettings: vi.fn() };
});
vi.mock('../services/settings', () => ({
  getSettings: vi.fn(),
  saveSettingsPatch: vi.fn(),
  saveConsent: vi.fn(),
  setupLibrary: vi.fn(),
  proposeLibraryPath: vi.fn(),
}));
vi.mock('../services/account', () => {
  class AccountError extends Error {
    code: string;
    field: string;
    constructor(code: string, field = '') {
      super(code);
      this.name = 'AccountError';
      this.code = code;
      this.field = field;
    }
  }
  return {
    AccountError,
    bootstrapSession: vi.fn(),
    continueAsGuest: vi.fn(),
    register: vi.fn(),
    login: vi.fn(),
    logout: vi.fn(),
    fetchCurrentUser: vi.fn(),
    updateProfile: vi.fn(),
    pickAvatar: vi.fn(),
    uploadAvatar: vi.fn(),
    removeAvatar: vi.fn(),
  };
});
vi.mock('../services/social', () => ({
  emptyFriendsPage: () => ({ friends: [], incoming: [], outgoing: [] }),
  friends: vi.fn(async () => ({ friends: [], incoming: [], outgoing: [] })),
  kick: vi.fn(async () => {}),
  refresh: vi.fn(async () => {}),
  toFriendsPage: (data: unknown) => data,
  feed: vi.fn(async () => ({ events: [], next: 0 })),
  react: vi.fn(async () => {}),
  unreact: vi.fn(async () => {}),
}));

function request(id: string) {
  return { id, username: id, displayName: id, avatarUrl: '', createdAt: '', mutualCount: 0, commonCount: 0 };
}

function friend(id: string) {
  return { id, username: id, displayName: id, avatarUrl: '', since: '' };
}

function page(friends: number, incoming: number) {
  return {
    friends: Array.from({ length: friends }, (_, i) => friend(`f${i}`)),
    incoming: Array.from({ length: incoming }, (_, i) => request(`i${i}`)),
    outgoing: [],
  };
}

/** A launcher started signed out, and then a sign-in: nothing has been read for the account yet. */
async function load() {
  vi.resetModules();
  const social = await import('./social');
  const { authState } = await import('./user');
  await social.initSocial();
  authState.set('unauthenticated');
  authState.set('authenticated');
  return { ...social, authState };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

async function flush() {
  for (let i = 0; i < 10; i++) await Promise.resolve();
}

beforeEach(async () => {
  vi.clearAllMocks();
  const { settings } = await import('./settings');
  settings.set({ accountSync: true } as never);
});

describe('сброс состояния при смене аккаунта', () => {
  it('выход из аккаунта очищает список друзей', async () => {
    const { friendsPage, authState } = await load();
    friendsPage.set(page(2, 1));

    authState.set('unauthenticated');

    expect(get(friendsPage)).toEqual({ friends: [], incoming: [], outgoing: [] });
  });

  it('переход в гостя очищает список друзей', async () => {
    const { friendsPage, authState } = await load();
    friendsPage.set(page(2, 1));

    authState.set('guest');

    expect(get(friendsPage)).toEqual({ friends: [], incoming: [], outgoing: [] });
  });

  it('вход в аккаунт просит бэкенд перечитать список', async () => {
    const { authState } = await load();
    const { kick } = await import('../services/social');
    authState.set('unauthenticated');
    vi.mocked(kick).mockClear();

    authState.set('authenticated');

    expect(kick).toHaveBeenCalledTimes(1);
  });
});

describe('отключение синхронизации аккаунта', () => {
  it('снятое согласие очищает ленту', async () => {
    await load();
    const { settings } = await import('./settings');
    const { feedEvents, feedReady } = await import('./feed');
    settings.set({ accountSync: true } as never);
    feedEvents.set([{ id: 1 } as never]);
    feedReady.set(true);

    settings.set({ accountSync: false } as never);

    expect(get(feedEvents)).toEqual([]);
    expect(get(feedReady)).toBe(false);
  });

  it('включённая синхронизация ленту не трогает', async () => {
    await load();
    const { settings } = await import('./settings');
    const { feedEvents } = await import('./feed');
    settings.set({ accountSync: false } as never);
    feedEvents.set([{ id: 1 } as never]);

    settings.set({ accountSync: true } as never);

    expect(get(feedEvents)).toEqual([{ id: 1 }]);
  });

  async function consented() {
    const store = await load();
    const { settings } = await import('./settings');
    const service = await import('../services/social');
    const { Events } = await import('@wailsio/runtime');
    vi.mocked(service.friends).mockReset();
    vi.mocked(service.refresh).mockReset();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    settings.set({ accountSync: true } as never);
    return { ...store, settings, service, handler };
  }

  it('S11 снятое согласие убирает список друзей и заявки: показывать их больше нечем', async () => {
    const { friendsLoaded, friendsPage, handler, incomingCount, needsSocialConsent, settings } = await consented();
    handler({ data: page(4, 1) });

    settings.set({ accountSync: false } as never);

    expect([get(needsSocialConsent), get(friendsLoaded), get(friendsPage).friends.length, get(incomingCount)]).toEqual([true, false, 0, 0]);
  });

  it('drops late friend events and request counts after consent was withdrawn', async () => {
    const { settings, friendsLoaded, friendsPage, incomingCount, handler } = await consented();
    const { Events } = await import('@wailsio/runtime');
    const count = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:requests')?.[1] as (event: { data: unknown }) => void;
    settings.set({ accountSync: false } as never);
    handler({ data: page(3, 1) });
    count({ data: { incoming: 4 } });
    expect([get(friendsLoaded), get(friendsPage).friends.length, get(incomingCount)]).toEqual([false, 0, 0]);
  });

  it('stops between Refresh and Friends if consent has gone, even after it returns', async () => {
    const { reloadFriends, service, settings } = await consented();
    const answer = deferred<void>();
    vi.mocked(service.refresh).mockReturnValueOnce(answer.promise);
    const reading = reloadFriends();
    settings.set({ accountSync: false } as never);
    settings.set({ accountSync: true } as never);
    answer.resolve();

    await reading;
    expect(service.friends).not.toHaveBeenCalled();
  });

  it('S3 ответ, запрошенный до снятия согласия, отбрасывается', async () => {
    const { friendsLoaded, friendsPage, reloadFriends, service, settings } = await consented();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(service.friends).mockReturnValueOnce(answer.promise as never);
    const reading = reloadFriends();
    await flush();

    settings.set({ accountSync: false } as never);
    answer.resolve(page(4, 0));
    await reading;

    expect([get(friendsLoaded), get(friendsPage).friends.length]).toEqual([false, 0]);
  });

  it('ответ на чтение после согласия, запрошенный до его снятия, отбрасывается (loadFriends)', async () => {
    const { friendsLoaded, friendsPage, loadFriends, service, settings } = await consented();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(service.friends).mockReturnValueOnce(answer.promise as never);
    const reading = loadFriends();

    settings.set({ accountSync: false } as never);
    answer.resolve(page(4, 0));
    await reading;

    expect([get(friendsLoaded), get(friendsPage).friends.length]).toEqual([false, 0]);
  });

  it('согласие, данное снова, читает список заново: прежний ответ ему не мешает', async () => {
    const { friendsLoaded, friendsPage, reloadFriends, service, settings } = await consented();
    vi.mocked(service.friends).mockResolvedValueOnce(page(4, 0) as never).mockResolvedValueOnce(page(2, 0) as never);
    await reloadFriends();
    settings.set({ accountSync: false } as never);

    settings.set({ accountSync: true } as never);

    expect(await reloadFriends()).toBe(true);
    expect([get(friendsLoaded), get(friendsPage).friends.length]).toEqual([true, 2]);
  });
});

describe('incomingPeak', () => {
  it('уменьшение числа заявок не двигает отметку', async () => {
    const { friendsPage, incomingPeak } = await load();
    friendsPage.set(page(0, 3));
    expect(get(incomingPeak)).toBe(3);

    friendsPage.set(page(0, 2));

    expect(get(incomingPeak)).toBe(3);
  });

  it('рост выше отметки её поднимает', async () => {
    const { friendsPage, incomingPeak } = await load();
    friendsPage.set(page(0, 2));
    expect(get(incomingPeak)).toBe(2);

    friendsPage.set(page(0, 4));

    expect(get(incomingPeak)).toBe(4);
  });

  it('пустой список заявок обнуляет отметку', async () => {
    const { friendsPage, incomingPeak } = await load();
    friendsPage.set(page(0, 3));
    expect(get(incomingPeak)).toBe(3);

    friendsPage.set(page(0, 0));

    expect(get(incomingPeak)).toBe(0);
  });
});

describe('the first read of the friends', () => {
  async function signedIn() {
    const store = await load();
    const service = await import('../services/social');
    const { toast } = await import('./toasts');
    const { Events } = await import('@wailsio/runtime');
    vi.mocked(service.friends).mockReset();
    vi.mocked(service.refresh).mockReset();
    return { ...store, service, toast, Events };
  }

  it('a failure before any page is kept as the state, not said in a toast', async () => {
    const { friendsLoaded, friendsLoadError, reloadFriends, service, toast } = await signedIn();
    const failure = new Error('timeout');
    vi.mocked(service.refresh).mockRejectedValueOnce(failure);

    expect(await reloadFriends()).toBe(false);

    expect([get(friendsLoaded), get(friendsLoadError)]).toEqual([false, failure]);
    expect(toast).not.toHaveBeenCalled();
  });

  it('a page that arrives is the read: the lists, no failure', async () => {
    const { friendsLoaded, friendsLoadError, friendsPage, reloadFriends, service } = await signedIn();
    vi.mocked(service.refresh).mockRejectedValueOnce(new Error('timeout'));
    await reloadFriends();
    vi.mocked(service.friends).mockResolvedValueOnce(page(2, 0));

    expect(await reloadFriends()).toBe(true);

    expect([get(friendsLoaded), get(friendsLoadError), get(friendsPage).friends.length]).toEqual([true, null, 2]);
  });

  it('a page Go sends on its own is a read too', async () => {
    const { friendsLoaded, Events } = await signedIn();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1];

    handler?.({ data: page(1, 0) } as never);

    expect(get(friendsLoaded)).toBe(true);
  });

  it('a failure after a page keeps the lists and is said once', async () => {
    const { friendsLoadError, friendsPage, reloadFriends, service, toast } = await signedIn();
    vi.mocked(service.friends).mockResolvedValueOnce(page(2, 0));
    await reloadFriends();
    vi.mocked(service.refresh).mockRejectedValueOnce(new Error('timeout'));

    expect(await reloadFriends()).toBe(false);

    expect([get(friendsPage).friends.length, get(friendsLoadError)]).toEqual([2, null]);
    expect(vi.mocked(toast).mock.calls).toEqual([[msg('social.friendsRefreshFailed'), 'danger']]);
  });

  it('an answer that comes after the account changed is dropped', async () => {
    const { authState, friendsLoaded, friendsPage, reloadFriends, service } = await signedIn();
    let answer!: (value: ReturnType<typeof page>) => void;
    vi.mocked(service.friends).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    const reading = reloadFriends();

    authState.set('unauthenticated');
    answer(page(2, 0));
    await reading;

    expect([get(friendsLoaded), get(friendsPage).friends.length]).toEqual([false, 0]);
  });

  it('reads asked while one runs make one more read after it, which all of them wait for', async () => {
    const { friendsPage, reloadFriends, service } = await signedIn();
    let first!: () => void;
    vi.mocked(service.refresh).mockReturnValueOnce(new Promise<void>((resolve) => (first = resolve)));
    vi.mocked(service.friends).mockResolvedValueOnce(page(1, 0)).mockResolvedValueOnce(page(3, 0));

    const running = reloadFriends();
    const asked = [reloadFriends(), reloadFriends(), reloadFriends()];
    await Promise.resolve();
    expect(service.refresh).toHaveBeenCalledTimes(1);

    first();
    expect(await running).toBe(true);
    expect(await Promise.all(asked)).toEqual([true, true, true]);

    expect([vi.mocked(service.refresh).mock.calls.length, vi.mocked(service.friends).mock.calls.length]).toEqual([2, 2]);
    expect(get(friendsPage).friends.length).toBe(3);
  });

  it('a read of an ended session does not hold the next session’s', async () => {
    const { authState, friendsLoaded, reloadFriends, service } = await signedIn();
    vi.mocked(service.refresh).mockReturnValueOnce(new Promise<void>(() => {}));
    void reloadFriends();

    authState.set('unauthenticated');
    authState.set('authenticated');
    vi.mocked(service.friends).mockResolvedValueOnce(page(2, 0));

    expect(await reloadFriends()).toBe(true);
    expect(get(friendsLoaded)).toBe(true);
  });

  it('a page Go sent while the read waited for Friends() is not replaced by the older answer', async () => {
    const { friendsPage, reloadFriends, service, Events } = await signedIn();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    let answer!: (value: ReturnType<typeof page>) => void;
    vi.mocked(service.friends).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)) as never);
    const reading = reloadFriends();
    await vi.waitFor(() => expect(service.friends).toHaveBeenCalled());

    handler({ data: page(3, 0) });
    answer(page(2, 0));

    expect(await reading).toBe(true);
    expect(get(friendsPage).friends.length).toBe(3);
  });

  it('a page Go sent before the read asked for Friends() does not stop its answer', async () => {
    const { friendsPage, reloadFriends, service, Events } = await signedIn();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    let refreshed!: () => void;
    vi.mocked(service.refresh).mockReturnValueOnce(new Promise<void>((resolve) => (refreshed = resolve)));
    vi.mocked(service.friends).mockResolvedValueOnce(page(4, 0));
    const reading = reloadFriends();

    handler({ data: page(3, 0) });
    refreshed();

    expect(await reading).toBe(true);
    expect(get(friendsPage).friends.length).toBe(4);
  });

  it('a failure of A’s first read is not B’s: the next session starts without it', async () => {
    const { authState, friendsLoaded, friendsLoadError, reloadFriends, service } = await signedIn();
    vi.mocked(service.refresh).mockRejectedValueOnce(new Error('timeout'));
    await reloadFriends();

    authState.set('unauthenticated');
    authState.set('authenticated');

    expect([get(friendsLoaded), get(friendsLoadError)]).toEqual([false, null]);
  });

  it('a session that ends forgets the read and its failure', async () => {
    const { authState, friendsLoaded, friendsLoadError, reloadFriends, service } = await signedIn();
    vi.mocked(service.friends).mockResolvedValueOnce(page(1, 0));
    await reloadFriends();

    authState.set('guest');

    expect([get(friendsLoaded), get(friendsLoadError)]).toEqual([false, null]);
  });
});

describe('the read after the sync consent (loadFriends)', () => {
  async function signedIn() {
    const store = await load();
    const service = await import('../services/social');
    const { toast } = await import('./toasts');
    vi.mocked(service.friends).mockReset();
    vi.mocked(toast).mockClear();
    return { ...store, service, toast };
  }

  it('that fails before any page is kept as the state and said once in a toast', async () => {
    const { friendsLoaded, friendsLoadError, loadFriends, service, toast } = await signedIn();
    const failure = new Error('timeout');
    vi.mocked(service.friends).mockRejectedValueOnce(failure);

    await loadFriends();

    expect([get(friendsLoaded), get(friendsLoadError)]).toEqual([false, failure]);
    expect(vi.mocked(toast).mock.calls).toEqual([[msg('state.socialLoadFriendsFailed'), 'danger']]);
  });

  it('that fails while a screen shows the state itself is kept for it, without a toast', async () => {
    const { friendsLoadError, loadFriends, service, showFriendsState, toast } = await signedIn();
    const failure = new Error('timeout');
    vi.mocked(service.friends).mockRejectedValueOnce(failure).mockRejectedValueOnce(failure);
    const release = showFriendsState();

    await loadFriends();
    expect(get(friendsLoadError)).toBe(failure);
    expect(toast).not.toHaveBeenCalled();

    release();
    await loadFriends();
    expect(vi.mocked(toast).mock.calls).toEqual([[msg('state.socialLoadFriendsFailed'), 'danger']]);
  });

  it('that fails after a page keeps the lists and says it once, whoever shows the state', async () => {
    const { friendsPage, friendsLoadError, loadFriends, service, showFriendsState, toast } = await signedIn();
    vi.mocked(service.friends).mockResolvedValueOnce(page(2, 0)).mockRejectedValueOnce(new Error('timeout'));
    await loadFriends();
    const release = showFriendsState();

    await loadFriends();
    release();

    expect([get(friendsPage).friends.length, get(friendsLoadError)]).toEqual([2, null]);
    expect(vi.mocked(toast).mock.calls).toEqual([[msg('state.socialLoadFriendsFailed'), 'danger']]);
  });

  it('is not said when the session is gone', async () => {
    const { AccountError } = await import('../services/account');
    const { friendsLoadError, loadFriends, service, toast } = await signedIn();
    vi.mocked(service.friends).mockRejectedValueOnce(new AccountError('unauthenticated'));

    await loadFriends();

    expect(get(friendsLoadError)).toBeInstanceOf(AccountError);
    expect(toast).not.toHaveBeenCalled();
  });

  it('R3 gives way to a page Go sent while it waited: the older answer is dropped', async () => {
    const { Events } = await import('@wailsio/runtime');
    const { friendsPage, loadFriends, service } = await signedIn();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(service.friends).mockReturnValueOnce(answer.promise as never);
    const reading = loadFriends();

    handler({ data: page(3, 0) });
    answer.resolve(page(2, 0));
    await reading;

    expect(get(friendsPage).friends.length).toBe(3);
  });
});

describe('the follow-up read (reads asked while one runs)', () => {
  async function signedIn() {
    const store = await load();
    const service = await import('../services/social');
    vi.mocked(service.friends).mockReset();
    vi.mocked(service.refresh).mockReset();
    return { ...store, service };
  }

  it('R7 asks made while the follow-up runs make one more read after it: two waves, three reads', async () => {
    const { reloadFriends, service } = await signedIn();
    const first = deferred<void>();
    const second = deferred<void>();
    vi.mocked(service.refresh).mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise).mockResolvedValue(undefined);

    const running = reloadFriends();
    const firstWave = [reloadFriends(), reloadFriends()];
    first.resolve();
    await running;
    await vi.waitFor(() => expect(service.refresh).toHaveBeenCalledTimes(2));
    const secondWave = [reloadFriends(), reloadFriends()];
    second.resolve();

    expect(await Promise.all([...firstWave, ...secondWave])).toEqual([true, true, true, true]);
    expect(service.refresh).toHaveBeenCalledTimes(3);
  });

  it('R7 an action answered while the follow-up runs gets a read that started after it', async () => {
    const { friendsPage, reloadFriends, service } = await signedIn();
    const first = deferred<void>();
    const followUp = deferred<void>();
    vi.mocked(service.refresh).mockReturnValueOnce(first.promise).mockReturnValueOnce(followUp.promise).mockResolvedValue(undefined);
    vi.mocked(service.friends)
      .mockResolvedValueOnce(page(1, 0) as never)
      .mockResolvedValueOnce(page(1, 0) as never)
      .mockResolvedValueOnce(page(2, 0) as never);

    const running = reloadFriends();
    void reloadFriends();
    first.resolve();
    await running;
    await vi.waitFor(() => expect(service.refresh).toHaveBeenCalledTimes(2));
    const afterAction = reloadFriends();
    followUp.resolve();

    expect(await afterAction).toBe(true);
    expect(service.refresh).toHaveBeenCalledTimes(3);
    expect(get(friendsPage).friends.length).toBe(2);
  });

  it('a follow-up of an ended session is not the next one’s: B’s read after an action reads', async () => {
    const { authState, reloadFriends, service } = await signedIn();
    const first = deferred<void>();
    vi.mocked(service.refresh).mockReturnValueOnce(first.promise).mockResolvedValue(undefined);
    vi.mocked(service.friends).mockResolvedValue(page(2, 0) as never);
    void reloadFriends();
    void reloadFriends();

    authState.set('unauthenticated');
    authState.set('authenticated');
    void reloadFriends();
    const afterAction = reloadFriends();
    first.resolve();

    expect(await afterAction).toBe(true);
    expect(service.refresh).toHaveBeenCalledTimes(3);
  });
});

describe('the read of a start (the stored session checked behind the splash)', () => {
  /** A launcher that starts: the store is started while the stored session is checked. */
  async function starting() {
    vi.resetModules();
    const service = await import('../services/social');
    const { toast } = await import('./toasts');
    const { Events } = await import('@wailsio/runtime');
    vi.mocked(service.friends).mockReset();
    vi.mocked(service.refresh).mockReset();
    const social = await import('./social');
    const { authState } = await import('./user');
    const handler = () =>
      vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    return { ...social, authState, service, toast, handler };
  }

  const held = (store: Awaited<ReturnType<typeof starting>>) => ({
    friends: get(store.friendsPage).friends.length,
    incoming: get(store.incomingCount),
    loaded: get(store.friendsLoaded),
    error: get(store.friendsLoadError),
  });
  const asked = (service: Awaited<ReturnType<typeof starting>>['service']) =>
    [service.kick, service.refresh, service.friends].map((call) => vi.mocked(call).mock.calls.length);

  it('detaches an old window even with a pending first read for the same account', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends)
      .mockReturnValueOnce(answer.promise as never)
      .mockResolvedValueOnce(page(2, 0) as never);
    store.authState.set('authenticated');
    const owner = new AbortController();
    const first = store.initSocial(owner.signal);
    await flush();
    const { Events } = await import('@wailsio/runtime');
    const on = vi.mocked(Events.On).mock;
    const off = on.results[on.calls.findIndex(([name]) => name === 'social:friends')].value;
    owner.abort();
    expect(off).toHaveBeenCalledOnce();
    const close = await store.initSocial();
    answer.resolve(page(7, 1));
    (await first)();
    expect(held(store)).toMatchObject({ friends: 2, incoming: 0, loaded: true });
    close();
    const prior = asked(store.service);
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    await flush();
    expect(asked(store.service)).toEqual(prior);
  });

  it.each(['bootstrapping', 'authenticated'] as const)('skips reads and kicks on a %s start without consent', async (state) => {
    const store = await starting();
    const { settings } = await import('./settings');
    settings.set({ accountSync: false } as never);
    store.authState.set(state);
    vi.mocked(store.service.friends).mockResolvedValue(page(3, 1) as never);
    await store.initSocial();
    store.authState.set('authenticated');
    await store.loadFriends();
    await store.reloadFriends();
    expect(asked(store.service)).toEqual([0, 0, 0]);
    expect(held(store)).toEqual({ friends: 0, incoming: 0, loaded: false, error: null });
  });

  it('does not infer consent when settings could not load', async () => {
    const store = await starting();
    const { settings } = await import('./settings');
    settings.set(null);
    await store.initSocial();
    store.authState.set('authenticated');
    expect(get(store.needsSocialConsent)).toBe(true);
    expect(asked(store.service)).toEqual([0, 0, 0]);
  });

  // Go answers Friends() without an account with "social: not authenticated", an error outside the
  // account contract that the service logs as one.
  it('is not asked while the stored session is checked, and goes once it is confirmed', async () => {
    const store = await starting();
    vi.mocked(store.service.friends).mockResolvedValue(page(1, 0) as never);

    await store.initSocial();
    const checking = asked(store.service);
    store.authState.set('authenticated');
    await flush();

    expect({ checking, confirmed: asked(store.service) }).toEqual({ checking: [0, 0, 0], confirmed: [1, 0, 1] });
  });

  it('a store started after the start ended as a guest asks Go nothing of the friends', async () => {
    const store = await starting();
    store.authState.set('guest');

    await store.initSocial();
    await flush();

    expect(asked(store.service)).toEqual([0, 0, 0]);
  });

  it('S5 a signed-in start has the page from one Friends() once confirmed: one kick, no refresh', async () => {
    const store = await starting();
    vi.mocked(store.service.friends).mockResolvedValue(page(3, 1) as never);

    await store.initSocial();
    store.authState.set('authenticated');
    await flush();

    expect(held(store)).toEqual({ friends: 3, incoming: 1, loaded: true, error: null });
    expect(asked(store.service)).toEqual([1, 0, 1]);
    expect(store.toast).not.toHaveBeenCalled();
  });

  it('an answer that comes after the stored session was confirmed is the page of that account', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    await flush();
    const kicksBefore = asked(store.service)[0];
    answer.resolve(page(2, 1));
    await started;
    await flush();

    expect(held(store)).toEqual({ friends: 2, incoming: 1, loaded: true, error: null });
    expect([kicksBefore, asked(store.service)[0]]).toEqual([0, 1]);
  });

  // Go's Kick empties the page it holds, and a Friends() still running then answers that empty page.
  it('has the kick sent only once its answer is in, so the page it brings stays', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    await flush();
    const kicksBefore = asked(store.service)[0];
    answer.resolve(page(2, 0));
    await started;
    await flush();

    expect({ kicksBefore, kicks: asked(store.service)[0], friends: held(store).friends }).toEqual({
      kicksBefore: 0,
      kicks: 1,
      friends: 2,
    });
  });

  it('that fails once signed in still has the kick sent, once', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    await flush();
    const kicksBefore = asked(store.service)[0];
    answer.reject(new Error('timeout'));
    await started;
    await flush();

    expect([kicksBefore, asked(store.service)[0]]).toEqual([0, 1]);
    expect(store.toast).not.toHaveBeenCalled();
  });

  it('whose session a sign-out ended sends no kick after its answer: the next sign-in’s kick is the only one', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    await flush();
    const kicksBefore = asked(store.service)[0];
    answer.resolve(page(2, 0));
    await started;
    await flush();

    expect([kicksBefore, asked(store.service)[0]]).toEqual([1, 1]);
  });

  it('that fails once signed in is the state only, never a toast', async () => {
    const store = await starting();
    const failure = new Error('timeout');
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    answer.reject(failure);
    await started;

    expect(held(store)).toEqual({ friends: 0, incoming: 0, loaded: false, error: failure });
    expect(store.toast).not.toHaveBeenCalled();
  });

  it('gives way to a newer page Go sent while it ran', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    store.handler()({ data: page(1, 0) });
    answer.resolve(page(4, 2));
    await started;

    expect(held(store)).toEqual({ friends: 1, incoming: 0, loaded: true, error: null });
  });

  it('drops a page Go sent while the session was checked; the read after the confirmation brings the page Go holds', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    await store.initSocial();
    store.handler()({ data: page(5, 2) });
    const checking = held(store);
    store.authState.set('authenticated');
    answer.resolve(page(3, 1));
    await flush();

    expect({ checking, kicks: asked(store.service)[0], confirmed: held(store) }).toEqual({
      checking: { friends: 0, incoming: 0, loaded: false, error: null },
      kicks: 1,
      confirmed: { friends: 3, incoming: 1, loaded: true, error: null },
    });
  });

  it('is the Friends screen’s read when the screen arrives while it runs: no second read', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    const arrival = store.readFriendsOnArrival();
    answer.resolve(page(2, 0));

    expect(await arrival).toBe(true);
    await started;
    expect(asked(store.service)).toEqual([1, 0, 1]);
    expect(held(store).friends).toBe(2);
  });

  it('that failed is the screen’s notice already: the screen arriving meanwhile reads nothing more', async () => {
    const store = await starting();
    const failure = new Error('timeout');
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    const arrival = store.readFriendsOnArrival();
    answer.reject(failure);

    expect(await arrival).toBe(false);
    await started;
    await flush();
    expect(asked(store.service)).toEqual([1, 0, 1]);
    expect(held(store)).toEqual({ friends: 0, incoming: 0, loaded: false, error: failure });
  });

  it('is not the read of a screen that arrives after it answered: that one reads as on any arrival', async () => {
    const store = await starting();
    vi.mocked(store.service.friends).mockResolvedValueOnce(page(2, 0) as never).mockResolvedValueOnce(page(3, 0) as never);

    await store.initSocial();
    store.authState.set('authenticated');
    await flush();

    expect(await store.readFriendsOnArrival()).toBe(true);
    expect(asked(store.service)).toEqual([1, 1, 2]);
    expect(held(store).friends).toBe(3);
  });

  it('does not stand for a read asked after an action: that one waits for a read that starts after it', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never).mockResolvedValueOnce(page(5, 0) as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    const afterAction = store.reloadFriends();
    answer.resolve(page(2, 0));

    expect(await afterAction).toBe(true);
    await started;
    expect(asked(store.service)).toEqual([1, 1, 2]);
    expect(held(store).friends).toBe(5);
  });

  it('runs before a read asked after an action, so the start’s older answer never lands over that read', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    const afterActionAnswer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never).mockReturnValueOnce(afterActionAnswer.promise as never);
    vi.mocked(store.service.refresh).mockResolvedValue(undefined);

    const started = store.initSocial();
    store.authState.set('authenticated');
    const afterAction = store.reloadFriends();
    await flush();
    afterActionAnswer.resolve(page(5, 0));
    await flush();
    answer.resolve(page(2, 0));
    await started;

    expect(await afterAction).toBe(true);
    expect(held(store).friends).toBe(5);
  });

  it('whose session ended is not the read of the screen arriving in the next one: that screen reads', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never).mockResolvedValueOnce(page(2, 0) as never);
    vi.mocked(store.service.refresh).mockResolvedValue(undefined);

    const started = store.initSocial();
    store.authState.set('authenticated');
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    const arrival = store.readFriendsOnArrival();
    answer.resolve(page(9, 9));

    expect(await arrival).toBe(true);
    await started;
    expect(held(store)).toEqual({ friends: 2, incoming: 0, loaded: true, error: null });
  });

  it('that fails after another account signed in is not that account’s failure', async () => {
    const store = await starting();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);

    const started = store.initSocial();
    store.authState.set('authenticated');
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    answer.reject(new Error('timeout'));
    await started;

    expect(held(store)).toEqual({ friends: 0, incoming: 0, loaded: false, error: null });
  });
});

describe('the account boundary: what each change of the sign-in state does to the friends', () => {
  // Offline starts the user store's reconnect loop: a window to listen on, and its timer held.
  beforeEach(() => {
    vi.stubGlobal('window', new EventTarget());
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  });
  afterEach(() => {
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  async function signedIn() {
    const store = await load();
    const service = await import('../services/social');
    const { Events } = await import('@wailsio/runtime');
    vi.mocked(service.friends).mockReset();
    vi.mocked(service.refresh).mockReset();
    const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;
    return { ...store, service, handler };
  }

  type Store = Pick<Awaited<ReturnType<typeof signedIn>>, 'friendsPage' | 'incomingCount' | 'friendsLoaded'>;
  const held = (store: Store) => ({
    friends: get(store.friendsPage).friends.length,
    incoming: get(store.incomingCount),
    loaded: get(store.friendsLoaded),
  });
  const nothing = { friends: 0, incoming: 0, loaded: false };

  it('S6 a page of account A that Go sends after the sign-out is not shown to B', async () => {
    const store = await signedIn();
    store.handler({ data: page(2, 0) });
    store.authState.set('unauthenticated');
    store.handler({ data: page(5, 2) });

    store.authState.set('authenticated');

    expect(held(store)).toEqual(nothing);
  });

  it('S7 an answer of A that lands after B’s first page is dropped', async () => {
    const store = await signedIn();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);
    const reading = store.reloadFriends();
    await flush();
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    store.handler({ data: page(1, 0) });
    answer.resolve(page(4, 0));
    await reading;

    expect(get(store.friendsPage).friends.length).toBe(1);
  });

  it.each(['unauthenticated', 'guest', 'unavailable', 'offline', 'bootstrapping'] as const)(
    'a page Go sends while %s is dropped',
    async (state) => {
      const store = await signedIn();
      store.authState.set(state);

      store.handler({ data: page(3, 1) });

      expect(held(store)).toEqual(nothing);
    },
  );

  it('a request count Go sends after the sign-out is not B’s badge', async () => {
    const store = await signedIn();
    const { Events } = await import('@wailsio/runtime');
    const requests = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:requests')?.[1] as (event: { data: unknown }) => void;
    store.authState.set('unauthenticated');
    requests({ data: { incoming: 3 } });

    store.authState.set('authenticated');
    expect(get(store.incomingCount)).toBe(0);

    requests({ data: { incoming: 2 } });
    expect(get(store.incomingCount)).toBe(2);
  });

  it('a request count of A that Go sends after A went guest is not the guest’s badge or notification', async () => {
    const store = await signedIn();
    const { Events } = await import('@wailsio/runtime');
    const { friendRequestNotification } = await import('../social/view');
    const requests = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:requests')?.[1] as (event: { data: unknown }) => void;
    store.handler({ data: page(1, 2) });
    store.authState.set('unauthenticated');
    store.authState.set('guest');

    requests({ data: { incoming: 2 } });

    const count = get(store.incomingCount);
    expect({ count, notification: friendRequestNotification(count, get(store.incomingPeak)) }).toEqual({
      count: 0,
      notification: null,
    });
  });

  it('a request count Go sends while signed out is dropped at once, not kept until the next sign-in', async () => {
    const store = await signedIn();
    const { Events } = await import('@wailsio/runtime');
    const requests = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:requests')?.[1] as (event: { data: unknown }) => void;
    store.authState.set('unauthenticated');

    requests({ data: { incoming: 3 } });
    const during = get(store.incomingCount);
    store.authState.set('authenticated');

    expect({ during, after: get(store.incomingCount) }).toEqual({ during: 0, after: 0 });
  });

  it.each([
    ['authenticated', 'unauthenticated'],
    ['authenticated', 'guest'],
    ['unauthenticated', 'authenticated'],
    ['unauthenticated', 'guest'],
    ['guest', 'unauthenticated'],
    ['offline', 'authenticated'],
    ['offline', 'unauthenticated'],
    ['unavailable', 'bootstrapping'],
    ['unauthenticated', 'bootstrapping'],
  ] as const)('%s → %s clears the page and drops a read of the session that ended', async (from, to) => {
    const store = await signedIn();
    if (from !== 'authenticated') store.authState.set(from);
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);
    const reading = store.reloadFriends();
    await flush();
    store.friendsPage.set(page(2, 1));
    store.friendsLoaded.set(true);

    store.authState.set(to);
    expect(held(store)).toEqual(nothing);

    answer.resolve(page(4, 0));
    await reading;
    expect(held(store)).toEqual(nothing);
  });

  async function started() {
    vi.resetModules();
    const service = await import('../services/social');
    vi.mocked(service.friends).mockReset();
    const social = await import('./social');
    const { authState } = await import('./user');
    return { ...social, service, authState };
  }

  // Go answers Friends() without an account with "social: not authenticated", an error outside the
  // account contract that the service logs as one.
  it.each(['unauthenticated', 'guest', 'unavailable', 'offline'] as const)(
    'a start that ends %s asks Go nothing of the friends and holds no page',
    async (to) => {
      const store = await started();
      vi.mocked(store.service.friends).mockRejectedValue(new Error('social: not authenticated'));
      await store.initSocial();

      store.authState.set(to);
      await flush();

      expect(vi.mocked(store.service.friends)).not.toHaveBeenCalled();
      expect(held(store)).toEqual(nothing);
    },
  );

  it('a start whose read still runs when it ends signed out drops its answer, for the next sign-in too', async () => {
    const store = await started();
    const answer = deferred<ReturnType<typeof page>>();
    vi.mocked(store.service.friends).mockReturnValueOnce(answer.promise as never);
    const starting = store.initSocial();

    store.authState.set('authenticated');
    store.authState.set('unauthenticated');
    store.authState.set('authenticated');
    answer.resolve(page(2, 1));
    await starting;

    expect(held(store)).toEqual(nothing);
  });
});
