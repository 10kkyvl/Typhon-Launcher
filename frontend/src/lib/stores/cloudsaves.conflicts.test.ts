import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';
import type { CloudConflict, CloudEvent, CloudGameStatus, CloudStatus } from '../services/cloudsaves';
import type { LibraryGame } from '../services/library';
import type { CurrentUser } from '../services/account';

vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));
vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => vi.fn()) } }));

let load: () => Promise<CloudStatus> = async () => status();
let emit: (event: CloudEvent) => void = () => {};

vi.mock('../services/cloudsaves', () => ({
  cloudAllowLaunchOnce: vi.fn(async () => {}),
  loadCloudStatus: vi.fn(() => load()),
  onCloudEvent: vi.fn((handler: (event: CloudEvent) => void) => {
    emit = handler;
    return vi.fn();
  }),
}));

vi.mock('../services/library', () => ({
  getGames: vi.fn(async () => []),
  getRunningGames: vi.fn(async () => []),
}));

const account = (id: string) => ({ id, username: id, displayName: id }) as CurrentUser;

const copies = (local: string, remote: string): CloudConflict => ({
  localDigest: local,
  localUpdatedAt: '2026-11-10T10:00:00Z',
  localSize: 10,
  remoteDigest: remote,
  remoteUpdatedAt: '2026-11-11T10:00:00Z',
  remoteSize: 20,
  remoteDevice: 'DESK',
});

const inConflict = (conflict?: CloudConflict, gameId = 'g1'): CloudGameStatus => ({ gameId, state: 'conflict', code: '', message: '', at: '', syncedAt: '', conflict });
const synced = (gameId = 'g1'): CloudGameStatus => ({ gameId, state: 'synced', code: '', message: '', at: '', syncedAt: '' });

