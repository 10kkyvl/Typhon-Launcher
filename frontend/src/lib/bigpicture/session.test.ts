import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LAUNCH_START_WINDOW_MS, createBigPictureSession } from './session';

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}

function setup(launch = vi.fn(async () => true)) {
  const onReturn = vi.fn(async (_id: string) => {});
  const onReturnError = vi.fn();
  const session = createBigPictureSession({ launch, onReturn, onReturnError });
  return { session, launch, onReturn, onReturnError };
}

// Lets the binding's answer reach the session without moving the clock.
async function settle() {
  for (let i = 0; i < 10; i++) await Promise.resolve();
}

// A press that is still waiting is pending; one that answered gives its value.
async function state<T>(promise: Promise<T>): Promise<T | 'pending'> {
  let value: T | 'pending' = 'pending';
  void promise.then((answer) => { value = answer; });
  await settle();
  return value;
}

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); });

describe('Big Picture launch lifecycle', () => {
  it('returns once to the game launched here after its actual session ends', async () => {
    const { session, onReturn } = setup();
    const launched = session.launch('owned');
    await settle();
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
    session.observe(new Set(['owned', 'external']));
    expect(await launched).toBe(true);
    session.observe(new Set(['external']));
    session.observe(new Set());
    expect(onReturn).toHaveBeenCalledExactlyOnceWith('owned');
  });

  it('handles started/stopped events arriving before the binding resolves', async () => {
    const pending = deferred<boolean>();
    const { session, onReturn } = setup(vi.fn(() => pending.promise));
    const started = session.launch('fast');
    session.observe(new Set(['fast']));
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
    pending.resolve(true);
    expect(await started).toBe(true);
    expect(onReturn).toHaveBeenCalledExactlyOnceWith('fast');
  });

  it('does not take focus for games launched elsewhere', () => {
    const { session, onReturn } = setup();
    session.observe(new Set(['external']));
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
  });

  it('ignores cancellation and permits a later retry', async () => {
    const { session, launch, onReturn } = setup();
    launch.mockResolvedValueOnce(false);
    expect(await session.launch('game')).toBe(false);
    session.observe(new Set(['game']));
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
    const again = session.launch('game');
    await settle();
    session.observe(new Set(['game']));
    expect(await again).toBe(true);
    session.observe(new Set());
    expect(onReturn).toHaveBeenCalledExactlyOnceWith('game');
  });

  it('drops a failed launch without swallowing its error and allows retry', async () => {
    const { session, launch, onReturn } = setup();
    launch.mockRejectedValueOnce(new Error('missing executable'));
    await expect(session.launch('game')).rejects.toThrow('missing executable');
    session.observe(new Set(['game']));
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
    const again = session.launch('game');
    await settle();
    session.observe(new Set(['game']));
    await expect(again).resolves.toBe(true);
  });

  it('does not start duplicate launches while waiting for the native response', async () => {
    const pending = deferred<boolean>();
    const { session, launch } = setup(vi.fn(() => pending.promise));
    const started = session.launch('game');
    const repeat = session.launch('game');
    pending.resolve(true);
    await settle();
    session.observe(new Set(['game']));
    expect(await repeat).toBe(false);
    expect(await started).toBe(true);
    expect(launch).toHaveBeenCalledTimes(1);
  });

  it('does not restore after leaving Big Picture, including a pending response', async () => {
    const pending = deferred<boolean>();
    const { session, onReturn } = setup(vi.fn(() => pending.promise));
    const started = session.launch('game');
    session.observe(new Set(['game']));
    session.dispose();
    pending.resolve(true);
    expect(await started).toBe(false);
    session.observe(new Set());
    expect(onReturn).not.toHaveBeenCalled();
  });

  it('surfaces a failed window restore without retrying on every library event', async () => {
    const { session, onReturn, onReturnError } = setup();
    const error = new Error('focus unavailable');
    onReturn.mockRejectedValueOnce(error);
    const launched = session.launch('game');
    await settle();
    session.observe(new Set(['game']));
    await launched;
    session.observe(new Set());
    await Promise.resolve();
    session.observe(new Set());
    expect(onReturn).toHaveBeenCalledTimes(1);
    expect(onReturnError).toHaveBeenCalledExactlyOnceWith(error);
  });
});

// A launch through a store URI (Steam, Epic) is accepted by Go before anything runs; only the process
// watcher can say later that the game started, and it may never say so.
describe('Big Picture launch that never shows up as running', () => {
  it('keeps the press busy until the start window ends, then lets Play launch again', async () => {
    const { session, launch } = setup();
    const first = session.launch('steam');
    expect(await state(first)).toBe('pending');

    const repeat = session.launch('steam');
    await vi.advanceTimersByTimeAsync(LAUNCH_START_WINDOW_MS - 1);
    expect(await state(first)).toBe('pending');
    expect(await state(repeat)).toBe('pending');
    expect(launch).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(1);
    expect(await state(first)).toBe(true);
    expect(await state(repeat)).toBe(false);

    const again = session.launch('steam');
    await settle();
    expect(launch).toHaveBeenCalledTimes(2);
    session.observe(new Set(['steam']));
    expect(await again).toBe(true);
  });

  it('answers the press as soon as the game shows up within the window', async () => {
    const { session } = setup();
    const launched = session.launch('steam');
    await vi.advanceTimersByTimeAsync(LAUNCH_START_WINDOW_MS / 2);
    session.observe(new Set(['steam']));
    expect(await state(launched)).toBe(true);
  });

  it('still returns to Big Picture when the game shows up after the window', async () => {
    const { session, onReturn } = setup();
    const launched = session.launch('steam');
    await vi.advanceTimersByTimeAsync(LAUNCH_START_WINDOW_MS);
    expect(await launched).toBe(true);
    session.observe(new Set(['steam']));
    session.observe(new Set());
    expect(onReturn).toHaveBeenCalledExactlyOnceWith('steam');
  });

  it('answers a waiting press when Big Picture is left', async () => {
    const { session } = setup();
    const launched = session.launch('steam');
    await settle();
    session.dispose();
    expect(await state(launched)).not.toBe('pending');
  });
});
