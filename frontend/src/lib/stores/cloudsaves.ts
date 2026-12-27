import { derived, get, writable, type Readable } from 'svelte/store';
import { cloudErrorText } from '../cloudsaves/messages';
import { msg } from '../i18n';
import { inWails } from '../services/backend';
import {
  cloudAllowLaunchOnce,
  loadCloudStatus,
  onCloudEvent,
  type CloudConflict,
  type CloudEvent,
  type CloudGameStatus,
  type CloudStatus,
} from '../services/cloudsaves';
import { libraryGamesById } from './library';
import { toast } from './toasts';
import { currentUser } from './user';

export interface CloudConflictTarget {
  gameId: string;
  title: string;
}

export const cloudStatus = writable<CloudStatus | null>(null);
export const cloudConflictTarget = writable<CloudConflictTarget | null>(null);

// A status snapshot can predate events heard while it loads. Apply them in order
// before publishing it, including when there was no status yet to update.
type CloudUpdate = (status: CloudStatus) => CloudStatus;
let loadsStarted = 0;
const pendingLoads = new Map<number, CloudUpdate[]>();
const loading = writable(false);

/** Whether the status is loading: a conflict listed without its details then gets them shortly. */
export const cloudStatusLoading: Readable<boolean> = { subscribe: loading.subscribe };

/** The recorded copies a conflict is about; '' while the status has not listed them. */
const conflictCopies = (g: CloudGameStatus) => (g.conflict ? `${g.conflict.localDigest}:${g.conflict.remoteDigest}` : '');

// The conflicts whose choice was applied, by game: their copies, and the loads started by then. The
// status still lists such a conflict until a load started after the choice answers, or the game
// leaves the conflict state; a load that started before may still list it.
interface Settled {
  copies: string;
  loads: number;
}

const settled = writable<ReadonlyMap<string, Settled>>(new Map());

function unsettle(keep: (gameId: string, mark: Settled) => boolean) {
  settled.update((marks) => {
    const next = new Map([...marks].filter(([gameId, mark]) => keep(gameId, mark)));
    return next.size === marks.size ? marks : next;
  });
}

/**
 * The games in a save conflict the player has not settled, with the conflict's details when the status
 * has them. A conflict whose choice was applied leaves at once, before the status is loaded again.
 * None while cloud saves are off or the player is not signed in to them: nothing could settle it then,
 * though Go's status keeps the session's entries (as the sidebar's row, which says none either).
 */
export const unsettledConflicts: Readable<ReadonlyMap<string, CloudConflict | undefined>> = derived(
  [cloudStatus, settled],
  ([status, marks]) => {
    const open = new Map<string, CloudConflict | undefined>();
    if (!status?.enabled || !status.signedIn) return open;
    for (const g of status.games) {
      if (g.state !== 'conflict') continue;
      const mark = marks.get(g.gameId);
      const copies = conflictCopies(g);
      if (mark && (mark.copies === '' || copies === '' || mark.copies === copies)) continue;
      open.set(g.gameId, g.conflict);
    }
    return open;
  },
);

/**
 * The games of `unsettledConflicts`, as a set that is new only when the games change: a part drawn for
 * every game of a list (a library card) that marks its own conflict is not woken by each status tick.
 */
export const conflictedGames: Readable<ReadonlySet<string>> = (() => {
  let last: ReadonlySet<string> = new Set();
  return derived(
    unsettledConflicts,
    (open, set) => {
      if (open.size === last.size && [...open.keys()].every((gameId) => last.has(gameId))) return;
      last = new Set(open.keys());
      set(last);
    },
    last,
  );
})();

// Counted registrations by game: parts of the game page that hold a game, or show its conflict.
function registry() {
  const counts = writable<ReadonlyMap<string, number>>(new Map());
  const games: Readable<ReadonlySet<string>> = derived(counts, (map) => new Set(map.keys()));
  function add(gameId: string): () => void {
    const change = (by: number) =>
      counts.update((map) => {
        const next = new Map(map);
        const n = (next.get(gameId) ?? 0) + by;
        if (n > 0) next.set(gameId, n);
        else next.delete(gameId);
        return next;
      });
    change(1);
    let held = true;
    return () => {
      if (!held) return;
      held = false;
      change(-1);
    };
  }
  return { games, add };
}

