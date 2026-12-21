import { beforeEach, describe, expect, it, vi } from 'vitest';
import { desktopCall, desktopEffect, desktopListener, requireDesktop } from './bridge';

const bridge = vi.hoisted(() => ({ inWails: false }));
vi.mock('./backend', () => bridge);

beforeEach(() => {
  bridge.inWails = false;
});

describe('desktop bridge', () => {
  it('keeps the listener disposer synchronous, even in a browser', () => {
    const dispose = vi.fn();
    const listen = vi.fn(() => dispose);
    desktopListener(listen)();
    expect(listen).not.toHaveBeenCalled();
    bridge.inWails = true;
    desktopListener(listen)();
    expect(dispose).toHaveBeenCalledOnce();
  });

  it('never substitutes preview data or preview writes for a native failure', async () => {
    bridge.inWails = true;
    const error = new Error('refused');
    const native = vi.fn(async () => { throw error; });
    const preview = vi.fn(async () => 'preview');
    await expect(desktopCall(native, preview)).rejects.toBe(error);
    await expect(desktopEffect(native)).rejects.toBe(error);
    expect(preview).not.toHaveBeenCalled();
  });

  it('keeps domain-specific exceptions and skips browser effects', async () => {
    const reason = vi.fn(() => new TypeError('not signed in'));
    const effect = vi.fn(async () => {});
    expect(() => requireDesktop(reason)).toThrow(TypeError);
    await desktopEffect(effect);
    expect(effect).not.toHaveBeenCalled();
    bridge.inWails = true;
    requireDesktop(reason);
    expect(reason).toHaveBeenCalledOnce();
  });
});
