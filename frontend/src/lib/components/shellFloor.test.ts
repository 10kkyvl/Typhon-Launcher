import { describe, expect, it } from 'vitest';
import { SEPARATOR, SIDEBAR_DEFAULT_ORDER } from '../theme/layout';

/**
 * The smallest window the launcher allows is 960 × 600 CSS px (main.go). The shell holds there by its
 * styles alone, and jsdom applies no media query, so these read the styles and do the arithmetic at the
 * default interface scale (1rem = 10px). What it looks like is for a real browser.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string };
const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
const SRC = new URL('../../', import.meta.url);
const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8');

const FLOOR = { width: 960, height: 600 };

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(source: string, selector: string): string {
  const rule = new RegExp(`\\n\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(source)?.[1];
  expect(rule, selector).toBeTypeOf('string');
  return rule as string;
}

function block(source: string, query: string): string {
  const at = source.indexOf(`@media ${query} {`);
  expect(at, query).toBeGreaterThan(-1);
  const end = source.indexOf('\n  }\n', at);
  return source.slice(at, end);
}

// rem of a length made of rem, px (10px to the rem), var() references and calc() with + - *.
function rem(expr: string, vars: Record<string, string>): number {
  const js = expr
    .replace(/var\((--[\w-]+)\)/g, (_, name: string) => {
      expect(vars[name], name).toBeTypeOf('string');
      return `(${rem(vars[name], vars)})`;
    })
    .replace(/calc\(/g, '(')
    .replace(/(\d*\.?\d+)rem/g, '$1')
    .replace(/(\d*\.?\d+)px/g, '($1 / 10)');
  expect(js).toMatch(/^[\d.\s()+\-*/]+$/);
  return Function(`return ${js}`)() as number;
}

const tokens = read('styles/tokens.css');
const shell = read('styles/shell.css');
const appShell = read('lib/components/AppShell.svelte');
const sidebar = read('lib/components/Sidebar.svelte');
const status = read('lib/components/SidebarStatus.svelte');
const logoMark = read('lib/components/LogoMark.svelte');
const betaBadge = read('lib/components/BetaBadge.svelte');

const vars: Record<string, string> = {};
for (const name of ['--space-1', '--space-2', '--space-3', '--space-6', '--space-8', '--island-gap']) vars[name] = declared(tokens, name);
for (const name of ['--titlebar-h', '--activity-zone-h']) vars[name] = declared(shell, name);
const len = (expr: string) => rem(expr, vars);
// The four sides of a `padding` shorthand, in rem.
const sides = (value: string) => {
  const [top, right = top, bottom = top] = value.split(/\s+/).map(len);
  return { top, right, bottom };
};

describe('the shell at the smallest window', () => {
  it('lets the shell be as narrow as the window: its own floor is 960 px at the default scale', () => {
    expect(len(declared(body(appShell, '.shell'), 'min-width')) * 10).toBe(FLOOR.width);
  });
});