const held = registry();
const shownOnPage = registry();

/**
 * The games whose page is open with a place for their conflict (the banner, mounted): the island and
 * the sidebar's status line say nothing of their conflict meanwhile, even before the banner shows it
 * (it waits for the details an event lacks). A conflict the banner never showed is said once the page
 * lets the game go.
 */
export const conflictsHeldByPage: Readable<ReadonlySet<string>> = held.games;

/** The page holds `gameId` until the returned function is called. */
export const holdConflictOnPage: (gameId: string) => () => void = held.add;

/** The games whose conflict the game page shows: taken as seen, as one its dialog shows. */
export const conflictsOnPage: Readable<ReadonlySet<string>> = shownOnPage.games;

/** The page shows `gameId`'s conflict until the returned function is called. */
export const showConflictOnPage: (gameId: string) => () => void = shownOnPage.add;

// A launch the saves held back, waiting on the open dialog. Its answer is given once: "resolved"
// after the choice was applied, "given up" when the dialog closes or goes to another game.
interface WaitingLaunch {
  target: CloudConflictTarget;
  answer: (resolved: boolean) => void;
}

let waiting: WaitingLaunch | null = null;
const launchWaiting = writable(false);

/** Whether a launch waits on the open dialog: only such a launch can be let through on this computer's saves. */
export const cloudConflictLaunch: Readable<boolean> = { subscribe: launchWaiting.subscribe };

function waitFor(target: CloudConflictTarget, resolve: (resolved: boolean) => void): WaitingLaunch {
  let done = false;
  return {
    target,
    answer(resolved) {
      if (done) return;
      done = true;
      resolve(resolved);
    },
  };
}

function show(next: CloudConflictTarget | null, resolved = false) {
  const left = waiting;
  waiting = null;
  launchWaiting.set(false);
  cloudConflictTarget.set(next);
  left?.answer(resolved);
}

// The dialog already open for this game stays as it is: the event and a launch error may both
// report the same conflict, in either order, and the player sees one question.
export function openCloudConflict(gameId: string): boolean {
  if (get(cloudConflictTarget)?.gameId === gameId) return true;
  const game = get(libraryGamesById).get(gameId);
  if (!game) return false;
  show({ gameId, title: game.title });
  return true;
}

/**
 * Opens the dialog for a launch the conflict held back and answers whether the conflict was resolved.
 * Null when the game is not in the library: there is no dialog to show, the caller shows the error.
 */
export function askToResolveConflict(gameId: string): Promise<boolean> | null {
  if (!openCloudConflict(gameId)) return null;
  const target = get(cloudConflictTarget) as CloudConflictTarget;
  const older = waiting;
  return new Promise((resolve) => {
    waiting = waitFor(target, resolve);
    launchWaiting.set(true);
    older?.answer(false);
  });
}

export function closeCloudConflict() {
  show(null);
}

/** The choice for `target` was applied. Nothing happens when the dialog has moved on to another game. */
export function finishCloudConflict(target: CloudConflictTarget) {
  if (get(cloudConflictTarget) !== target) return;
  const game = get(cloudStatus)?.games.find((g) => g.gameId === target.gameId);
  settled.update((marks) => new Map(marks).set(target.gameId, { copies: game ? conflictCopies(game) : '', loads: loadsStarted }));
  show(null, true);
}

/**
 * Lets the launch waiting on the dialog for `target` start once on this computer's saves, the conflict
 * left recorded, and answers it "resolved" so that it is made again. Rejects with the refusal, and the
 * launch then still waits.
 */
export async function allowConflictLaunch(target: CloudConflictTarget): Promise<void> {
  await cloudAllowLaunchOnce(target.gameId);
  if (get(cloudConflictTarget) !== target) return;
  show(null, true);
}

