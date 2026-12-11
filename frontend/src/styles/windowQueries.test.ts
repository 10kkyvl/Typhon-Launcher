import { describe, expect, it } from 'vitest';
import { fs, read, SCALES, SRC, windowFloorAt } from '../lib/testing/shellGeometry';

/**
 * No window query that no window of the launcher reaches. The window's least size follows the
 * interface scale (stores/settings.ts): at the least scale, 0.9, it is 864 × 540 px, and no window is
 * smaller, so a `@media (max-width | max-height)` under that never applies and only misleads the
 * reader. The browser preview (`?server`) is a development tool, not a target. A `@container` query
 * asks a box, not the window, and stays. Big Picture is out of this guard: it runs full screen with
 * its own steps and is not changed by the narrow-window work.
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

describe('window queries', () => {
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
        for (const [, feature, value, unit] of query.matchAll(/max-(width|height)\s*:\s*([\d.]+)(\w+)/g)) {
          expect(unit, `${path}:${line} ${query}`).toBe('px');
          const floor = feature === 'width' ? least.width : least.height;
          if (Number(value) < floor) dead.push(`${path}:${line} ${query}`);
        }
      }
    }
    expect(dead).toEqual([]);
  });
});
