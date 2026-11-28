import { gameModeKeys, overrideState, withOverride, type GameModeKey, type OverrideState } from '../gamemode/gamemode';
import type { GameModeOverride, LibraryGame } from '../services/library';

/** The name of each game mode row, as the properties dialog shows it and its late toast names it. */
export const gameModeTitles = {
  highPerformance: 'settings.gameModePowerLabel',
  hideLauncher: 'settings.gameModeHideLabel',
  raisePriority: 'settings.gameModePriorityLabel',
} as const satisfies Record<GameModeKey, string>;

type Card = Pick<LibraryGame, 'gameMode'> | undefined;

/**
 * The game mode changes sent to Go, one line per game in the order they were made: a change made
 * while another is written waits its turn instead of being dropped. Go stores the whole override a
 * call carries, so each is built on the last one Go took for that game until the library's copy
 * (`card`, undefined once the library no longer holds the game) holds it too, else on that copy.
 */
export function createGameModeQueue(send: (gameId: string, override: GameModeOverride) => Promise<unknown>, card: (gameId: string) => Card) {
  const tails = new Map<string, Promise<void>>();
  const taken = new Map<string, GameModeOverride>();

  return {
    /** Resolves once Go stored the change; rejects with its refusal. */
    write(gameId: string, key: GameModeKey, state: OverrideState): Promise<void> {
      const run = (tails.get(gameId) ?? Promise.resolve()).then(async () => {
        const next = withOverride(taken.get(gameId) ?? card(gameId)?.gameMode, key, state);
        await send(gameId, next);
        taken.set(gameId, next);
      });
      // The refusal reaches the caller through `run`; the next change still goes.
      const tail = run.catch(() => undefined);
      tails.set(gameId, tail);
      void tail.then(() => {
        if (tails.get(gameId) === tail) tails.delete(gameId);
      });
      return run;
    },

    /** The library's copy changed: a game whose copy holds what Go took, or that left, builds on the copy again. */
    settle() {
      for (const [gameId, override] of taken) {
        const game = card(gameId);
        if (!game || gameModeKeys.every((key) => overrideState(game.gameMode, key) === overrideState(override, key))) taken.delete(gameId);
      }
    },
  };
}

export type GameModeQueue = ReturnType<typeof createGameModeQueue>;

interface Chosen {
  state: OverrideState;
  /** The write that set it: an older one's answer does not touch a newer choice. */
  n: number;
  /** Go stored it; shown until the library's copy comes back. */
  done: boolean;
}

/**
 * What one properties dialog shows of the game mode changes it made, sent through `queue`.
 *
 * `chosen(key)` is what a row shows instead of the library's copy: the change waiting or being sent,
 * then the one Go stored until `settle()` (the library's copy changed). A refused change goes back to
 * the stored value. `reset()` starts an opening clean; writes already queued still go out, in order,
 * and their answers touch nothing the new opening shows. Each write's answer comes back to the dialog
 * and opening that made it, through the promise `write` returns.
 */
export function createGameModeWrites(queue: GameModeQueue) {
  let shown = $state<Partial<Record<GameModeKey, Chosen>>>({});
  let n = 0;
  let opening = 0;

  const without = (key: GameModeKey) => Object.fromEntries(Object.entries(shown).filter(([k]) => k !== key)) as typeof shown;

  function finish(key: GameModeKey, mine: number, at: number, ok: boolean) {
    if (at !== opening || shown[key]?.n !== mine) return;
    shown = ok ? { ...shown, [key]: { ...shown[key], done: true } } : without(key);
  }

  return {
    chosen: (key: GameModeKey): OverrideState | undefined => shown[key]?.state,

    /** Resolves once Go stored the change; rejects with its refusal. */
    write(gameId: string, key: GameModeKey, state: OverrideState): Promise<void> {
      const mine = ++n;
      const at = opening;
      shown = { ...shown, [key]: { state, n: mine, done: false } };
      return queue.write(gameId, key, state).then(
        () => finish(key, mine, at, true),
        (err: unknown) => {
          finish(key, mine, at, false);
          throw err;
        },
      );
    },

    /** The library's copy changed: the rows show it again. */
    settle() {
      shown = Object.fromEntries(Object.entries(shown).filter(([, chosen]) => !chosen.done)) as typeof shown;
    },

    reset() {
      opening++;
      shown = {};
    },
  };
}