// The account the status belongs to: a load asked for under another one is dropped.
let session = 0;

// The account changed: what the one that left had (its status, its settled choices, its dialog) goes
// before the next one's first status.
function forget() {
  session += 1;
  pendingLoads.clear();
  cloudStatus.set(null);
  loading.set(false);
  settled.set(new Map());
  closeCloudConflict();
}

/** Loads the status for a caller that reports a failure itself; rejects when it cannot be loaded. */
export async function fetchCloudStatus(): Promise<void> {
  const started = ++loadsStarted;
  pendingLoads.set(started, []);
  loading.set(true);
  try {
    const loaded = await loadCloudStatus();
    const updates = pendingLoads.get(started);
    if (!updates) return;
    // Older loads can no longer contribute, even if they are still running.
    for (const id of pendingLoads.keys()) if (id <= started) pendingLoads.delete(id);
    cloudStatus.set(updates.reduce((status, update) => update(status), loaded));
    unsettle((_, mark) => mark.loads >= started);
  } finally {
    pendingLoads.delete(started);
    loading.set(pendingLoads.size > 0);
  }
}

export async function refreshCloudStatus(): Promise<boolean> {
  if (!inWails) return false;
  const asked = session;
  try {
    await fetchCloudStatus();
    return asked === session;
  } catch (err) {
    if (asked === session) toast(cloudErrorText(err, msg('cloudsaves.statusFailed')), 'danger');
    return false;
  }
}

function applyEvent(event: CloudEvent) {
  const now = new Date().toISOString();
  const update: CloudUpdate = (status) => {
    const next: CloudStatus = { ...status };
    if (event.quotaBytes > 0) {
      next.usedBytes = event.usedBytes;
      next.quotaBytes = event.quotaBytes;
    }
    if (!event.gameId) {
      next.pending = event.status === 'pending';
      if (event.status === 'failed') next.error = event.code;
      if (event.status === 'synced') next.error = '';
      return next;
    }
    // Older backends only signalled recovery through a game sync.
    if (event.status === 'synced') {
      next.error = '';
      next.pending = false;
    }
    const games = status.games.filter((g) => g.gameId !== event.gameId);
    const previous = status.games.find((g) => g.gameId === event.gameId);
    games.push({
      gameId: event.gameId,
      state: event.status,
      code: event.code,
      message: event.message,
      at: now,
      syncedAt: event.status === 'synced' ? now : (previous?.syncedAt ?? ''),
      conflict: event.status === 'conflict' ? previous?.conflict : undefined,
    });
    next.games = games;
    return next;
  };
  for (const updates of pendingLoads.values()) updates.push(update);
  cloudStatus.update((status) => status && update(status));
  // The game left the conflict: a later one with the same copies is the player's to settle again.
  if (event.gameId && event.status !== 'conflict') unsettle((gameId) => gameId !== event.gameId);
}


// A conflict found in the background opens no dialog over the page: the live island or a toast says it
// (liveIslandFeed.ts). The status is loaded again for the conflict's details, which the event lacks.
//
// The store starts before the session is known (App.svelte runs it before initAuth resolves): the first
// player it hears of is the one Go's start already serves, so what landed and a launch waiting in the
// dialog stay, and the status is read once more. Only a player who leaves takes the status with them.
export function initCloudSaves() {
  if (!inWails) return () => {};
  // undefined: no player known yet; '' signed out.
  let account: string | undefined = get(currentUser)?.id;
  const offAccount = currentUser.subscribe((user) => {
    const next = user?.id ?? '';
    if (next === (account ?? '')) return;
    const left = account;
    account = next;
    if (left !== undefined) forget();
    void refreshCloudStatus();
  });
  void refreshCloudStatus();
  const offEvents = onCloudEvent((event) => {
    // Heard after a sign-out, it is about the account that left.
    if (account === '' || (account && event.accountId && event.accountId !== account)) return;
    applyEvent(event);
    if (event.status !== 'conflict' || !event.gameId) return;
    void refreshCloudStatus();
  });
  return () => {
    offAccount();
    offEvents();
  };
}
