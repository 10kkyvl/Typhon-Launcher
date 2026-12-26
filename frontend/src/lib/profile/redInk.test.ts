import { afterEach, expect, it, vi } from 'vitest';
import { sleeve } from './redInk';

afterEach(() => vi.unstubAllGlobals());

it('prepares the whole sharp print before the fade without varying opacity across a solid patch', () => {
  const data = new Uint8ClampedArray(520 * 710 * 4).fill(255);
  data.set([0, 0, 0, 255], 4 * (520 * 300 + 10));
  const context = { drawImage: vi.fn(), getImageData: () => ({ data }), putImageData: vi.fn() };
  vi.stubGlobal('document', { createElement: () => ({ getContext: () => context }) });
  sleeve({} as HTMLImageElement);
  expect(context.putImageData).toHaveBeenCalledOnce();
  expect(data[4 * (520 * 300 + 10) + 3]).toBe(0);
  for (const row of [90, 300, 600]) {
    const line = Array.from({ length: 80 }, (_, x) => data[(row * 520 + x + 130) * 4 + 3]);
    expect(line.every((alpha) => alpha === 191)).toBe(true);
  }
});
