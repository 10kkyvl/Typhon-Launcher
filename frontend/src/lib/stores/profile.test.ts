import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';
import type { ProfileSnapshot } from '../services/profile';
import type { CurrentUser } from '../services/account';

const handlers: Record<string, () => void> = {};

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: () => void) => {
      handlers[name] = cb;
      return vi.fn(() => {
        if (handlers[name] === cb) delete handlers[name];
      });
    }),
  },
}));

vi.mock('../services/backend', () => ({ inWails: true }));

const fetchSnapshot = vi.fn();

vi.mock('../services/profile', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  getProfileSnapshot: fetchSnapshot,
}));

function snapshot(marker: string): ProfileSnapshot {
  return { marker } as unknown as ProfileSnapshot;
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

function user(showcase: string[]): CurrentUser {
  return { id: 'u1', profile: { showcase } } as unknown as CurrentUser;
}

async function load() {
  vi.resetModules();
  for (const key of Object.keys(handlers)) delete handlers[key];
  const store = await import('./profile');
  const account = await import('./user');
  return { store, currentUser: account.currentUser };
}

beforeEach(() => {
  vi.clearAllMocks();
  // A failed test can leave answers queued; the next test starts with none.
  fetchSnapshot.mockReset();
  vi.spyOn(console, 'error').mockImplementation(() => {});
});

describe('profile snapshot', () => {
  it('keeps the newest answer when an older request finishes last', async () => {
    const { store } = await load();
    const slow = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(slow.promise).mockResolvedValueOnce(snapshot('new'));

    const first = store.refreshProfile();
    await store.refreshProfile();
    slow.resolve(snapshot('old'));
    await first;

    expect((get(store.profileSnapshot) as unknown as { marker: string }).marker).toBe('new');
  });

  it('ignores a failure of a request that was already superseded', async () => {
    const { store } = await load();
    const slow = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(slow.promise).mockResolvedValueOnce(snapshot('new'));

    const first = store.refreshProfile();
    await store.refreshProfile();
    slow.reject(new Error('late failure'));
    await first;

    expect((get(store.profileSnapshot) as unknown as { marker: string }).marker).toBe('new');
    expect(console.error).not.toHaveBeenCalled();
  });

  it('keeps what it had when a refresh fails', async () => {
    const { store } = await load();
    fetchSnapshot.mockResolvedValueOnce(snapshot('kept'));
    await store.refreshProfile();
    fetchSnapshot.mockRejectedValueOnce(new Error('offline'));

    await store.refreshProfile();

    expect((get(store.profileSnapshot) as unknown as { marker: string }).marker).toBe('kept');
  });
});

describe('what a refresh answers', () => {
  it('true when the read came, false when it failed', async () => {
    const { store } = await load();
    fetchSnapshot.mockResolvedValueOnce(snapshot('x')).mockRejectedValueOnce(new Error('offline'));

    expect(await store.refreshProfile()).toBe(true);
    expect(await store.refreshProfile()).toBe(false);
  });

  it('a read replaced by a newer one answers with the newer one\'s result, not its own', async () => {
    const { store } = await load();
    const older = deferred<ProfileSnapshot>();
    const newer = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(older.promise).mockReturnValueOnce(newer.promise);
    let answered: boolean | 'waiting' = 'waiting';

    const first = store.refreshProfile().then((ok) => (answered = ok));
    const second = store.refreshProfile();
    older.reject(new Error('late failure'));
    await Promise.resolve();
    await Promise.resolve();

    expect(answered).toBe('waiting');
    newer.resolve(snapshot('new'));
    expect(await first).toBe(true);
    expect(await second).toBe(true);
  });

  it('follows a chain of replacements to the newest read, which failed', async () => {
    const { store } = await load();
    const reads = [deferred<ProfileSnapshot>(), deferred<ProfileSnapshot>(), deferred<ProfileSnapshot>()];
    for (const read of reads) fetchSnapshot.mockReturnValueOnce(read.promise);

    const answers = reads.map(() => store.refreshProfile());
    reads[0].resolve(snapshot('first'));
    reads[1].resolve(snapshot('second'));
    reads[2].reject(new Error('offline'));

    expect(await Promise.all(answers)).toEqual([false, false, false]);
    expect(get(store.profileFailed)).toBe(true);
  });
});

describe('profile snapshot failures', () => {
  it('starts without a failure', async () => {
    const { store } = await load();

    expect(get(store.profileFailed)).toBe(false);
  });

  it('marks the failure and keeps the last good snapshot', async () => {
    const { store } = await load();
    fetchSnapshot.mockResolvedValueOnce(snapshot('kept'));
    await store.refreshProfile();
    fetchSnapshot.mockRejectedValueOnce(new Error('offline'));

    await store.refreshProfile();

    expect(get(store.profileFailed)).toBe(true);
    expect((get(store.profileSnapshot) as unknown as { marker: string }).marker).toBe('kept');
  });

  it('clears the failure once a refresh succeeds', async () => {
    const { store } = await load();
    fetchSnapshot.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(snapshot('fresh'));
    await store.refreshProfile();

    await store.refreshProfile();

    expect(get(store.profileFailed)).toBe(false);
  });

  it('does not mark a failure of a request that was already superseded', async () => {
    const { store } = await load();
    const slow = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(slow.promise).mockResolvedValueOnce(snapshot('new'));

    const first = store.refreshProfile();
    await store.refreshProfile();
    slow.reject(new Error('late failure'));
    await first;

    expect(get(store.profileFailed)).toBe(false);
  });
});

describe('profile refresh triggers', () => {
  it('does not show another account’s cached profile when the next read fails after navigation', async () => {
    const { store, currentUser } = await load();
    currentUser.set(user(['favorites']));
    fetchSnapshot.mockResolvedValueOnce(snapshot('first account'));
    const leave = store.initProfile();
    await Promise.resolve();
    leave();
    currentUser.set(null);
    currentUser.set({ ...user(['favorites']), id: 'u2' });
    fetchSnapshot.mockRejectedValueOnce(new Error('offline'));
    const close = store.initProfile();
    await Promise.resolve();
    expect(get(store.profileFailed)).toBe(true);
    expect(get(store.profileSnapshot)).toBe((await import('../services/profile')).EMPTY_SNAPSHOT);
    close();
  });

  it('drops late answers and refreshes even when the next account uses the same layout', async () => {
    const { store, currentUser } = await load();
    currentUser.set(user(['favorites']));
    const old = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(old.promise).mockResolvedValueOnce(snapshot('second account'));
    const close = store.initProfile();
    currentUser.set({ ...user(['favorites']), id: 'u2' });
    old.resolve(snapshot('first account'));
    await Promise.resolve();
    expect(get(store.profileSnapshot)).toEqual(snapshot('second account'));
    close();
  });

  it('shares listeners until the last page leaves and restarts on the next mount', async () => {
    const { store, currentUser } = await load();
    currentUser.set(user([]));
    fetchSnapshot.mockResolvedValue(snapshot('open'));
    const page = store.initProfile();
    const activity = store.initProfile();
    page();
    page();
    expect(Object.keys(handlers)).toHaveLength(4);
    handlers['game:started']();
    await Promise.resolve();
    const delayed = deferred<ProfileSnapshot>();
    fetchSnapshot.mockReturnValueOnce(delayed.promise);
    const last = store.refreshProfile();
    activity();
    expect(Object.keys(handlers)).toHaveLength(0);
    fetchSnapshot.mockClear();
    currentUser.set(user(['a']));
    expect(fetchSnapshot).not.toHaveBeenCalled();
    delayed.resolve(snapshot('stale'));
    await last;
    expect(get(store.profileSnapshot)).toEqual(snapshot('open'));
    const next = store.initProfile();
    expect(Object.keys(handlers)).toHaveLength(4);
    expect(fetchSnapshot).toHaveBeenCalledOnce();
    next();
  });

  it('reloads on library, session and play log events', async () => {
    const { store } = await load();
    fetchSnapshot.mockResolvedValue(snapshot('x'));
    store.initProfile();
    await Promise.resolve();
    fetchSnapshot.mockClear();

    for (const name of ['library:updated', 'game:started', 'game:stopped', 'playlog:recorded']) {
      handlers[name]();
    }

    expect(fetchSnapshot).toHaveBeenCalledTimes(4);
  });

  it('subscribes only once however often it is initialised', async () => {
    const { store } = await load();
    fetchSnapshot.mockResolvedValue(snapshot('x'));
    const runtime = await import('@wailsio/runtime');

    store.initProfile();
    store.initProfile();

    expect(vi.mocked(runtime.Events.On)).toHaveBeenCalledTimes(4);
  });

  it('reloads when the layout changes', async () => {
    const { store, currentUser } = await load();
    fetchSnapshot.mockResolvedValue(snapshot('x'));
    currentUser.set(user(['a']));
    store.initProfile();
    await Promise.resolve();
    fetchSnapshot.mockClear();

    currentUser.set({ id: 'u1', profile: { showcase: ['a'], layout: { version: 1, blocks: [] } } } as unknown as CurrentUser);

    expect(fetchSnapshot).toHaveBeenCalledTimes(1);
  });

  it('reloads when the showcase changes and not when something else about the user does', async () => {
    const { store, currentUser } = await load();
    fetchSnapshot.mockResolvedValue(snapshot('x'));
    currentUser.set(user(['a']));
    store.initProfile();
    await Promise.resolve();
    fetchSnapshot.mockClear();

    currentUser.set({ ...user(['a']), id: 'u1', displayName: 'Renamed' } as unknown as CurrentUser);
    expect(fetchSnapshot).not.toHaveBeenCalled();

    currentUser.set(user(['a', 'b']));
    expect(fetchSnapshot).toHaveBeenCalledTimes(1);
  });
});
