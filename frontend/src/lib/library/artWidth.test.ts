import { describe, expect, it } from 'vitest';
import { goSources } from '../testing/sources';
import { ART_WIDTHS, artAt } from './artWidth';

const hero = '/media/games/g1/hero.jpg';

describe('artAt: the stored picture at the width a screen draws it', () => {
  it('asks for the narrowest kept width that covers the drawn width at dpr 1', () => {
    expect(artAt(hero, 36, 1)).toBe(`${hero}?w=128`);
    expect(artAt(hero, 128, 1)).toBe(`${hero}?w=128`);
    expect(artAt(hero, 129, 1)).toBe(`${hero}?w=256`);
    expect(artAt(hero, 256, 1)).toBe(`${hero}?w=256`);
    expect(artAt(hero, 270, 1)).toBe(`${hero}?w=384`);
    expect(artAt(hero, 960, 1)).toBe(`${hero}?w=960`);
  });

  it('counts device pixels at dpr 2 and with the interface scale on top', () => {
    expect(artAt(hero, 36, 2)).toBe(`${hero}?w=128`);
    expect(artAt(hero, 64, 2)).toBe(`${hero}?w=128`);
    expect(artAt(hero, 65, 2)).toBe(`${hero}?w=256`);
    expect(artAt(hero, 104, 2)).toBe(`${hero}?w=256`);
    expect(artAt(hero, 270, 2)).toBe(`${hero}?w=640`);
    expect(artAt(hero, 480, 2)).toBe(`${hero}?w=960`);
    expect(artAt(hero, 104, 2 * 1.25)).toBe(`${hero}?w=384`);
  });

  it('keeps the full picture when it is drawn wider than the widest kept width', () => {
    expect(artAt(hero, 481, 2)).toBe(hero);
    expect(artAt(hero, 961, 1)).toBe(hero);
  });

  it('keeps the URL when no width is said or the width or density is not a size', () => {
    for (const width of [undefined, 0, -10, Number.NaN, Number.POSITIVE_INFINITY]) {
      expect(artAt(hero, width, 2)).toBe(hero);
    }
    for (const density of [0, -1, Number.NaN]) {
      expect(artAt(hero, 104, density)).toBe(`${hero}?w=128`);
    }
  });

  it('sizes private gallery thumbnails without rewriting signed or invalid screenshot URLs', () => {
    const url = '/screenshots/g1/shot%20%231.png';
    expect(artAt(url, 310, 1)).toBe(url + '?w=384');
    expect(artAt(url, 310, 2)).toBe(url + '?w=640');
    for (const value of [url + '?other', url + '#fragment', '/screenshots/g1/a.txt', '/screenshots/g1/sub/a.png']) {
      expect(artAt(value, 310, 1)).toBe(value);
    }
  });

  it("touches only the launcher's own stored pictures", () => {
    for (const url of [
      '',
      'https://images.igdb.com/igdb/image/upload/t_1080p/abc.jpg',
      'http://wails.localhost/media/games/g1/hero.jpg',
      'data:image/png;base64,AAAA',
      'blob:http://wails.localhost/123',
      'media/games/g1/hero.jpg',
      '/mediax/games/g1/hero.jpg',
      '/screenshots/one.png',
      `${hero}?w=640`,
      `${hero}#frag`,
    ]) {
      expect(artAt(url, 36, 2)).toBe(url);
    }
    for (const missing of [undefined, null]) {
      expect(artAt(missing as unknown as string, 36, 2)).toBe(missing);
    }
  });

  it('lists the widths Go keeps (internal/metadata/variants.go)', () => {
    const source = goSources['internal/metadata/variants.go'] ?? '';
    const list = /var variantWidths = \[\.\.\.\]int\{([^}]*)\}/.exec(source)?.[1];
    expect(list, 'variantWidths in variants.go').toBeTruthy();
    expect(list?.split(',').map((w) => Number(w.trim()))).toEqual([...ART_WIDTHS]);
  });
});
