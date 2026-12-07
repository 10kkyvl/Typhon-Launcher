import { describe, expect, it } from 'vitest';
import * as geometry from '../../lib/testing/shellGeometry';
import { en } from '../../lib/i18n/catalog/en';
import { ru, type MessageKey } from '../../lib/i18n/catalog/ru';

/**
 * The Installed screen in a window from 960 px up to the old 1100 px floor, which it holds with the
 * rules it already has: the list row drops its status column at 1400 px and below, which leaves the
 * title and the path about 30 rem at 960 px beside the actions (the path wraps, it is never cut); the
 * grid keeps five columns; the toolbar's controls are the header's own items and wrap under the title
 * one by one. Widths are read from the styles, in rem at the default interface scale (1rem = 10px);
 * windows in px. A button's width is estimated from its longest label in ru and en at 0.6em a letter,
 * above the average of the interface font. jsdom lays nothing out: this is a tripwire, the frame is for
 * a browser.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string };
const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
const SRC = new URL('../../', import.meta.url);
const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8');
const style = (source: string) => (/<style>([\s\S]*?)<\/style>/.exec(source)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(css: string, selector: string): string {
  const rule = new RegExp(`(?:^|\\n)\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(css)?.[1];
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

const sizeQueries = (css: string) => blocks(css).filter((b) => /width|height/.test(b.query)).map((b) => b.query);
const under = (css: string, query: string) => blocks(css).find((b) => b.query === query)?.rules ?? '';
const tracks = (value: string) => value.split(/\s+(?![^(]*\))/);

function letters(key: MessageKey): number {
  return Math.max(
    ...[ru[key], en[key]].map((text) => {
      expect(text, key).toBeTypeOf('string');
      return (text as string).length;
    }),
  );
}

describe('the Installed screen from 960 px up to the old 1100 px floor', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const global = read('styles/global.css');
  const appShell = read('lib/components/AppShell.svelte');
  const pageHeader = style(read('lib/components/PageHeader.svelte'));
  const button = style(read('lib/components/Button.svelte'));
  const iconButton = style(read('lib/components/IconButton.svelte'));
  const page = style(read('routes/installed/Installed.svelte'));
  const toolbar = style(read('routes/installed/InstalledToolbar.svelte'));
  const list = style(read('routes/installed/InstalledList.svelte'));
  const grid = style(read('routes/installed/InstalledGrid.svelte'));
  const storage = style(read('routes/installed/InstalledStorage.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-1', '--space-2', '--space-3', '--space-4', '--space-5', '--space-6', '--page-x', '--island-gap', '--control-sm', '--font-sm'])
    vars[name] = declared(tokens, name);
  for (const name of ['--sidebar-rail-w', '--control-border-w']) vars[name] = declared(shell, name);
  const len = (expr: string) => rem(expr, vars);

  const railNow = len(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? '');
  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  const inner = (px: number) => px / 10 - railNow - scrollbar - 2 * len('var(--page-x)');
  const WINDOWS = [960, 1099];

  const small = body(button, '.sm');
  const LETTER = 0.6;
  const smallButton = (keys: MessageKey[], icon: number) =>
    2 * len(declared(small, 'padding').split(/\s+/)[1]) +
    2 * len('var(--control-border-w)') +
    icon +
    len(declared(body(button, '.btn'), 'gap')) +
    Math.max(...keys.map(letters)) * LETTER * len(declared(small, 'font-size'));

  it('reads a sane geometry', () => {
    expect(railNow).toBeCloseTo(7.2);
    expect(scrollbar).toBe(1);
    expect(inner(960)).toBeCloseTo(81.4);
    expect(inner(1099)).toBeCloseTo(95.3);
  });

  it('adds no step of its own: the list and the grid keep theirs, nothing by height', () => {
    expect(sizeQueries(list)).toEqual(['page (width <= 116rem)']);
    expect(sizeQueries(grid)).toEqual(['(min-width: 2200px)', 'page (width <= 116rem)']);
    for (const css of [page, toolbar, storage]) expect(sizeQueries(css)).toEqual([]);
  });

  describe('a row of the list', () => {
    const row = body(list, '.row');
    const narrow = under(list, 'page (width <= 116rem)');
    const [padY, padX] = declared(row, 'padding').split(/\s+/).map(len);
    const edge = len(/^(\S+) solid/.exec(declared(row, 'border'))?.[1] ?? 'none');
    const gap = len(declared(row, 'gap'));
    const box = (px: number) => inner(px) - 2 * edge - 2 * padX;
    const thumb = len(declared(body(list, '.thumb'), 'width'));
    const thumbGap = len(declared(body(list, '.game'), 'gap'));
    // The main action (play, stop, choose the file or the image), "Open folder" and the menu.
    const actions =
      smallButton(['games.play', 'games.installedStopButton', 'games.installedSetExeButton', 'emul.pickImage'], 1.3) +
      smallButton(['games.openFolder'], 1.3) +
      len(declared(body(iconButton, '.sm'), 'width')) +
      2 * len(declared(body(list, '.actions'), 'gap'));

    it('drops the status column at 1400 px and below, to two tracks', () => {
      expect(padY).toBe(1.6);
      expect(tracks(declared(body(narrow, '.row'), 'grid-template-columns'))).toEqual(['minmax(22rem, 1fr)', 'auto']);
      expect(declared(body(narrow, '.status'), 'display')).toBe('none');
      expect(body(list, '.actions')).not.toMatch(/width/);
    });

    for (const px of WINDOWS) {
      it(`leaves the title and the path at least 28rem beside the actions at ${px} px`, () => {
        const [first, ...rest] = tracks(declared(body(narrow, '.row'), 'grid-template-columns'));
        const least = len(/^minmax\(([^,]+),/.exec(first)?.[1] ?? '');
        // An `auto` track is the actions; a fixed one (the status column) takes its length.
        const others = rest.reduce((sum, track) => sum + (track === 'auto' ? actions : len(track)), 0);
        const game = box(px) - rest.length * gap - others;
        expect(game, `${game.toFixed(1)}rem for the game column`).toBeGreaterThanOrEqual(least);
        const text = game - thumb - thumbGap;
        expect(text, `${text.toFixed(1)}rem for the title and the path`).toBeGreaterThanOrEqual(28);
      });
    }

    it('wraps the path at any character and cuts only the title, whose full text is the game page', () => {
      expect(declared(body(list, '.path'), 'overflow-wrap')).toBe('anywhere');
      expect(body(list, '.path')).not.toMatch(/nowrap|text-overflow|overflow:\s*hidden/);
      expect(read('routes/installed/InstalledList.svelte')).toMatch(/<span class="title"><GameLink id=\{game\.id\} name=\{game\.title\} truncate \/><\/span>/);
    });
  });

  it('keeps five cards a line in the grid at 960 px', () => {
    const [, min] = /minmax\(([^,]+),/.exec(declared(body(under(grid, 'page (width <= 116rem)'), '.grid'), 'grid-template-columns')) ?? [];
    const columnGap = len(declared(body(grid, '.grid'), 'gap').split(/\s+/)[1]);
    for (const px of WINDOWS) {
      const columns = Math.floor((inner(px) + columnGap) / (len(min) + columnGap));
      expect(columns, `${px}px`).toBeGreaterThanOrEqual(5);
    }
  });

  // The toolbar's controls are the header's actions' own flex items (the wrapper is `display:
  // contents`): the actions take the line under the title and wrap the controls one by one, at its end.
  it('wraps the toolbar under the title control by control, none wider than the line', () => {
    expect(declared(body(page, '.toolbar'), 'display')).toBe('contents');
    const actions = body(pageHeader, '.actions');
    expect(declared(actions, 'flex-wrap')).toBe('wrap');
    expect(declared(actions, 'justify-content')).toBe('flex-end');
    expect(declared(actions, 'max-width')).toBe('100%');
    const search = len(declared(body(toolbar, '.search-wrap'), 'width'));
    expect(search).toBeLessThanOrEqual(inner(960));
  });
});

// The 1400 px step is a container query on the page column (AppShell.svelte), in rem: at the default
// scale it switches at 1400 / 1401 px with the full sidebar, as the window query did, and covers every
// window with the rail, whose page is never wider than 106.8rem; at other scales it follows them.
describe('the 1400 px step, on the page column', () => {
  const STEP = 'page (width <= 116rem)';
  it.each(['routes/installed/InstalledList.svelte', 'routes/installed/InstalledGrid.svelte'])('%s takes it there and holds no window query in its place', (path) => {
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
