import { describe, expect, it, vi } from 'vitest';
import type { GameModeOverride } from '../services/library';
import { held } from '../testing/gameDialogsTesting';
import { createGameModeQueue, createGameModeWrites } from './gameModeWrites.svelte';

function setup(copy: GameModeOverride | null = null) {
  const library: { copy: GameModeOverride | null; gone: boolean } = { copy, gone: false };
  const send = vi.fn<(gameId: string, override: GameModeOverride) => Promise<unknown>>();
  const queue = createGameModeQueue(send, () => (library.gone ? undefined : { gameMode: library.copy }));
  const writes = createGameModeWrites(queue);
  const settle = () => {
    queue.settle();
    writes.settle();
  };
  return { library, send, queue, writes, settle };
}

describe('createGameModeWrites', () => {
  it('builds a change on the last one Go took until the library holds it, then on the library', async () => {
    const { library, send, writes, settle } = setup({ raisePriority: true });
    send.mockResolvedValue(undefined);

    await writes.write('g1', 'highPerformance', 'on');
    library.copy = { raisePriority: false };
    settle();
    await writes.write('g1', 'hideLauncher', 'off');
    library.copy = { raisePriority: true, highPerformance: true, hideLauncher: false };
    settle();
    await writes.write('g1', 'highPerformance', 'inherit');

    expect(send.mock.calls).toEqual([
      ['g1', { highPerformance: true, raisePriority: true }],
      ['g1', { highPerformance: true, hideLauncher: false, raisePriority: true }],
      ['g1', { hideLauncher: false, raisePriority: true }],
    ]);
  });

  it("does not let an older answer clear a newer choice of the same row", async () => {
    const { send, writes, settle } = setup();
    const first = held<unknown>();
    const second = held<unknown>();
    send.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);

    const one = writes.write('g1', 'hideLauncher', 'on');
    const two = writes.write('g1', 'hideLauncher', 'off');
    first.reject(new Error('disk'));
    await expect(one).rejects.toThrow('disk');

    expect(writes.chosen('hideLauncher')).toBe('off');
    await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(2));
    second.resolve(undefined);
    await two;
    expect(writes.chosen('hideLauncher')).toBe('off');
    settle();
    expect(writes.chosen('hideLauncher')).toBeUndefined();
  });

  it('after a reset, still sends what was queued but shows nothing of it', async () => {
    const { send, writes } = setup();
    const first = held<unknown>();
    send.mockReturnValueOnce(first.promise).mockResolvedValueOnce(undefined);

    void writes.write('g1', 'hideLauncher', 'on');
    const queued = writes.write('g1', 'raisePriority', 'off');
    writes.reset();
    first.resolve(undefined);
    await queued;

    expect(send.mock.calls).toEqual([
      ['g1', { hideLauncher: true }],
      ['g1', { hideLauncher: true, raisePriority: false }],
    ]);
    expect(writes.chosen('hideLauncher')).toBeUndefined();
    expect(writes.chosen('raisePriority')).toBeUndefined();
  });
});

describe('createGameModeQueue: one line per game, shared by every dialog', () => {
  it("a second dialog's change waits behind the first one's and is built on it", async () => {
    const { send, queue, writes } = setup();
    const other = createGameModeWrites(queue);
    const first = held<unknown>();
    send.mockReturnValueOnce(first.promise).mockResolvedValue(undefined);

    void writes.write('g1', 'highPerformance', 'on');
    const waiting = writes.write('g1', 'hideLauncher', 'off');
    const later = other.write('g1', 'raisePriority', 'off');
    await new Promise((done) => setTimeout(done, 0));
    expect(send).toHaveBeenCalledTimes(1);
    expect(other.chosen('raisePriority')).toBe('off');
    expect(writes.chosen('raisePriority')).toBeUndefined();
    first.resolve(undefined);
    await waiting;
    await later;

    expect(send.mock.calls).toEqual([
      ['g1', { highPerformance: true }],
      ['g1', { highPerformance: true, hideLauncher: false }],
      ['g1', { highPerformance: true, hideLauncher: false, raisePriority: false }],
    ]);
  });

  it("another game's change does not wait for this game's", async () => {
    const { send, queue } = setup();
    const first = held<unknown>();
    send.mockReturnValueOnce(first.promise).mockResolvedValueOnce(undefined);

    void queue.write('g1', 'highPerformance', 'on');
    await queue.write('g2', 'hideLauncher', 'off');

    expect(send.mock.calls).toEqual([
      ['g1', { highPerformance: true }],
      ['g2', { hideLauncher: false }],
    ]);
    first.resolve(undefined);
  });

  it('a game the library no longer holds builds on its copy again once it is back', async () => {
    const { library, send, queue } = setup();
    send.mockResolvedValue(undefined);

    await queue.write('g1', 'highPerformance', 'on');
    library.gone = true;
    queue.settle();
    library.gone = false;
    library.copy = { raisePriority: true };
    await queue.write('g1', 'hideLauncher', 'off');

    expect(send.mock.calls[1]).toEqual(['g1', { hideLauncher: false, raisePriority: true }]);
  });

  it('a copy that does not hold what Go took yet keeps it as the base', async () => {
    const { library, send, queue } = setup();
    send.mockResolvedValue(undefined);

    await queue.write('g1', 'highPerformance', 'on');
    library.copy = { raisePriority: true };
    queue.settle();
    await queue.write('g1', 'hideLauncher', 'off');

    expect(send.mock.calls[1]).toEqual(['g1', { highPerformance: true, hideLauncher: false }]);
  });
});
