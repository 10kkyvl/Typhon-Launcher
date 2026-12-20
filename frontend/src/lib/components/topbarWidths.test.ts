import { describe, expect, it } from 'vitest';
import { pageAt, SIDEBAR_NOW } from '../testing/shellGeometry';

/**
 * Check both the default row and a theme moving every action to the right.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string };
const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
const SRC = new URL('../../', import.meta.url);
const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8');

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(source: string, selector: string, scope = source): string {
  const rule = new RegExp(`\\n\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(scope)?.[1];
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

describe('top bar widths', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const topbar = read('lib/components/Topbar.svelte');
  const search = read('lib/components/TopbarSearch.svelte');
  const account = read('lib/components/AccountMenu.svelte');
  const iconButton = read('lib/components/IconButton.svelte');
  const avatar = read('lib/components/Avatar.svelte');

  const vars: Record<string, string> = {};
  for (const name of ['--space-1', '--space-2', '--space-3', '--space-6', '--space-8', '--page-x', '--sidebar-w', '--island-gap', '--control-md']) vars[name] = declared(tokens, name);
  for (const name of ['--sidebar-rail-w', '--topbar-search-min', '--topbar-search-max']) vars[name] = declared(shell, name);
  const len = (expr: string) => rem(expr, vars);

  const bar = body(topbar, '.topbar');
  const gap = len(declared(bar, 'gap'));
  const button = len(declared(body(iconButton, '.icon-btn'), 'width'));
  const actionsGap = len(declared(body(topbar, '.actions'), 'gap'));
  const rightGap = len(declared(body(topbar, '.right'), 'gap'));
  const historyGap = len(declared(body(topbar, '.history'), 'gap'));
  const searchMin = len('var(--topbar-search-min)');
  const searchMax = len('var(--topbar-search-max)');
  const chip = len(declared(body(account, '.chip'), 'width'));
  const history = 2 * button + historyGap;
  const right = (n: number) => n * button + (n - 1) * actionsGap + rightGap + chip;
  const inner = (main: number) => main - 2 * len('var(--page-x)');
  const compact = /@container topbar \(width < ([\d.]+)rem\) \{([\s\S]*?)\n  \}/.exec(topbar);

  it('reserves the avatar and the search at every width', () => {
    expect(chip).toBeGreaterThanOrEqual(len(declared(body(avatar, '.avatar.sm'), '--size')));
    expect(declared(bar, 'padding')).toBe('0 var(--page-x)');
    expect(declared(bar, 'container')).toBe('topbar / inline-size');
    expect(declared(body(search, '.search-wrap'), 'min-width')).toBe('var(--topbar-search-min)');
    expect(declared(body(search, '.search-wrap'), 'max-width')).toBe('var(--topbar-search-max)');
    expect(searchMin).toBeLessThan(searchMax);
    expect(declared(body(topbar, '.topbar.centered'), 'grid-template-columns')).toBe(
      '1fr minmax(var(--topbar-search-min), var(--topbar-search-max)) 1fr',
    );
  });

  it('keeps the account name available to assistive tech at every width', () => {
    expect(account).toContain('class="chip-text sr-only"');
    expect(body(account, '.chip')).toContain('border-radius: var(--radius-round)');
  });

  const windows = [960, 1000, 1024, 1100, 1120, 1140, 1141, 1200, 1280, 1366, 1440, 1920, 2560];
  for (const px of windows) {
    for (const custom of [false, true]) {
      it(`fits at ${px}px with ${custom ? 'all actions on the right' : 'default actions'}`, () => {
        for (const main of [pageAt(px), px / 10 - SIDEBAR_NOW.full, px / 10 - SIDEBAR_NOW.rail]) {
          const width = inner(main);
          const small = width < Number(compact?.[1]);
          const styles = small ? compact?.[2] : topbar;
          // Russian Onest labels total 20.1rem and 23rem in WebView2. Leave room for rounding.
          const tabs = (small ? 21 : 24) + 2 * len(declared(body(topbar, '.shortcuts', styles), 'gap'));
          const startGap = small ? len('var(--space-2)') : len(declared(body(topbar, '.start'), 'gap'));
          const start = tabs + startGap + history + (custom ? 0 : button);
          const n = custom ? 3 : 1;
          const edgeGap = main < 84 ? len('var(--space-1)') : gap;
          const free = width - start - 2 * edgeGap - (small ? n * button + chip : right(n));
          expect(free).toBeGreaterThanOrEqual(searchMin);
        }
      });
    }
  }

  // The island sits at the top centre in the title bar's band and opens into a card over the top bar.
  it('keeps the live island at its widest clear of the window buttons and the top bar’s pills at 960 px', () => {
    const live = read('lib/components/LiveIsland.svelte');
    const island = { ...vars };
    for (const name of ['--live-island-w', '--live-island-clear', '--titlebar-btn-w', '--traffic-lights-w']) island[name] = declared(shell, name);
    island['--space-4'] = declared(tokens, '--space-4');
    const at = (expr: string) => rem(expr, island);
    expect(declared(body(live, '.live-island'), 'max-width')).toBe('calc(100vw - 2 * var(--live-island-clear))');
    expect(declared(body(live, '.content'), 'width')).toBe('min(var(--live-island-w), calc(100vw - 2 * var(--live-island-clear)))');

    const vw = 96;
    const widest = Math.min(at('var(--live-island-w)'), vw - 2 * at('var(--live-island-clear)'));
    const [from, to] = [(vw - widest) / 2, (vw + widest) / 2];
    expect(widest).toBeCloseTo(38);
    expect(to).toBeLessThanOrEqual(vw - 3 * at('var(--titlebar-btn-w)'));
    expect(from).toBeGreaterThanOrEqual(at('var(--traffic-lights-w)'));

    const page = len('var(--page-x)');
    const pills = right(3);
    expect(from).toBeGreaterThan(SIDEBAR_NOW.rail + page + history);
    expect(to).toBeLessThan(vw - page - pills);
    expect(from).toBeGreaterThan(page + history);
    expect(to).toBeLessThan(vw - SIDEBAR_NOW.rail - page - pills);
  });

  it('makes room for the search hint when the panel expands in a small window', () => {
    const field = read('lib/components/SearchInput.svelte');
    expect(field).toMatch(/@container topbar \(width < 76rem\)\s*\{\s*\.search\.island kbd\s*\{\s*display: none/);
  });
});
