import { get } from 'svelte/store';
import { setGameModeOverride } from '../services/library';
import { libraryGames } from '../stores/library';
import { createGameModeQueue } from './gameModeWrites.svelte';

/**
 * Module state, as `fileWrites`: a change still waiting is a fact about the game, and a dialog torn
 * down (a language switch, Big Picture, a new session) leaves its changes going out before those of
 * every dialog mounted after it, each on top of the last.
 */
export const gameModeQueue = createGameModeQueue(
  (gameId, override) => setGameModeOverride(gameId, override),
  (gameId) => get(libraryGames).find((game) => game.id === gameId),
);
// For the session, like the store it follows: nothing to unsubscribe.
libraryGames.subscribe(() => gameModeQueue.settle());
