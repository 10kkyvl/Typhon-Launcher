import { describe, expect, it } from 'vitest';
import * as geometry from '../../lib/testing/shellGeometry';

/**
 * The catalog in the smallest window the launcher allows (960 × 600 CSS px, main.go) and up. Below
 * 1140 px the sidebar is a rail, so at 960 px the page's content is 88.8rem and its row inside the
 * page's side padding 82.4rem. Widths are read from the styles, in rem at the default interface scale
 * (1rem = 10px); windows in px. jsdom lays nothing out: this is a tripwire, the frame is for a browser.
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

/** Every `@media` and `@container` block of a stylesheet: its query and its rules. */
function blocks(css: string): { query: string; rules: string }[] {
  return [...css.matchAll(/@(?:media|container)([^{]*)\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)].map(([, query, rules]) => ({
    query: query.trim(),
    rules,
  }));
}

const tokens = read('styles/tokens.css');
const shell = read('styles/shell.css');
const appShell = read('lib/components/AppShell.svelte');
const toolbar = style(read('routes/catalog/CatalogToolbar.svelte'));
const toolbarMarkup = read('routes/catalog/CatalogToolbar.svelte');
const results = style(read('routes/catalog/CatalogResults.svelte'));
const shelf = style(read('lib/components/RecommendationShelf.svelte'));

const vars: Record<string, string> = {};
for (const name of ['--space-3', '--space-5', '--page-x', '--sidebar-w', '--island-gap']) vars[name] = declared(tokens, name);
vars['--sidebar-rail-w'] = declared(shell, '--sidebar-rail-w');
const len = (expr: string) => rem(expr, vars);

const sidebarNow = {
  expanded: len(declared(appShell, '--sidebar-now')),
  rail: len(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? ''),
};
/** The page's row in a window of `px`: the window less the sidebar and its gap, less the page's side padding. */
const inner = (px: number) => px / 10 - (px <= 1140 ? sidebarNow.rail : sidebarNow.expanded) - 2 * len('var(--page-x)');
// The narrowest rows at 960 px and up: the floor, and just past the rail's step, where the sidebar opens.
const NARROWEST = [FLOOR.width, 1140, 1141];

describe('the catalog at the smallest window', () => {
  it('reads a sane geometry', () => {
    expect(sidebarNow.rail).toBeCloseTo(7.2);
    expect(inner(960)).toBeCloseTo(82.4);
    expect(inner(1141)).toBeCloseTo(83.7);
  });

  it('holds no width or height query that a window of the launcher never reaches', () => {
    const files = fs
      .readdirSync(new URL('routes/catalog/', SRC))
      .filter((name) => name.endsWith('.svelte'))
      .map((name) => `routes/catalog/${name}`);
    expect(files).toEqual(['routes/catalog/Catalog.svelte', 'routes/catalog/CatalogNotes.svelte', 'routes/catalog/CatalogResults.svelte', 'routes/catalog/CatalogToolbar.svelte']);
    for (const path of [...files, 'lib/components/RecommendationShelf.svelte']) {
      for (const { query } of blocks(style(read(path)))) {
        const below = /max-width: (\d+)px/.exec(query)?.[1];
        const shorter = /max-height: (\d+)px/.exec(query)?.[1];
        if (below) expect(Number(below), `${path} ${query}`).toBeGreaterThanOrEqual(FLOOR.width);
        if (shorter) expect(Number(shorter), `${path} ${query}`).toBeGreaterThanOrEqual(FLOOR.height);
      }
    }
  });

  const narrowGrid = blocks(results).find((b) => b.query === 'page (width <= 116rem)')?.rules ?? '';
  const cardMin = len(/minmax\(([\d.]+rem), 1fr\)/.exec(declared(body(narrowGrid, '.grid'), 'grid-template-columns'))?.[1] ?? '');
  const gridGap = len(declared(body(results, '.grid'), 'gap').split(/\s+/).at(-1) ?? '');

  it('gives the results grid five columns of at least its narrowest card at 960 px', () => {
    expect(declared(body(narrowGrid, '.grid'), 'grid-template-columns')).toMatch(/^repeat\(auto-fill, minmax\([\d.]+rem, 1fr\)\)$/);
    const columns = Math.floor((inner(FLOOR.width) + gridGap) / (cardMin + gridGap));
    expect(columns).toBe(5);
    expect((inner(FLOOR.width) - (columns - 1) * gridGap) / columns).toBeCloseTo(14.88);
  });

  for (const px of NARROWEST) {
    it(`keeps the shelf's five picks at least as wide as the grid's narrowest card at ${px} px`, () => {
      expect(declared(body(shelf, '.picks'), 'grid-template-columns')).toBe('repeat(5, minmax(0, 1fr))');
      const gap = len(declared(body(shelf, '.picks'), 'gap'));
      const pick = (inner(px) - 4 * gap) / 5;
      expect(pick, `pick ${pick.toFixed(2)}rem`).toBeGreaterThanOrEqual(cardMin);
    });
  }

  it('wraps the toolbar row, and its widest fixed control and the search at their least fit the row at 960 px', () => {
    const row = body(toolbar, '.toolbar-row');
    expect(declared(row, 'flex-wrap')).toBe('wrap');
    expect(declared(/\.controls,\s*\.chips \{([^}]*)\}/.exec(toolbar)?.[1] ?? '', 'flex-wrap')).toBe('wrap');
    const edge = len(/^(\S+) solid/.exec(declared(row, 'border'))?.[1] ?? 'none');
    const room = inner(FLOOR.width) - 2 * len(declared(row, 'padding')) - 2 * edge;
    expect(room).toBeCloseTo(79.8);
    const selects = [...toolbarMarkup.matchAll(/<Select [^>]*?width="([\d.]+rem)"/g)].map((m) => len(m[1]));
    expect(selects).toEqual([20, 13]);
    expect(Math.max(...selects)).toBeLessThanOrEqual(room);
    expect(len(declared(body(toolbar, '.search-wrap'), 'min-width'))).toBeLessThanOrEqual(room);
  });
});

// The 1400 px step is a container query on the page column (AppShell.svelte), in rem: at the default
// scale it switches at 1400 / 1401 px with the full sidebar, as the window query did, and covers every
// window with the rail, whose page is never wider than 106.8rem; at other scales it follows them.
describe('the 1400 px step, on the page column', () => {
  const STEP = 'page (width <= 116rem)';
  it.each(['routes/catalog/CatalogResults.svelte'])('%s takes it there and holds no window query in its place', (path) => {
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
