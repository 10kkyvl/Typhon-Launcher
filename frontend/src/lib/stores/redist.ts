import { get, writable } from 'svelte/store';
import { libraryGamesById } from './library';

export interface RedistTarget {
  gameId: string;
  title: string;
}

export const redistTarget = writable<RedistTarget | null>(null);

export function openRedist(gameId: string) {
  const game = get(libraryGamesById).get(gameId);
  if (!game) return;
  redistTarget.set({ gameId, title: game.title });
}

export function closeRedist() {
  redistTarget.set(null);
}
