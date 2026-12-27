import { fireEvent, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { checkArtDensity } from '../library/artWidth';
import { renderDom } from '../testing/dom';
import Artwork from './Artwork.svelte';

const picture = (root: ParentNode) => root.querySelector('img');
const generated = (root: ParentNode) => root.querySelector('svg.generated-art');

describe('Artwork: transient remote failures', () => {
  const src = 'https://covers.example/game.jpg';
  beforeEach(() => { vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] }); });
  afterEach(() => { vi.useRealTimers(); });

  it('keeps the generated tile until the same URL loads and stops retrying on success', async () => {
    const { container } = renderDom(Artwork, { src, alt: 'Hades', seed: 'g1' });
    expect(container.querySelector('.artwork.loading')).not.toBeNull();
    await fireEvent.error(picture(container)!);
    expect(container.querySelector('.artwork.loading')).toBeNull();
    await vi.advanceTimersByTimeAsync(999);
    expect(picture(container)).toBeNull();
    await vi.advanceTimersByTimeAsync(1);
    const retry = picture(container);
    expect(retry?.getAttribute('src')).toBe(src);
    expect(container.querySelector('.artwork.loading')).toBeNull();
    expect(generated(container)).not.toBeNull();
    expect(screen.getAllByRole('img', { name: 'Hades' })).toHaveLength(1);
    await fireEvent.load(retry!);
    expect(generated(container)).toBeNull();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(picture(container)).toBe(retry);
  });

  it('limits a broken remote to five attempts and resets for a different game', async () => {
    const { container, rerender } = renderDom(Artwork, { src, fallback: src });
    for (const delay of [1000, 3000, 8000, 20000]) {
      await fireEvent.error(picture(container)!);
      await vi.advanceTimersByTimeAsync(delay - 1);
      expect(picture(container)).toBeNull();
      await vi.advanceTimersByTimeAsync(1);
      expect(picture(container)?.getAttribute('src')).toBe(src);
    }
    await fireEvent.error(picture(container)!);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(picture(container)).toBeNull();
    await rerender({ src: src + '2', fallback: '' });
    await fireEvent.error(picture(container)!);
    await vi.advanceTimersByTimeAsync(1000);
    expect(picture(container)?.getAttribute('src')).toBe(src + '2');
  });

  it('leaves a working fallback alone and cancels a pending retry on recycling', async () => {
    const { container, rerender } = renderDom(Artwork, { src, fallback: '/media/local' });
    await fireEvent.error(picture(container)!);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(picture(container)?.getAttribute('src')).toBe('/media/local');
    await fireEvent.error(picture(container)!);
    await rerender({ src: 'new.jpg', fallback: '' });
    const next = picture(container);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(picture(container)).toBe(next);
    expect(next?.getAttribute('src')).toBe('new.jpg');
  });
});