function status(...games: CloudGameStatus[]): CloudStatus {
  return { enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

async function init(first: CloudStatus) {
  vi.resetModules();
  load = async () => first;
  const store = await import('./cloudsaves');
  const library = await import('./library');
  const user = await import('./user');
  user.currentUser.set(account('a'));
  library.libraryGames.set([{ id: 'g1', title: 'Hades' } as LibraryGame, { id: 'g2', title: 'Celeste' } as LibraryGame]);
  store.initCloudSaves();
  await Promise.resolve();
  await Promise.resolve();
  return store;
}

// The choice applied in the dialog, as CloudConflictModal does it: the dialog goes, then the status loads.
async function resolveInDialog(store: Awaited<ReturnType<typeof init>>, gameId: string, after: CloudStatus) {
  store.openCloudConflict(gameId);
  const target = get(store.cloudConflictTarget);
  if (!target) throw new Error('the dialog did not open');
  store.finishCloudConflict(target);
  load = async () => after;
  return store.refreshCloudStatus();
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('the conflicts the player has not settled', () => {
  it('lists each game in conflict with its details, or none yet', async () => {
    const store = await init(status(inConflict(copies('a', 'b')), inConflict(undefined, 'g2')));

    const open = get(store.unsettledConflicts);
    expect([...open.keys()]).toEqual(['g1', 'g2']);
    expect(open.get('g1')?.remoteDevice).toBe('DESK');
    expect(open.get('g2')).toBeUndefined();
  });

  it('drops a conflict as soon as its choice is applied, before the status says so', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    store.openCloudConflict('g1');
    const target = get(store.cloudConflictTarget);
    if (!target) throw new Error('the dialog did not open');

    store.finishCloudConflict(target);

    expect(get(store.cloudStatus)?.games[0].state).toBe('conflict');
    expect(get(store.unsettledConflicts).has('g1')).toBe(false);
  });

  it('keeps a conflict played over once on this computer: it stays recorded', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const asked = store.askToResolveConflict('g1');
    const target = get(store.cloudConflictTarget);
    if (!asked || !target) throw new Error('the dialog did not open');

    await store.allowConflictLaunch(target);

    expect(await asked).toBe(true);
    expect(get(store.unsettledConflicts).has('g1')).toBe(true);
  });

  it('lists a new conflict of the game found by a later load', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    await resolveInDialog(store, 'g1', status(synced()));
    expect(get(store.unsettledConflicts).has('g1')).toBe(false);

    load = async () => status(inConflict(copies('c', 'd')));
    await store.refreshCloudStatus();

    expect(get(store.unsettledConflicts).get('g1')?.localDigest).toBe('c');
  });

  it('does not bring a settled conflict back from a load that started before the choice', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const stale = deferred<CloudStatus>();
    load = () => stale.promise;
    const loading = store.refreshCloudStatus();

    store.openCloudConflict('g1');
    const target = get(store.cloudConflictTarget);
    if (!target) throw new Error('the dialog did not open');
    store.finishCloudConflict(target);
    stale.resolve(status(inConflict(copies('a', 'b'))));
    await loading;

    expect(get(store.unsettledConflicts).has('g1')).toBe(false);
  });

  it('forgets the choice once the game leaves the conflict, so that a later conflict with the same copies counts', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    store.openCloudConflict('g1');
    const target = get(store.cloudConflictTarget);
    if (!target) throw new Error('the dialog did not open');
    store.finishCloudConflict(target);

    emit({ gameId: 'g1', status: 'synced', code: '', message: '', usedBytes: 0, quotaBytes: 0 });
    emit({ gameId: 'g1', status: 'conflict', code: '', message: '', usedBytes: 0, quotaBytes: 0 });

    expect(get(store.unsettledConflicts).has('g1')).toBe(true);
  });

  it('says while the status loads', async () => {
    const store = await init(status());
    const answer = deferred<CloudStatus>();
    load = () => answer.promise;

    const loading = store.refreshCloudStatus();
    expect(get(store.cloudStatusLoading)).toBe(true);
    answer.resolve(status());
    await loading;

    expect(get(store.cloudStatusLoading)).toBe(false);
  });

  it('keeps a newer sync and quota when a late status brings details for another game', async () => {
    const store = await init(status(inConflict()));
    const late = deferred<CloudStatus>();
    load = () => late.promise;
    const loading = store.refreshCloudStatus();
    emit({ gameId: 'g1', status: 'synced', code: '', message: '', usedBytes: 8, quotaBytes: 10 });
    late.resolve(status(inConflict(copies('a', 'b')), inConflict(copies('c', 'd'), 'g2')));
    await loading;

    expect([...get(store.conflictedGames)]).toEqual(['g2']);
    expect(get(store.cloudStatus)).toMatchObject({ usedBytes: 8, quotaBytes: 10 });
    expect(get(store.unsettledConflicts).get('g2')).toEqual(copies('c', 'd'));
  });
});

// A card or a row draws one game and marks its conflict: what it reads changes only when the games do.
// A conflict can be settled only with cloud saves on and the player signed in: Go keeps the session's
// entries past both (internal/cloudsaves Status), and the sidebar already says none then.
describe('a conflict while cloud saves cannot settle it', () => {
  it('is not listed while cloud saves are off', async () => {
    const store = await init({ ...status(inConflict(copies('a', 'b'))), enabled: false });

    expect([...get(store.unsettledConflicts).keys()]).toEqual([]);
    expect([...get(store.conflictedGames)]).toEqual([]);
  });

  it('is not listed while the player is not signed in to the cloud', async () => {
    const store = await init({ ...status(inConflict(copies('a', 'b'))), signedIn: false });

    expect([...get(store.unsettledConflicts).keys()]).toEqual([]);
    expect([...get(store.conflictedGames)]).toEqual([]);
  });

  it('comes back when cloud saves are on again and the status still lists it', async () => {
    const store = await init({ ...status(inConflict(copies('a', 'b'))), enabled: false });
    load = async () => status(inConflict(copies('a', 'b')));
    await store.refreshCloudStatus();

    expect([...get(store.conflictedGames)]).toEqual(['g1']);
  });
});

