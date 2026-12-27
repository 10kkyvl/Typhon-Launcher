import { describe, expect, it } from 'vitest';
import * as geometry from '../../lib/testing/shellGeometry';
import { en } from '../../lib/i18n/catalog/en';
import { ru, type MessageKey } from '../../lib/i18n/catalog/ru';
import { COVER_SCALE, DENSITIES, DENSITY_FACTORS, type Density } from '../../lib/stores/ui';

/**
 * The Installed screen in a window from 960 px up to the old 1100 px floor, which it holds with the
 * rules it already has: the list row drops its status column at 1400 px and below, which leaves the
 * title and the path about 30 rem at 960 px beside the actions (the path wraps, it is never cut); the
 * grid keeps five columns; the toolbar is one box under the title (its own block below). Widths are
 * read from the styles, in rem at the default interface scale (1rem = 10px); windows in px. A button's width is estimated from its longest label in ru and en at 0.6em a letter,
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

  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  const inner = (px: number) => geometry.pageAt(px) - scrollbar - 2 * len('var(--page-x)');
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
    expect(geometry.SIDEBAR_NOW.rail).toBeCloseTo(7.2);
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

  // "Save conflict" as a plain badge (SaveConflictBadge): its dot, the gap and its words, estimated as above.
  describe('the save conflict badge', () => {
    const badge = style(read('lib/components/StatusBadge.svelte'));
    const plain = body(badge, '.badge.plain');
    const fontXs = len(declared(tokens, '--font-xs'));
    const dotAndGap = len(declared(body(badge, '.plain .dot'), 'width')) + len(declared(plain, 'gap'));
    const words = (keys: MessageKey[]) => keys.flatMap((key) => [ru[key], en[key]] as string[]);
    const whole = dotAndGap + letters('ui.liveIslandSaveConflict') * LETTER * fontXs;
    const longestWord = dotAndGap + Math.max(...words(['ui.liveIslandSaveConflict']).flatMap((text) => text.split(/\s+/)).map((w) => w.length)) * LETTER * fontXs;

    it('fits the status column of a wide row', () => {
      const track = tracks(declared(body(list, '.row'), 'grid-template-columns'))[1];
      expect(whole, `${whole.toFixed(1)}rem in ${track}`).toBeLessThanOrEqual(len(track));
    });

    for (const px of WINDOWS) {
      it(`goes to the size line, inside the title and the path's least room, at ${px} px`, () => {
        const narrow = under(list, 'page (width <= 116rem)');
        expect(declared(body(narrow, '.row-conflict'), 'display')).toBe('inline-flex');
        const margin = len(declared(body(list, '.row-conflict'), 'margin-left'));
        expect(whole + margin).toBeLessThanOrEqual(28);
      });
    }

    it('wraps between its words in a grid card at the least cover size, on a line that wraps', () => {
      expect(read('routes/installed/InstalledGrid.svelte')).toMatch(/<SaveConflictBadge gameId=\{game\.id\} plain wrap \/>/);
      expect(declared(body(grid, '.card-meta'), 'flex-wrap')).toBe('wrap');
      const step = len(declared(body(under(grid, 'page (width <= 116rem)'), '.grid'), '--card-step'));
      const least = step * Math.min(...Object.values(COVER_SCALE));
      expect(longestWord, `${longestWord.toFixed(1)}rem in a ${least.toFixed(1)}rem card`).toBeLessThanOrEqual(least);
    });
  });

  // At the medium cover size, which is the step itself; every size: routes/coverGrids.test.ts.
  it('keeps five cards a line in the grid at 960 px', () => {
    const min = declared(body(under(grid, 'page (width <= 116rem)'), '.grid'), '--card-step');
    const columnGap = len(declared(body(grid, '.grid'), 'gap').split(/\s+/)[1]);
    for (const px of WINDOWS) {
      const columns = Math.floor((inner(px) + columnGap) / (len(min) + columnGap));
      expect(columns, `${px}px`).toBeGreaterThanOrEqual(5);
    }
  });

  // The header's actions box is PageHeader's, shared by every screen: it stays as it is, and the
  // Installed toolbar is a single box inside it.
  it('leaves the header its own actions rule', () => {
    const actions = body(pageHeader, '.actions');
    expect(declared(actions, 'flex-wrap')).toBe('wrap');
    expect(declared(actions, 'justify-content')).toBe('flex-end');
    expect(declared(actions, 'max-width')).toBe('100%');
  });
});

/**
 * The toolbar is one box of two groups (InstalledToolbar.svelte): what finds a game among the installed
 * (the search, which takes the spare room, the sorting, the view) and what adds one (Find games, Add
 * console image, Add game: the primary action last). Beside the title when it fits; else the header's
 * actions wrap under the title holding only this box, which breaks between its two groups and never
 * inside one, so no control is ever alone on a line. Estimated as above at 0.6em a letter.
 */
