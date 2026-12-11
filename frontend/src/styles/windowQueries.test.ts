import { describe, expect, it } from 'vitest';
import { fs, read, SCALES, SRC, windowFloorAt } from '../lib/testing/shellGeometry';

/**
 * No window query under the shell's floor. The window's least size follows the interface scale
 * (stores/settings.ts): at the least scale, 0.9, the floor is 864 × 540 px. A window is smaller only
 * on a screen whose work area is under the floor (the minimum is capped by it), and there the shell
 * does not reflow, its edge is cut: a `@media (max-width | max-height)` under the floor styles a
 * layout that is never whole and only misleads the reader. The browser preview (`?server`) is a
 * development tool, not a target. A `@container` query asks a box, not the window, and stays. Big
 * Picture is out of this guard: it runs full screen with its own steps and is not changed by the
 * narrow-window work.
 */

const BIG_PICTURE = [/^lib\/bigpicture\//, /^lib\/components\/BigPictureShell\.svelte$/];

const least = SCALES.map((scale) => windowFloorAt(scale)).reduce((a, b) => ({ width: Math.min(a.width, b.width), height: Math.min(a.height, b.height) }));

const files = fs
  .readdirSync(SRC, { recursive: true })
  .map((path) => path.replaceAll('\\', '/'))
  .filter((path) => /\.(svelte|css)$/.test(path) && !BIG_PICTURE.some((re) => re.test(path)));

/** Every `@media` prelude of a file, without comments, with the line it starts on. */
function mediaQueries(path: string): { line: number; query: string }[] {
  const text = read(path).replace(/\/\*[\s\S]*?\*\//g, (comment) => comment.replace(/[^\n]/g, ' '));
  return [...text.matchAll(/@media([^{]*)\{/g)].map((m) => ({ line: text.slice(0, m.index).split('\n').length, query: m[1].trim() }));
}

/**
 * The upper bounds a media query puts on the window: `max-width: 700px` and the range forms
 * `width < 700px`, `width <= 700px`, `700px > width`, `700px >= width` (the same for height).
 */
function upperBounds(query: string): { feature: string; value: number; unit: string }[] {
  const forms = [
    /(?<![\w-])max-(width|height)\s*:\s*(?<value>[\d.]+)(?<unit>[a-z%]+)/g,
    /(?<![\w-])(width|height)\s*<=?\s*(?<value>[\d.]+)(?<unit>[a-z%]+)/g,
    /(?<value>[\d.]+)(?<unit>[a-z%]+)\s*>=?\s*(width|height)(?![\w-])/g,
  ];
  return forms.flatMap((form) =>
    [...query.matchAll(form)].map((m) => ({
      feature: m.slice(1).find((group) => group === 'width' || group === 'height') as string,
      value: Number(m.groups?.value),
      unit: m.groups?.unit as string,
    })),
  );
}

describe('window queries', () => {
  it.each([
    ['(max-width: 700px)', [['width', 700]]],
    ['(width < 700px)', [['width', 700]]],
    ['(width <= 700px)', [['width', 700]]],
    ['(height < 500px)', [['height', 500]]],
    ['(height <= 500px)', [['height', 500]]],
    ['(700px > width)', [['width', 700]]],
    ['(500px >= height)', [['height', 500]]],
    ['(400px < width < 700px)', [['width', 700]]],
    ['(min-width: 700px) and (min-device-height: 100px)', []],
    ['(width > 700px)', []],
  ])('reads the upper bound of %s', (query, bounds) => {
    expect(upperBounds(query).map(({ feature, value }) => [feature, value])).toEqual(bounds);
  });

  it('reads the whole source tree, Big Picture aside', () => {
    expect(least).toEqual({ width: 864, height: 540 });
    expect(files.length).toBeGreaterThan(300);
    expect(files).toContain('lib/components/AppShell.svelte');
    expect(files).toContain('styles/global.css');
    expect(files.filter((path) => path.includes('bigpicture'))).toEqual([]);
  });

  it(`holds none under the least window any scale allows (${least.width} × ${least.height} px)`, () => {
    const dead: string[] = [];
    for (const path of files) {
      for (const { line, query } of mediaQueries(path)) {
        for (const { feature, value, unit } of upperBounds(query)) {
          expect(unit, `${path}:${line} ${query}`).toBe('px');
          const floor = feature === 'width' ? least.width : least.height;
          if (Number(value) < floor) dead.push(`${path}:${line} ${query}`);
        }
      }
    }
    expect(dead).toEqual([]);
  });
});