// One account's cloud status never reaches the next: cleared on the change, before the new first read.
describe('the cloud status across a change of account', () => {
  const event = (gameId: string, state: CloudGameStatus['state']): CloudEvent => ({ gameId, status: state, code: '', message: '', usedBytes: 0, quotaBytes: 0 });

  it('does not keep the next player waiting or show them a failure of the previous player', async () => {
    const store = await init(status());
    const user = await import('./user');
    const { toast } = await import('./toasts');
    const late = deferred<void>();
    load = async () => {
      await late.promise;
      throw new Error('typhon:cloud.network');
    };
    const asked = store.refreshCloudStatus();
    load = async () => status(inConflict());
    user.currentUser.set(account('b'));
    await vi.waitFor(() => expect(get(store.conflictedGames).has('g1')).toBe(true));
    const waiting = get(store.cloudStatusLoading);
    late.resolve();
    expect(await asked).toBe(false);
    expect.soft(waiting).toBe(false);
    expect(toast).not.toHaveBeenCalled();
    expect(get(store.cloudStatusLoading)).toBe(false);
  });

  it('keeps events received during the new player’s first load and drops the signed-out snapshot', async () => {
    const store = await init(status());
    const user = await import('./user');
    const signedOut = deferred<CloudStatus>();
    load = () => signedOut.promise;
    user.currentUser.set(null);
    const next = deferred<CloudStatus>();
    load = () => next.promise;
    user.currentUser.set(account('b'));
    emit({ ...event('g1', 'failed'), accountId: 'b', code: 'cloud.quota' });
    signedOut.resolve({ ...status(), signedIn: false });
    await signedOut.promise;
    expect.soft(get(store.cloudStatus)).toBeNull();
    next.resolve(status(synced()));
    await vi.waitFor(() => expect(get(store.cloudStatusLoading)).toBe(false));
    expect(get(store.cloudStatus)?.games[0]).toMatchObject({ state: 'failed', code: 'cloud.quota' });
  });

  it("shows nothing of the account that left before the next one's first status, and drops a load asked for before", async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const user = await import('./user');
    expect([...get(store.conflictedGames)]).toEqual(['g1']);
    const late = deferred<CloudStatus>();
    load = () => late.promise;
    const asked = store.refreshCloudStatus();
    const next = deferred<CloudStatus>();
    load = () => next.promise;

    user.currentUser.set(account('b'));

    expect(get(store.cloudStatus)).toBeNull();
    expect([...get(store.conflictedGames)]).toEqual([]);
    late.resolve(status(inConflict(copies('a', 'b'))));
    await asked;
    expect(get(store.cloudStatus)).toBeNull();

    next.resolve(status(inConflict(copies('c', 'd'), 'g2')));
    await vi.waitFor(() => expect([...get(store.conflictedGames)]).toEqual(['g2']));
  });

  it('closes the dialog of the account that left', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const user = await import('./user');
    store.openCloudConflict('g1');
    expect(get(store.cloudConflictTarget)?.gameId).toBe('g1');

    user.currentUser.set(account('b'));

    expect(get(store.cloudConflictTarget)).toBeNull();
  });

  it('a profile change of the same account keeps the status', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const user = await import('./user');

    user.currentUser.set({ ...account('a'), displayName: 'A2' } as CurrentUser);

    expect([...get(store.conflictedGames)]).toEqual(['g1']);
  });

  it('drops an event heard while signed out', async () => {
    const store = await init(status(synced('g1')));
    const user = await import('./user');
    load = async () => ({ ...status(), signedIn: false });
    user.currentUser.set(null);
    await vi.waitFor(() => expect(get(store.cloudStatus)?.signedIn).toBe(false));
    const { loadCloudStatus } = await import('../services/cloudsaves');
    const reads = vi.mocked(loadCloudStatus).mock.calls.length;

    emit(event('g1', 'conflict'));

    expect(get(store.cloudStatus)?.games).toEqual([]);
    expect(vi.mocked(loadCloudStatus).mock.calls.length).toBe(reads);
  });

  it('a sign-out answers a launch waiting in the dialog "given up"', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const user = await import('./user');
    const answer = store.askToResolveConflict('g1');

    user.currentUser.set(null);

    await expect(answer).resolves.toBe(false);
    expect(get(store.cloudConflictTarget)).toBeNull();
  });

  it('signing out and back in as the same player reads the status each time', async () => {
    const store = await init(status(inConflict(copies('a', 'b'))));
    const user = await import('./user');
    const { loadCloudStatus } = await import('../services/cloudsaves');
    const reads = vi.mocked(loadCloudStatus).mock.calls.length;
    load = async () => ({ ...status(), signedIn: false });

    user.currentUser.set(null);
    await vi.waitFor(() => expect(get(store.cloudStatus)?.signedIn).toBe(false));
    load = async () => status(inConflict(copies('a', 'b')));
    user.currentUser.set(account('a'));

    await vi.waitFor(() => expect([...get(store.conflictedGames)]).toEqual(['g1']));
    expect(vi.mocked(loadCloudStatus).mock.calls.length).toBe(reads + 2);
  });
});