describe('the Installed toolbar keeps one group, under the title or beside it', () => {
  const page = style(read('routes/installed/Installed.svelte'));
  const markup = read('routes/installed/InstalledToolbar.svelte');
  const toolbar = style(markup);
  const button = style(read('lib/components/Button.svelte'));
  const chip = style(read('lib/components/Chip.svelte'));
  const segmented = style(read('lib/components/SegmentedControl.svelte'));
  const tokens = read('styles/tokens.css');
  const scaled = [...tokens.matchAll(/:root \{([^}]*)\}/g)].at(-1)?.[1] ?? '';
  const FACTOR_OF = { '--density-space': 'space', '--density-page': 'page' } as const;
  const scrollbar = rem(declared(body(read('styles/global.css'), '::-webkit-scrollbar'), 'width'), {});

  function lengthIn(density: Density): (expr: string) => number {
    const vars: Record<string, string> = {};
    for (const name of ['--font-xs', '--font-sm', '--font-md', '--control-md', '--control-sm']) vars[name] = declared(tokens, name);
    for (const name of ['--control-border-w']) vars[name] = declared(read('styles/shell.css'), name);
    for (const name of ['--space-1', '--space-2', '--space-3', '--space-4', '--page-x'])
      vars[name] = declared(scaled, name).replace(/var\((--density-[\w-]+), 1\)/g, (_, factor: keyof typeof FACTOR_OF) =>
        String(DENSITY_FACTORS[density][FACTOR_OF[factor]]),
      );
    return (expr: string) => rem(expr, vars);
  }

  const words = (keys: MessageKey[], fill: Record<string, string> = {}) =>
    Math.max(
      ...keys.flatMap((key) => [ru[key], en[key]]).map((text) => {
        expect(text).toBeTypeOf('string');
        return (text as string).replace(/\{(\w+)\}/g, (_, name: string) => fill[name] ?? `{${name}}`).length;
      }),
    );

  it('is a box of its own, not the header\'s items: two groups, the second one wraps to its own line', () => {
    expect(page, 'Installed.svelte hands the header no display: contents wrapper').not.toMatch(/display:\s*contents/);
    const box = body(toolbar, '.toolbar');
    expect(declared(box, 'display')).toBe('flex');
    expect(declared(box, 'flex-wrap')).toBe('wrap');
    const find = body(toolbar, '.find');
    expect(declared(find, 'display')).toBe('flex');
    expect(declared(find, 'flex')).toBe('1 1 auto');
    expect(find, 'the finding group never wraps inside: its search gives way first').not.toMatch(/flex-wrap/);
    const search = body(toolbar, '.search-wrap');
    expect(declared(search, 'flex')).toBe('1 1 auto');
    expect(declared(search, 'width')).toBe('26rem');
    expect(lengthIn('comfortable')(declared(search, 'min-width'))).toBeLessThan(26);
    const add = body(toolbar, '.add');
    expect(declared(add, 'display')).toBe('flex');
    expect(declared(add, 'flex-wrap')).toBe('wrap');
    expect(declared(add, 'margin-inline-start')).toBe('auto');
  });

  it('keeps the search first and the primary action last', () => {
    const html = markup.replace(/<style>[\s\S]*$/, '').trim();
    const find = html.indexOf('<div class="find">');
    const add = html.indexOf('<div class="add">');
    expect(find).toBeGreaterThan(-1);
    expect(add).toBeGreaterThan(find);
    expect(html.slice(find + '<div class="find">'.length).trimStart()).toMatch(/^<div class="search-wrap">/);
    const adding = html.slice(add);
    expect([...adding.matchAll(/<Button\b/g)]).toHaveLength(3);
    expect(html.slice(0, add)).not.toMatch(/<Button\b/);
    expect(adding).toMatch(/<Button variant="primary"[^>]*>[\s\S]*?<\/Button>\s*<\/div>\s*\{\/if\}\s*<\/div>$/);
  });

  for (const density of DENSITIES) {
    it(`fits each group on a line at the least window of every scale (${density})`, () => {
      const at = lengthIn(density);
      const LETTER = 0.6;
      const md = body(button, '.btn');
      const buttonOf = (letters: number) =>
        2 * at(declared(md, 'padding').split(/\s+/)[1]) + 2 * at('var(--control-border-w)') + 1.5 + at(declared(md, 'gap')) + letters * LETTER * at(declared(md, 'font-size'));
      const gap = at(declared(body(toolbar, '.find'), 'gap'));
      const c = body(chip, '.chip');
      const sorts = words(['games.installedSortByLabel'], { sort: 'x'.repeat(words(['games.recentLabel', 'games.sortAlpha', 'games.sortSize'])) });
      const sortChip = 2 * at(declared(c, 'padding').split(/\s+/)[1]) + 2 * at('var(--control-border-w)') + at(declared(c, 'gap')) + 1.4 + sorts * LETTER * at(declared(c, 'font-size'));
      const box = body(segmented, '.box');
      const view = 2 * at(declared(box, 'padding')) + at(declared(box, 'gap')) + 2 * at(declared(body(segmented, '.box .segment'), 'min-width'));
      const finding = at(declared(body(toolbar, '.search-wrap'), 'min-width')) + sortChip + view + 2 * gap;
      const adding =
        buttonOf(words(['games.installedFindGames', 'games.installedScanning', 'games.installedScanProgress'], { processed: '9999', total: '9999' })) +
        buttonOf(words(['emul.addButton'])) +
        buttonOf(words(['games.installedAddGameButton'])) +
        2 * at(declared(body(toolbar, '.add'), 'gap'));
      for (const { scale, px } of geometry.LEAST_WINDOWS) {
        const line = geometry.pageAt(px, scale) - scrollbar - 2 * at('var(--page-x)');
        expect(finding, `the search, the sorting and the view at ${px} px × ${scale}: ${finding.toFixed(1)} of ${line.toFixed(1)}rem`).toBeLessThanOrEqual(line);
        expect(adding, `the three adding buttons at ${px} px × ${scale}: ${adding.toFixed(1)} of ${line.toFixed(1)}rem`).toBeLessThanOrEqual(line);
      }
    });
  }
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
