import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import type { CurrentUser } from '../services/account';

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn(() => vi.fn()) },
  Call: { ByID: vi.fn() },
  CancellablePromise: class {},
}));
vi.mock('../services/backend', () => ({ inWails: true }));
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
vi.mock('../services/online', () => ({
  DEFAULT_PRESENCE: 'online',
  PRESENCE_STATUSES: ['online', 'away', 'busy', 'invisible'],
  toPresenceStatus: (value: string) => value,
  status: vi.fn(async () => 'online'),
  setStatus: vi.fn(async () => {}),
  kick: vi.fn(async () => {}),
}));

async function load() {
  vi.resetModules();
  const presence = await import('./presence');
  const { authState } = await import('./user');
  await presence.initPresence();
  authState.set('authenticated');
  return { ...presence, authState };
}

beforeEach(() => {
  vi.resetAllMocks();
});

describe('updatePresenceStatus', () => {
  it('показывает новый статус, не дожидаясь бэкенда', async () => {
    const { presenceStatus, updatePresenceStatus } = await load();
    const { setStatus } = await import('../services/online');
    let finish: () => void = () => {};
    vi.mocked(setStatus).mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve;
        }),
    );

    const pending = updatePresenceStatus('busy');
    expect(get(presenceStatus)).toBe('busy');

    finish();
    await pending;

    expect(get(presenceStatus)).toBe('busy');
    expect(setStatus).toHaveBeenCalledWith('busy');
  });

  it('возвращает прежний статус, когда бэкенд отказал', async () => {
    const { presenceStatus, updatePresenceStatus } = await load();
    const { setStatus } = await import('../services/online');
    vi.mocked(setStatus).mockRejectedValueOnce(new Error('нет связи'));

    await expect(updatePresenceStatus('away')).rejects.toThrow('нет связи');

    expect(get(presenceStatus)).toBe('online');
  });

  it('не ходит на бэкенд за тем же статусом', async () => {
    const { updatePresenceStatus } = await load();
    const { setStatus } = await import('../services/online');

    await updatePresenceStatus('online');

    expect(setStatus).not.toHaveBeenCalled();
  });
});

async function emitPresence(data: { status: string; chosen: string; auto: boolean }) {
  const { Events } = await import('@wailsio/runtime');
  const handler = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'presence:status')?.[1];
  if (!handler) throw new Error('нет подписки на presence:status');
  handler({ data } as never);
}

describe('автоматический «Отошёл»', () => {
  it('keeps a newer away event when the first status arrives late', async () => {
    vi.resetModules();
    const store = await import('./presence');
    const service = await import('../services/online');
    let answer!: (status: 'online') => void;
    vi.mocked(service.status).mockReturnValueOnce(new Promise((resolve) => {
      answer = resolve;
    }));
    const pending = store.initPresence();
    await emitPresence({ status: 'away', chosen: 'busy', auto: true });
    answer('online');
    const dispose = await pending;
    expect(get(store.shownPresence)).toBe('away');
    expect(get(store.presenceStatus)).toBe('busy');
    dispose();
  });

  it('does not kick an old session after unmount and can start again', async () => {
    vi.resetModules();
    const store = await import('./presence');
    const { authState } = await import('./user');
    const { kick } = await import('../services/online');
    const owner = new AbortController();
    const old = store.initPresence(owner.signal);
    owner.abort();
    authState.set('authenticated');
    expect(kick).not.toHaveBeenCalled();
    const stop = await store.initPresence();
    (await old)();
    expect(kick).toHaveBeenCalledOnce();
    stop();
    authState.set('unauthenticated');
    authState.set('authenticated');
    expect(kick).toHaveBeenCalledOnce();
  });

  it('показывает «Отошёл», не меняя выбранный статус', async () => {
    const { presenceStatus, shownPresence, autoAway } = await load();

    await emitPresence({ status: 'away', chosen: 'online', auto: true });

    expect(get(shownPresence)).toBe('away');
    expect(get(presenceStatus)).toBe('online');
    expect(get(autoAway)).toBe(true);
  });

  it('возвращает «В сети», когда пользователь вернулся', async () => {
    const { shownPresence, autoAway } = await load();

    await emitPresence({ status: 'away', chosen: 'online', auto: true });
    await emitPresence({ status: 'online', chosen: 'online', auto: false });

    expect(get(shownPresence)).toBe('online');
    expect(get(autoAway)).toBe(false);
  });

  it('снимается выбором того же статуса вручную', async () => {
    const { shownPresence, autoAway, updatePresenceStatus } = await load();
    const { setStatus } = await import('../services/online');
    vi.mocked(setStatus).mockImplementation(async () => {});

    await emitPresence({ status: 'away', chosen: 'online', auto: true });
    await updatePresenceStatus('online');

    expect(setStatus).toHaveBeenCalledWith('online');
    expect(get(shownPresence)).toBe('online');
    expect(get(autoAway)).toBe(false);
  });
});

describe('вход в аккаунт', () => {
  it('просит бэкенд отправить присутствие заново', async () => {
    const { authState } = await load();
    const { kick } = await import('../services/online');
    authState.set('unauthenticated');
    vi.mocked(kick).mockClear();

    authState.set('authenticated');

    expect(kick).toHaveBeenCalledTimes(1);
  });
});

describe('presence across sessions', () => {
  it('loads the new profile status and ignores a failed update from the previous login', async () => {
    const store = await load();
    const { currentUser } = await import('./user');
    const service = await import('../services/online');
    let fail!: (error: Error) => void;
    vi.mocked(service.setStatus).mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }));
    const old = store.updatePresenceStatus('busy').catch(() => {});
    vi.mocked(service.status).mockResolvedValueOnce('invisible');
    currentUser.set({ id: 'new' } as CurrentUser);
    await Promise.resolve();
    fail(new Error('old login expired'));
    await old;
    expect(get(store.presenceStatus)).toBe('invisible');
    expect(get(store.shownPresence)).toBe('invisible');
    expect(get(store.autoAway)).toBe(false);
  });

  it('keeps a newer successful choice if an earlier save fails late', async () => {
    const store = await load();
    const service = await import('../services/online');
    let fail!: (error: Error) => void;
    vi.mocked(service.setStatus).mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }));
    const old = store.updatePresenceStatus('busy').catch(() => {});
    await store.updatePresenceStatus('invisible');
    fail(new Error('old choice failed'));
    await old;
    expect(get(store.shownPresence)).toBe('invisible');
  });
});

it.each([false, true])('restores the confirmed status if both choices fail (last fails first: %s)', async (reverse) => {
  const store = await load();
  const { setStatus } = await import('../services/online');
  const failures: Array<() => void> = [];
  vi.mocked(setStatus).mockImplementation(() => new Promise((_, reject) => {
    failures.push(() => reject(new Error('save refused')));
  }));
  const saves = [store.updatePresenceStatus('busy'), store.updatePresenceStatus('invisible')];
  const settled = Promise.allSettled(saves);
  for (const index of reverse ? [1, 0] : [0, 1]) {
    failures[index]();
    await saves[index].catch(() => {});
  }
  await settled;
  expect(get(store.presenceStatus)).toBe('online');
  expect(get(store.shownPresence)).toBe('online');
});
