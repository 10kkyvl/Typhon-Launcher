import { hasEnumFields } from '../utils/enumFields';
import type { Job } from '../../../bindings/typhon/internal/relocate';
import * as AppEvents from '../../../bindings/events';
import { derived, get, writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { moveTitle } from '../relocate/moveText';
import { moveErrorText } from '../relocate/moveMessages';
import { inWails } from '../services/backend';
import { listMoves, type MoveJob } from '../services/relocate';
import { msg } from '../i18n';
import { libraryGames } from './library';
import { toast } from './toasts';

export const moves = writable<MoveJob[]>([]);

const terminalStages: MoveJob['stage'][] = ['done', 'failed', 'cancelled'];

export const activeMove = derived(
  moves,
  ($moves) => $moves.find((job) => !terminalStages.includes(job.stage)) ?? null,
);

/** Every move not finished yet, in the list's order: Go runs a move of one game beside a move of another. */
export const activeMoves = derived(moves, ($moves) => $moves.filter((job) => !terminalStages.includes(job.stage)));

/**
 * The move among `jobs` that holds the game: one of the whole library first, else the game's own;
 * null when none does. Go refuses the game's move and removal meanwhile.
 */
export function holdingMove(jobs: readonly MoveJob[], gameId: string): MoveJob | null {
  return jobs.find((job) => job.scope === 'library') ?? jobs.find((job) => job.gameId === gameId) ?? null;
}

export interface MoveTarget {
  gameId: string;
  title: string;
}

export const moveTarget = writable<MoveTarget | null>(null);

export function openMoveGame(gameId: string) {
  const game = get(libraryGames).find((g) => g.id === gameId);
  if (!game) return;
  moveTarget.set({ gameId, title: game.title });
}

export function closeMoveGame() {
  moveTarget.set(null);
}

function upsertMove(job: Job): MoveJob | undefined {
  if (!hasEnumFields(job, 'stage', 'scope')) return;
  const move: MoveJob = { ...job, failedAt: job.failedAt || undefined, orphanedAt: job.orphanedAt || undefined };
  moves.update((list) => {
    const index = list.findIndex((j) => j.id === job.id);
    if (index < 0) return [...list, move];
    const next = [...list];
    next[index] = move;
    return next;
  });
  return move;
}

export async function initMoves(signal?: AbortSignal) {
  const { on, loadInto, dispose } = listenFirst(signal);
  if (inWails) {
    on(AppEvents.MoveStarted, (event) => upsertMove(event.data));
    on(AppEvents.MoveProgress, (event) => upsertMove(event.data));
    on(AppEvents.MoveCompleted, (event) => {
      const job = upsertMove(event.data);
      if (!job) return;
      const title = moveTitle(job);
      toast(
        title
          ? msg('state.relocateTransferredNamed', { title })
          : msg('state.relocateTransferredLibrary'),
        'success',
      );
    });
    on(AppEvents.MoveFailed, (event) => {
      const job = upsertMove(event.data);
      if (!job) return;
      const title = moveTitle(job);
      const fallback = title
        ? msg('state.relocateFailedNamed', { title })
        : msg('state.relocateFailedLibrary');
      toast(moveErrorText(job.error, fallback), 'danger');
    });
    on(AppEvents.MoveCancelled, (event) => upsertMove(event.data));
  }
  await loadInto(listMoves, moves.set);
  return dispose;
}