describe('Artwork: what shows when a picture is missing or fails', () => {
  it('restarts the loading placeholder only for an uncached replacement', async () => {
    const { container, rerender } = renderDom(Artwork, { src: 'one.png' });
    const loading = () => container.querySelector('.artwork.loading');
    expect(loading()).not.toBeNull();
    await fireEvent.load(picture(container)!);
    expect(loading()).toBeNull();
    await rerender({ src: 'two.png' });
    expect(loading()).not.toBeNull();
    const complete = vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(true);
    const width = vi.spyOn(HTMLImageElement.prototype, 'naturalWidth', 'get').mockReturnValue(50);
    try {
      await rerender({ src: 'cached.png' });
      expect(picture(container)?.dataset.ready).toBe('cached');
      expect(loading()).toBeNull();
    } finally {
      complete.mockRestore();
      width.mockRestore();
    }
  });

  it('draws the generated art of the game, with its letters on top, when there is no picture', () => {
    const { container } = renderDom(Artwork, { src: '', label: 'Hollow Knight', seed: 'g-hk' });

    expect(picture(container)).toBeNull();
    expect(generated(container)).not.toBeNull();
    expect(container.textContent?.trim()).toBe('HK');
  });

  it('tries the fallback picture before the generated art when the cover fails to load', async () => {
    const { container } = renderDom(Artwork, { src: 'meta-cover.png', fallback: 'game-cover.png', label: 'Hades', seed: 'g1' });
    expect(picture(container)?.getAttribute('src')).toBe('meta-cover.png');

    await fireEvent.error(picture(container) as HTMLImageElement);
    expect(picture(container)?.getAttribute('src')).toBe('game-cover.png');
    expect(generated(container)).toBeNull();

    await fireEvent.error(picture(container) as HTMLImageElement);
    expect(picture(container)).toBeNull();
    expect(generated(container)).not.toBeNull();
  });

  it('goes straight to the fallback picture when there is no cover, and skips a fallback equal to the failed cover', async () => {
    const first = renderDom(Artwork, { src: '', fallback: 'game-cover.png', label: 'Hades' });
    expect(picture(first.container)?.getAttribute('src')).toBe('game-cover.png');

    const same = renderDom(Artwork, { src: 'cover.png', fallback: 'cover.png', label: 'Hades', seed: 'g1' });
    await fireEvent.error(picture(same.container) as HTMLImageElement);
    expect(picture(same.container)).toBeNull();
    expect(generated(same.container)).not.toBeNull();
  });

  it('tries a new cover again after an earlier one failed', async () => {
    const { container, rerender } = renderDom(Artwork, { src: 'old.png', label: 'Hades' });
    await fireEvent.error(picture(container) as HTMLImageElement);
    expect(picture(container)).toBeNull();

    await rerender({ src: 'new.png', label: 'Hades' });

    expect(picture(container)?.getAttribute('src')).toBe('new.png');
  });

  it('draws the same art for the same game, seeded by its id over its name', () => {
    const shapes = (html: string) => html.replace(/id="[^"]*"|url\(#[^)]*\)/g, '');
    const a = renderDom(Artwork, { src: '', label: 'Same name', seed: 'g-1' }).container.innerHTML;
    const b = renderDom(Artwork, { src: '', label: 'Same name', seed: 'g-1' }).container.innerHTML;
    const c = renderDom(Artwork, { src: '', label: 'Same name', seed: 'g-2' }).container.innerHTML;
    expect(shapes(b)).toBe(shapes(a));
    expect(shapes(c)).not.toBe(shapes(a));
  });

  it('keeps its text alternative over the generated art: an image named alt, or nothing', () => {
    renderDom(Artwork, { src: '', alt: 'Celeste', seed: 'g-celeste' });
    expect(screen.getByRole('img', { name: 'Celeste' })).toBeTruthy();
  });
});

// Generated art stands for a game, and only a caller that knows which game gives the seed: a search
// hit or a screenshot that fails keeps the plain tile it always had.
describe('Artwork without a seed', () => {
  it('draws no generated art: the letters on a plain tile, or "?" with no name at all', () => {
    const named = renderDom(Artwork, { src: '', label: 'Hollow Knight' });
    expect(generated(named.container)).toBeNull();
    expect(named.container.textContent?.trim()).toBe('HK');

    const bare = renderDom(Artwork, { src: '', alt: '' });
    expect(generated(bare.container)).toBeNull();
    expect(bare.container.textContent?.trim()).toBe('?');
  });

  it('ends a failed cover and fallback on the plain tile, not on a landscape', async () => {
    const { container } = renderDom(Artwork, { src: 'shot.png', fallback: 'other.png', alt: '' });
    await fireEvent.error(picture(container) as HTMLImageElement);
    await fireEvent.error(picture(container) as HTMLImageElement);
    expect(picture(container)).toBeNull();
    expect(generated(container)).toBeNull();
    expect(container.textContent?.trim()).toBe('?');
  });

  it('treats an empty seed as none', () => {
    const { container } = renderDom(Artwork, { src: '', label: 'Hades', seed: '' });
    expect(generated(container)).toBeNull();
  });
});