describe('the sidebar in a short window', () => {
  const RAIL = '(max-width: 1140px)';
  const SHORT = '(max-height: 749px)';
  const rail = block(sidebar, RAIL);
  const railStatus = block(status, RAIL);

  const island = body(sidebar, '.sidebar');
  const pad = sides(declared(island, 'padding'));
  const edge = len(/^(\S+) solid/.exec(declared(island, 'border'))?.[1] ?? 'none');
  // What the island holds inside its padding in a window of the given height.
  const inside = (height: number) => height / 10 - len('var(--titlebar-h)') - 2 * len('var(--island-gap)') - pad.top - pad.bottom - 2 * edge;

  const item = len(declared(body(sidebar, '.nav-item'), 'height'));
  const itemGap = len(declared(body(sidebar, '.group'), 'gap'));
  const navGap = len(declared(body(sidebar, 'nav'), 'gap'));
  const separator = len(/^(\S+) solid/.exec(declared(body(sidebar, '.separator'), 'border-top'))?.[1] ?? 'none');
  const bottom = body(sidebar, '.bottom');
  const bottomGap = len(declared(bottom, 'gap'));
  const bottomMargin = len(declared(bottom, 'margin-top'));
  const zone = len(declared(body(sidebar, '.activity-zone'), 'height'));

  // The default list without the LAN item (it shows only while LAN sharing is on): two groups.
  const groups = SIDEBAR_DEFAULT_ORDER.filter((id) => id !== 'lan')
    .join(' ')
    .split(SEPARATOR)
    .map((group) => group.trim().split(/\s+/).length);
  const nav = groups.reduce((sum, n) => sum + n * item + (n - 1) * itemGap, 0) + (groups.length - 1) * (2 * navGap + separator);
  // Support and Settings; the showcase joins them in a development build.
  const foot = (items: number) => bottomMargin + items * item + (items - 1) * bottomGap;

  const mark = len(declared(body(logoMark, '.mark'), 'height'));
  const badge = len(declared(body(betaBadge, '.badge'), 'line-height'));
  const railLogo = body(rail, '.logo');
  // The rail's brand at its tallest (the beta badge under the mark) and at its least.
  const railBrand = (beta: boolean) =>
    sides(declared(railLogo, 'padding')).top + mark + (beta ? len(declared(railLogo, 'gap')) + badge : 0) + len(declared(railLogo, 'margin-bottom'));
  const statusRow = body(status, '.status');
  const statusTop = len(declared(statusRow, 'margin-top'));
  // The rail stacks the cloud and the update line; at its tallest both are buttons.
  const railStatusMax = statusTop + 2 * len(declared(body(status, 'button.item'), 'min-height')) + len(declared(body(railStatus, '.status'), 'gap'));

  it(`cannot show every destination at ${FLOOR.height} px without smaller hit areas, so the list scrolls`, () => {
    expect(groups).toEqual([6, 4]);
    const hitAreas = (groups[0] + groups[1] + 2) * item + zone;
    // Even with no gap, no brand and no status line, the items and the activity zone do not fit.
    expect(hitAreas).toBeGreaterThan(inside(FLOOR.height));
  });

  it(`keeps the brand, the foot, the activity zone and the status line whole at ${FLOOR.height} px, with room for the list`, () => {
    const fixed = railBrand(true) + foot(3) + zone + railStatusMax;
    expect(inside(FLOOR.height) - fixed).toBeGreaterThanOrEqual(3 * item);
  });

  it('the step sits under the old floor (750 px): at 750 px and more nothing changes', () => {
    expect(sidebar).toContain(`@media ${SHORT} {`);
    expect(Number(/max-height: (\d+)px/.exec(SHORT)?.[1])).toBeLessThan(750);
  });

  it('at the step’s own edge the default list still runs past the island, at its least', () => {
    const least = railBrand(false) + nav + foot(2) + zone + statusTop;
    expect(least).toBeGreaterThan(inside(749));
  });

  describe('below the step, the list says that it goes on', () => {
    const short = () => block(sidebar, SHORT);
    const list = () => body(short(), 'nav');
    const fade = () => declared(list(), '--nav-fade');
    const stops = (mask: string) => mask.replaceAll(/\s+/g, ' ');

    it('fades both ends of its view over a token length', () => {
      expect(fade()).toMatch(/^var\(--space-\d+\)$/);
      for (const prop of ['mask-image', '-webkit-mask-image']) {
        const mask = stops(declared(list(), prop));
        expect(mask, prop).toMatch(/^linear-gradient\(180deg, transparent 0, /);
        expect(mask, prop).toContain('var(--mask-solid) var(--nav-fade), var(--mask-solid) calc(100% - var(--nav-fade))');
        expect(mask, prop).toMatch(/, transparent 100%\)$/);
      }
    });

    it('the top fade lies over the brand’s empty margin, rail or full width: at rest nothing moves or dims', () => {
      expect(declared(list(), 'margin-top')).toBe('calc(-1 * var(--nav-fade))');
      expect(len(fade())).toBeLessThanOrEqual(len(declared(railLogo, 'margin-bottom')));
      expect(len(fade())).toBeLessThanOrEqual(len(declared(body(sidebar, '.logo'), 'margin-bottom')));
    });

    it('the last item scrolls clear of the bottom fade, and a focused one is kept clear of both', () => {
      expect(declared(list(), 'padding-bottom')).toBe('var(--nav-fade)');
      expect(declared(list(), 'scroll-padding-block')).toBe('var(--nav-fade)');
    });

    it('changes only the list: the hit areas keep their size', () => {
      const inner = short().slice(short().indexOf('{') + 1);
      expect([...inner.matchAll(/\n\s*([^\n{]+) \{/g)].map((m) => m[1])).toEqual(['nav']);
      expect(inner).not.toMatch(/height\s*:/);
    });
  });
});
