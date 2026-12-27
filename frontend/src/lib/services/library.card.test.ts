import { beforeEach, describe, expect, it, vi } from 'vitest';

const { games } = vi.hoisted(() => ({ games: vi.fn() }));
vi.mock('../../../bindings/typhon/internal/library', () => ({ Service: { GetGames: games } }));
vi.mock('./backend', () => ({ inWails: true }));

import { gameCard } from './library';

beforeEach(() => {
  games.mockReset();
});

// The card a dialog reads again before it acts (RemoveGameModal): what Go holds now, not the store's copy.
describe('gameCard', () => {
  it('answers the card of the game Go holds, read from the whole list', async () => {
    games.mockResolvedValueOnce([
      { id: 'g1', title: 'Hades' },
      { id: 'g2', title: 'Celeste', installDir: '/games/celeste' },
    ]);

    await expect(gameCard('g2')).resolves.toEqual({ id: 'g2', title: 'Celeste', installDir: '/games/celeste' });
    expect(games).toHaveBeenCalledTimes(1);
  });

  it('answers undefined for a game the list does not hold, and for a list Go sends as null', async () => {
    games.mockResolvedValueOnce([{ id: 'g1', title: 'Hades' }]).mockResolvedValueOnce(null);

    await expect(gameCard('g2')).resolves.toBeUndefined();
    await expect(gameCard('g1')).resolves.toBeUndefined();
  });

  it('rejects with the read failure itself, so its code reaches the caller', async () => {
    const failure = new Error('typhon:library.state_unreadable: library.json');
    games.mockRejectedValueOnce(failure);

    await expect(gameCard('g1')).rejects.toBe(failure);
  });
});