// A caller that draws a stored picture small says how wide, in CSS px at interface scale 100 %; the
// picture is then asked at the kept width that covers it on this screen (lib/library/artWidth.ts).
describe('Artwork at the width it is drawn', () => {
  const ratio = Object.getOwnPropertyDescriptor(window, 'devicePixelRatio');
  afterEach(() => {
    if (ratio) Object.defineProperty(window, 'devicePixelRatio', ratio);
    document.documentElement.style.removeProperty('--ui-scale');
  });
  const screenAt = (dpr: number, scale?: number) => {
    Object.defineProperty(window, 'devicePixelRatio', { configurable: true, value: dpr });
    if (scale) document.documentElement.style.setProperty('--ui-scale', String(scale));
  };

  it('waits for the drawn width on flexible cards and counts the interface scale just once', async () => {
    screenAt(2, 1.25);
    let resize!: (w: number) => void;
    const disconnect = vi.fn();
    vi.stubGlobal('ResizeObserver', class {
      constructor(private callback: (entries: { contentRect: { width: number } }[]) => void) {}
      observe() { resize = (width) => this.callback([{ contentRect: { width } }]); }
      disconnect = disconnect;
    });
    try {
      const src = '/media/games/g1/hero.jpg';
      const { container, unmount } = renderDom(Artwork, { src, width: 'auto' });
      const url = () => picture(container)?.getAttribute('src');
      expect(url()).toBeUndefined();
      resize(300);
      await vi.waitFor(() => expect(url()).toBe(src + '?w=640'));
      resize(192.2);
      await vi.waitFor(() => expect(url()).toBe(src + '?w=640'));
      resize(192);
      await vi.waitFor(() => expect(url()).toBe(src + '?w=384'));
      resize(500);
      await vi.waitFor(() => expect(url()).toBe(src));
      unmount();
      expect(disconnect).toHaveBeenCalledOnce();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('updates mounted pictures on each density and interface scale change, sharing the listener', async () => {
    const events: EventTarget[] = [];
    const matchMedia = vi.fn(() => {
      const target = new EventTarget();
      vi.spyOn(target, 'removeEventListener');
      events.push(target);
      return target;
    });
    vi.stubGlobal('matchMedia', matchMedia);
    try {
      screenAt(1, 1);
      const src = '/media/games/g1/hero.jpg';
      const first = renderDom(Artwork, { src, width: 104 });
      const other = renderDom(Artwork, { src, width: 180 });
      const url = () => picture(first.container)?.getAttribute('src');
      expect(url()).toBe(src + '?w=128');
      expect(matchMedia).toHaveBeenCalledTimes(1);
      expect(matchMedia).toHaveBeenLastCalledWith('(resolution: 1dppx)');

      screenAt(2);
      events[0].dispatchEvent(new Event('change'));
      await vi.waitFor(() => expect(url()).toBe(src + '?w=256'));
      expect(picture(other.container)?.getAttribute('src')).toBe(src + '?w=384');
      expect(matchMedia).toHaveBeenLastCalledWith('(resolution: 2dppx)');
      expect(events[0].removeEventListener).toHaveBeenCalledTimes(1);

      screenAt(2, 1.25);
      await vi.waitFor(() => expect(url()).toBe(src + '?w=384'));
      expect(matchMedia).toHaveBeenCalledTimes(2);
      other.unmount();
      screenAt(1);
      // A WebView can cross displays without a resize or media query event.
      checkArtDensity();
      checkArtDensity();
      await vi.waitFor(() => expect(url()).toBe(src + '?w=256'));
      expect(matchMedia).toHaveBeenCalledTimes(3);
      first.unmount();
      await vi.waitFor(() => expect(events[2].removeEventListener).toHaveBeenCalledTimes(1));
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('asks for the stored picture and its fallback at the width that covers the drawn one', async () => {
    screenAt(2);
    const { container } = renderDom(Artwork, {
      src: '/media/games/g1/hero.jpg',
      fallback: '/media/games/g1/cover.jpg',
      width: 104,
      label: 'Hades',
      seed: 'g1',
    });
    expect(picture(container)?.getAttribute('src')).toBe('/media/games/g1/hero.jpg?w=256');

    await fireEvent.error(picture(container) as HTMLImageElement);
    expect(picture(container)?.getAttribute('src')).toBe('/media/games/g1/cover.jpg?w=256');
  });

  it('counts the interface scale and the screen density', () => {
    screenAt(1, 1.25);
    const { container } = renderDom(Artwork, { src: '/media/games/g1/hero.jpg', width: 104 });
    expect(picture(container)?.getAttribute('src')).toBe('/media/games/g1/hero.jpg?w=256');

    screenAt(2, 1.25);
    const dense = renderDom(Artwork, { src: '/media/games/g1/hero.jpg', width: 104 });
    expect(picture(dense.container)?.getAttribute('src')).toBe('/media/games/g1/hero.jpg?w=384');
  });

  it('keeps the full picture without a width, and a remote picture as it is', () => {
    screenAt(2);
    const full = renderDom(Artwork, { src: '/media/games/g1/hero.jpg' });
    expect(picture(full.container)?.getAttribute('src')).toBe('/media/games/g1/hero.jpg');

    const remote = renderDom(Artwork, { src: 'https://cdn.example/cover.jpg', width: 36 });
    expect(picture(remote.container)?.getAttribute('src')).toBe('https://cdn.example/cover.jpg');
  });

  it('draws the generated art for a picture the art store does not hold yet', () => {
    screenAt(2);
    const { container } = renderDom(Artwork, { src: undefined as unknown as string, width: 104, label: 'Hades', seed: 'g1' });
    expect(picture(container)).toBeNull();
    expect(generated(container)).not.toBeNull();
  });
});