// The real start: the store starts before the session is known (App.svelte runs initCloudSaves before
// initAuth resolves), and the first player it hears of is no change of account.
describe('the cloud status at startup, before the player is known', () => {
  const event = (gameId: string, state: CloudGameStatus['state']): CloudEvent => ({ gameId, status: state, code: '', message: '', usedBytes: 0, quotaBytes: 0 });

  async function boot() {
    vi.resetModules();
    const store = await import('./cloudsaves');
    const library = await import('./library');
    const user = await import('./user');
    const { loadCloudStatus } = await import('../services/cloudsaves');
    library.libraryGames.set([{ id: 'g1', title: 'Hades' } as LibraryGame, { id: 'g2', title: 'Celeste' } as LibraryGame]);
    store.initCloudSaves();
    const reads = () => vi.mocked(loadCloudStatus).mock.calls.length;
    return { store, user, reads };
  }

  it('keeps the status that landed when the player becomes known, and reads it once more', async () => {
    load = async () => status(inConflict(copies('a', 'b')));
    const { store, user, reads } = await boot();
    await vi.waitFor(() => expect([...get(store.conflictedGames)]).toEqual(['g1']));
    const landed = get(store.cloudStatus);
    const next = deferred<CloudStatus>();
    load = () => next.promise;

    user.currentUser.set(account('a'));

    expect(get(store.cloudStatus)).toBe(landed);
    expect([...get(store.conflictedGames)]).toEqual(['g1']);
    expect(reads()).toBe(2);
    next.resolve(status(inConflict(copies('a', 'b')), inConflict(copies('c', 'd'), 'g2')));
    await vi.waitFor(() => expect([...get(store.conflictedGames)]).toEqual(['g1', 'g2']));
    expect(reads()).toBe(2);
  });

  it('an earlier read that answers after the newer one does not overwrite it', async () => {
    const first = deferred<CloudStatus>();
    load = () => first.promise;
    const { store, user } = await boot();
    const second = deferred<CloudStatus>();
    load = () => second.promise;
    user.currentUser.set(account('a'));

    second.resolve(status(inConflict(copies('c', 'd'), 'g2')));
    await vi.waitFor(() => expect([...get(store.conflictedGames)]).toEqual(['g2']));
    first.resolve({ ...status(), signedIn: false });
    await first.promise;
    await Promise.resolve();

    expect([...get(store.conflictedGames)]).toEqual(['g2']);
  });

  it('a launch waiting in the dialog while the session is checked keeps waiting once the player is known', async () => {
    load = async () => status(inConflict(copies('a', 'b')));
    const { store, user } = await boot();
    await vi.waitFor(() => expect(get(store.cloudStatus)).not.toBeNull());
    let answered: boolean | undefined;
    const answer = store.askToResolveConflict('g1');
    void answer?.then((value) => (answered = value));

    user.currentUser.set(account('a'));
    await Promise.resolve();
    await Promise.resolve();

    expect(get(store.cloudConflictTarget)).toEqual({ gameId: 'g1', title: 'Hades' });
    expect(answered).toBeUndefined();
  });

  it('an event heard before the player is known counts', async () => {
    load = async () => status(synced('g1'));
    const { store, reads } = await boot();
    await vi.waitFor(() => expect(get(store.cloudStatus)).not.toBeNull());
    load = async () => status(inConflict(copies('a', 'b')));

    emit(event('g1', 'conflict'));

    expect(get(store.cloudStatus)?.games.find((g) => g.gameId === 'g1')?.state).toBe('conflict');
    await vi.waitFor(() => expect(get(store.unsettledConflicts).get('g1')).toEqual(copies('a', 'b')));
    expect(reads()).toBe(2);
  });

  it('a player who stays a guest is read once', async () => {
    load = async () => ({ ...status(), signedIn: false });
    const { store, user, reads } = await boot();
    await vi.waitFor(() => expect(get(store.cloudStatus)).not.toBeNull());

    user.currentUser.set(null);
    await Promise.resolve();

    expect(reads()).toBe(1);
  });
});

