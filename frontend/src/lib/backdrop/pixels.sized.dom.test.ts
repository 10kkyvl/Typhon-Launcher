import { afterEach, describe, expect, it, vi } from 'vitest';
import { loadPictureAt, readPixels } from './pixels';

// The pictures the frontend reads pixels from are drawn tens of pixels wide: a stored one is asked at the
// narrowest kept width, never decoded at full size for 64 pixels.
const asked: string[] = [];
class FailingImage {
  crossOrigin = '';
  decoding = '';
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  set src(url: string) {
    asked.push(url);
    queueMicrotask(() => this.onerror?.());
  }
}

afterEach(() => {
  asked.length = 0;
  vi.unstubAllGlobals();
});

describe('reading a picture small', () => {
  it('asks for the narrowest kept width of a stored picture', async () => {
    vi.stubGlobal('Image', FailingImage);
    expect(await readPixels('/media/games/g1/hero.jpg', 64)).toEqual({ ok: false, reason: 'load' });
    expect(await loadPictureAt('/media/games/g1/cover.jpg', 64)).toBeNull();
    expect(asked).toEqual(['/media/games/g1/hero.jpg?w=128', '/media/games/g1/cover.jpg?w=128']);
  });

  it('leaves a remote picture as it is', async () => {
    vi.stubGlobal('Image', FailingImage);
    await readPixels('https://cdn.example/cover.jpg', 64);
    expect(asked).toEqual(['https://cdn.example/cover.jpg']);
  });
});
