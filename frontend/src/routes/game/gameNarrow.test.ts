import { describe, expect, it } from 'vitest';
import * as geometry from '../../lib/testing/shellGeometry';

/**
 * The game page in the smallest window the launcher allows (960 × 600 CSS px, main.go). Below 1140 px
 * the sidebar is a rail, so at 960 px the page's content is 88.8rem and its row inside the page's side
 * padding 82.4rem; below the title bar and the top bar 49.6rem of the 60rem stay for the page. Lengths
 * are read from the styles, in rem at the default interface scale (1rem = 10px); windows in px. jsdom
 * lays nothing out: this is a tripwire, the frame is for a browser.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string; readdirSync(path: URL): string[] };
const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
const SRC = new URL('../../', import.meta.url);
const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8');
const style = (source: string) => (/<style>([\s\S]*?)<\/style>/.exec(source)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');

const FLOOR = { width: 960, height: 600 };

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(css: string, selector: string): string {
  const rule = new RegExp(`(?:^|\\n|\\{)\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(css)?.[1];
  expect(rule, selector).toBeTypeOf('string');
  return rule as string;
}

/** Every `@media` and `@container` block of a stylesheet: its query and its rules. */
function blocks(css: string): { query: string; rules: string }[] {
  return [...css.matchAll(/@(?:media|container)([^{]*)\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)].map(([, query, rules]) => ({
    query: query.trim(),
    rules,
  }));
}

/** A declaration list's values split at the top level: `calc(-1 * x) 0` is two values. */
function values(value: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let current = '';
  for (const char of value) {
    if (char === '(') depth++;
    if (char === ')') depth--;
    if (/\s/.test(char) && depth === 0) {
      if (current) out.push(current);
      current = '';
    } else current += char;
  }
  if (current) out.push(current);
  return out;
}

function block(css: string, query: string): string {
  const found = blocks(css).find((b) => b.query === query);
  expect(found, query).toBeDefined();
  return found?.rules ?? '';
}

const tokens = read('styles/tokens.css');
const shell = read('styles/shell.css');
const global = read('styles/global.css');
const appShell = read('lib/components/AppShell.svelte');
const details = style(read('routes/game/GameDetails.svelte'));
const hero = style(read('routes/game/GamePageHero.svelte'));
const actions = style(read('routes/game/GameActions.svelte'));
const lead = read('routes/game/LeadAction.svelte');
const button = style(read('lib/components/Button.svelte'));
const shots = style(read('routes/game/GameShots.svelte'));
const screenshots = style(read('routes/game/GameScreenshots.svelte'));

const vars: Record<string, string> = {};
for (const name of ['--space-3', '--space-4', '--space-5', '--space-6', '--space-8', '--space-10', '--space-12', '--page-x', '--sidebar-w', '--island-gap',
  '--topbar-h', '--font-xs', '--font-sm', '--control-lg', '--copy-fade-x']) vars[name] = declared(tokens, name);
for (const name of ['--sidebar-rail-w', '--titlebar-h', '--stage-foot']) vars[name] = declared(shell, name);

/**
 * rem of a length in a window of the given size: rem, px (10px to the rem), vw, vh, var() references,
 * calc() with + - * and max(), min(), clamp().
 */
function rem(expr: string, win = FLOOR): number {
  const js = expr
    .replace(/var\((--[\w-]+)\)/g, (_, name: string) => {
      expect(vars[name], name).toBeTypeOf('string');
      return `(${rem(vars[name], win)})`;
    })
    .replace(/calc\(/g, '(')
    .replace(/max\(/g, 'M(')
    .replace(/min\(/g, 'm(')
    .replace(/clamp\(/g, 'C(')
    .replace(/(\d*\.?\d+)vw/g, (_, n: string) => `(${n} * ${win.width} / 1000)`)
    .replace(/(\d*\.?\d+)vh/g, (_, n: string) => `(${n} * ${win.height} / 1000)`)
    .replace(/(\d*\.?\d+)rem/g, '$1')
    .replace(/(\d*\.?\d+)px/g, '($1 / 10)');
  expect(js).toMatch(/^[\d.\s()+\-*/,MmC]+$/);
  const clamp = (low: number, value: number, high: number) => Math.min(Math.max(low, value), high);
  return Function('M', 'm', 'C', `return ${js}`)(Math.max, Math.min, clamp) as number;
}

const sidebarNow = {
  expanded: rem(declared(appShell, '--sidebar-now')),
  rail: rem(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? ''),
};
/** The page's scroller in a window of `px` wide: the window less the sidebar and its gap. */
const content = (px: number) => px / 10 - (px <= 1140 ? sidebarNow.rail : sidebarNow.expanded);
/** The page's row: the scroller less the page's side padding. */
const inner = (px: number) => content(px) - 2 * rem('var(--page-x)');
/** What the page's scroller shows of a window `px` high: below the title bar and the top bar. */
const visible = (px: number) => px / 10 - rem('var(--titlebar-h)') - rem('var(--topbar-h)');

describe('the game page at the smallest window', () => {
  it('reads a sane geometry', () => {
    expect(sidebarNow.rail).toBeCloseTo(7.2);
    expect(content(FLOOR.width)).toBeCloseTo(88.8);
    expect(inner(FLOOR.width)).toBeCloseTo(82.4);
    expect(visible(FLOOR.height)).toBeCloseTo(49.6);
  });

  it('holds no width or height query that a window of the launcher never reaches', () => {
    const files = fs
      .readdirSync(new URL('routes/game/', SRC))
      .filter((name) => name.endsWith('.svelte'))
      .map((name) => `routes/game/${name}`);
    expect(files).toHaveLength(18);
    for (const path of [...files, 'lib/components/GameHero.svelte']) {
      for (const { query } of blocks(style(read(path)))) {
        const below = /max-width: (\d+)px/.exec(query)?.[1];
        const shorter = /max-height: (\d+)px/.exec(query)?.[1];
        if (below) expect(Number(below), `${path} ${query}`).toBeGreaterThanOrEqual(FLOOR.width);
        if (shorter) expect(Number(shorter), `${path} ${query}`).toBeGreaterThanOrEqual(FLOOR.height);
      }
    }
  });

  describe('across', () => {
    const narrow = () => block(details, 'page (width <= 116rem)');

    it('drops the side column’s fixed 30rem track at 1400 px and below, so at 960 px the page is one column', () => {
      expect(declared(body(details, '.body'), 'grid-template-columns')).toBe('minmax(0, 1fr) 30rem');
      expect(declared(body(narrow(), '.body'), 'grid-template-columns')).toBe('minmax(0, 1fr)');
    });

    it('sets the side’s blocks two to a row at 960 px, each wrapping to its own row before it would shrink under its basis', () => {
      expect(declared(body(narrow(), '.side'), 'flex-wrap')).toBe('wrap');
      const basis = rem(/^1 1 (\S+)$/.exec(declared(body(narrow(), '.side > :global(*)'), 'flex'))?.[1] ?? '');
      const gap = rem(declared(body(narrow(), '.side'), 'gap'));
      const perRow = Math.floor((inner(FLOOR.width) + gap) / (basis + gap));
      expect(perRow).toBe(2);
      expect((inner(FLOOR.width) - gap) / 2).toBeCloseTo(39.6);
    });

    it('keeps the words on the stage inside the row; only the tail of their plate passes the scroller, which clips it', () => {
      const words = rem(declared(body(hero, '.words.stage-copy'), 'max-width'));
      expect(declared(body(hero, '.hero'), 'padding')).toBe('var(--space-4) var(--page-inset) var(--space-5)');
      // --page-inset is the page's side padding while the page is narrower than --page-max.
      const inset = rem('var(--page-x)');
      expect(inset + words).toBeLessThanOrEqual(content(FLOOR.width) - inset);
      const plate = body(global, '.stage-copy::before');
      expect(values(declared(plate, 'inset'))[1]).toBe('calc(-1 * var(--copy-fade-x))');
      const past = inset + words + rem('var(--copy-fade-x)') - content(FLOOR.width);
      expect(past).toBeCloseTo(2.4);
      // What is cut lies in the plate's last stretch, from its faintest stop to nothing.
      const faint = Number(/var\(--mask-some\) calc\(100% - var\(--copy-fade-x\) \* ([\d.]+)\)/.exec(declared(plate, '--copy-across'))?.[1]);
      expect(past).toBeLessThanOrEqual(faint * rem('var(--copy-fade-x)'));
      expect(declared(body(appShell, '.content'), 'overflow-x')).toBe('hidden');
    });

    it('wraps the action row, whose widest control is narrower than the words', () => {
      expect(declared(body(actions, '.cta'), 'flex-wrap')).toBe('wrap');
      const play = rem(/minWidth="([\d.]+rem)"/.exec(lead)?.[1] ?? '');
      expect(play).toBeLessThanOrEqual(rem(declared(body(hero, '.words.stage-copy'), 'max-width')));
    });

    it('lays the store’s pictures two to a row and the player’s own at 24rem or more at 960 px', () => {
      const twoUp = /\.shots,\s*\.shots\.featured \{([^}]*)\}/.exec(block(shots, '(max-width: 1200px)'))?.[1] ?? '';
      expect(declared(twoUp, 'grid-template-columns')).toBe('repeat(2, minmax(0, 1fr))');
      const grid = body(screenshots, '.grid');
      const least = rem(/minmax\(([\d.]+rem), 1fr\)/.exec(declared(grid, 'grid-template-columns'))?.[1] ?? '');
      const gap = rem(declared(grid, 'gap'));
      expect(Math.floor((inner(FLOOR.width) + gap) / (least + gap))).toBe(3);
    });
  });

  describe('down', () => {
    const pad = declared(body(hero, '.hero'), 'padding').split(/\s+/);
    const padTop = rem(pad[0]);
    const padBottom = rem(pad[2]);
    const line = (font: string) => rem(font) * 1.5;
    const title = body(hero, '.title');
    const titleLine = rem(declared(title, 'font-size')) * Number(declared(title, 'line-height'));
    const state = body(hero, '.state');
    const stateRow = rem(declared(state, 'min-height'));
    const stateGap = rem(declared(state, 'gap'));
    // `.metaline` also shares a rule with `.state` and `.title` for its entrance; its own rule comes after.
    const metaline = /\n\s*\.metaline \{([^}]*)\}(?![\s\S]*\n\s*\.metaline \{)/.exec(hero)?.[1] ?? '';
    const cta = body(actions, '.cta');
    const row = rem(declared(body(button, '.lg'), 'height'));
    const rowGap = rem(declared(cta, 'gap'));

    // The words from the badges to the first row of actions, where Play stands; the rows after it.
    const ident = (titleLines: number, stateRows: number) =>
      stateRows * stateRow + (stateRows - 1) * stateGap + rem(declared(state, 'margin-bottom')) +
      titleLines * titleLine +
      rem(declared(metaline, 'margin-top')) + line('var(--font-sm)') +
      rem(declared(cta, 'margin-top')) + row;
    const after = (ctaRows: number) => (ctaRows - 1) * (rowGap + row);
    const crumb = line('var(--font-xs)');

    /** Where Play's foot stands below the scroller's top: the words stand at the header's foot, the header at least its least height. */
    function playFoot(least: number, before: number, ctaRows: number): number {
      const height = Math.max(least, padTop + before + after(ctaRows) + padBottom);
      return height - padBottom - after(ctaRows);
    }

    const cases = [
      { titleLines: 1, stateRows: 1, ctaRows: 1 },
      { titleLines: 3, stateRows: 2, ctaRows: 2 },
    ];

    it('reads the header’s rows', () => {
      expect(padTop).toBeCloseTo(1.6);
      expect(padBottom).toBeCloseTo(2);
      expect(titleLine).toBeCloseTo(3.436, 2);
      expect(row).toBeCloseTo(4.4);
    });

    for (const c of cases) {
      it(`shows the title and Play at 600 px on the stage: a ${c.titleLines}-line title, ${c.stateRows} row(s) of badges, ${c.ctaRows} row(s) of actions`, () => {
        const least = rem(declared(body(hero, '.hero.staged'), 'min-height'));
        expect(least).toBeCloseTo(28);
        const before = crumb + rem(declared(body(hero, '.stage-copy .breadcrumb'), 'margin-bottom')) + ident(c.titleLines, c.stateRows);
        const foot = playFoot(least, before, c.ctaRows);
        expect(foot, `Play's foot ${foot.toFixed(1)}rem`).toBeLessThanOrEqual(visible(FLOOR.height));
      });

      it(`shows the title and Play at 600 px beside the cover: a ${c.titleLines}-line title, ${c.stateRows} row(s) of badges, ${c.ctaRows} row(s) of actions`, () => {
        const narrow = block(hero, '(max-width: 1200px)');
        const least = rem(declared(body(hero, '.hero'), 'min-height'));
        expect(least).toBeCloseTo(24);
        const cover = (rem(declared(body(narrow, '.cover'), 'width')) * 4) / 3;
        // The cover and the words stand at the foot of their row, the breadcrumb at the header's top.
        const words = ident(c.titleLines, c.stateRows) + after(c.ctaRows);
        const before = crumb + rem(declared(body(narrow, '.hero'), 'gap')) + Math.max(cover, words) - after(c.ctaRows);
        const foot = playFoot(least, before, c.ctaRows);
        expect(foot, `Play's foot ${foot.toFixed(1)}rem`).toBeLessThanOrEqual(visible(FLOOR.height));
      });
    }
  });
});

// The 1400 px step is a container query on the page column (AppShell.svelte), in rem: at the default
// scale it switches at 1400 / 1401 px with the full sidebar, as the window query did, and covers every
// window with the rail, whose page is never wider than 106.8rem; at other scales it follows them.
describe('the 1400 px step, on the page column', () => {
  const STEP = 'page (width <= 116rem)';
  it.each(['routes/game/GameDetails.svelte', 'routes/game/GameShots.svelte'])('%s takes it there and holds no window query in its place', (path) => {
    const steps = geometry.blocks(geometry.style(geometry.read(path)));
    expect(steps.map((b) => b.query)).toContain(STEP);
    expect(steps.filter((b) => b.at === 'media' && /max-width: 1400px/.test(b.query))).toEqual([]);
  });

  it('switches where the window query did at the default scale, with either sidebar', () => {
    expect(geometry.widestWindow(STEP, 1, false)).toBe(1400);
    expect(geometry.widestWindow(STEP, 1, true)).toBeGreaterThanOrEqual(1140);
    expect(geometry.pageStepApplies(STEP, geometry.pageAt(1401))).toBe(false);
  });
});