describe('the games a card marks as in conflict', () => {
  const event = (gameId: string, state: CloudGameStatus['state']): CloudEvent => ({ gameId, status: state, code: '', message: '', usedBytes: 0, quotaBytes: 0 });

  it('gives a new set only when the games in conflict change, not on every status tick', async () => {
    const store = await init(status(inConflict(copies('a', 'b')), synced('g2')));
    const seen: string[][] = [];
    const off = store.conflictedGames.subscribe((games) => seen.push([...games].sort()));
    expect(seen).toEqual([['g1']]);

    emit(event('g2', 'pending'));
    emit(event('g2', 'synced'));
    emit({ ...event('', 'synced'), usedBytes: 5, quotaBytes: 10 });
    load = async () => status(inConflict(copies('a', 'b')), synced('g2'));
    await store.refreshCloudStatus();
    expect(seen).toEqual([['g1']]);

    load = async () => status(inConflict(copies('a', 'b')), inConflict(copies('c', 'd'), 'g2'));
    emit(event('g2', 'conflict'));
    await vi.waitFor(() => expect(get(store.unsettledConflicts).get('g2')).toEqual(copies('c', 'd')));
    expect(seen).toEqual([['g1'], ['g1', 'g2']]);

    await resolveInDialog(store, 'g1', status(synced('g1'), inConflict(copies('c', 'd'), 'g2')));
    expect(seen).toEqual([['g1'], ['g1', 'g2'], ['g2']]);
    off();
  });
});

describe('conflicts the game page shows', () => {
  it('holds a game while any part of the page shows its conflict', async () => {
    const store = await init(status());

    const first = store.showConflictOnPage('g1');
    const second = store.showConflictOnPage('g1');
    expect(get(store.conflictsOnPage).has('g1')).toBe(true);
    first();
    expect(get(store.conflictsOnPage).has('g1')).toBe(true);
    second();

    expect(get(store.conflictsOnPage).has('g1')).toBe(false);
  });
});

it('clears an account error when the cloud recovers without any game event', async () => {
  const store = await init({ ...status(inConflict()), error: 'cloud.network', pending: true });
  emit({ gameId: '', status: 'synced', code: '', message: '', usedBytes: 8, quotaBytes: 10 });
  expect(get(store.cloudStatus)).toEqual({ ...status(inConflict()), pending: false, usedBytes: 8, quotaBytes: 10 });
});

it('ignores a cloud event delayed across a switch to another player', async () => {
  const store = await init(status());
  const user = await import('./user');
  user.currentUser.set(account('b'));
  await vi.waitFor(() => expect(get(store.cloudStatus)).toEqual(status()));
  const late = { accountId: 'a', gameId: 'g1', status: 'conflict' as const, code: '', message: '', usedBytes: 8, quotaBytes: 10 };
  emit(late);
  expect(get(store.cloudStatus)).toEqual(status());
  emit({ ...late, accountId: 'b' });
  expect(get(store.conflictedGames).has('g1')).toBe(true);
});
