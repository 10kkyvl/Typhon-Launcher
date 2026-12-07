import { describe, expect, it } from 'vitest';

/**
 * The disk usage page in a window from 960 px up to the old 1100 px floor. A row keeps its last
 * played date, its size and its actions on one line beside its title only from 1100 px up; under that
 * the title, the path and the reason take the row's first line whole and the rest follows on a line
 * under them, at the end, so the title never narrows to a few letters a line. Widths are read from the
 * styles, in rem at the default interface scale (1rem = 10px); windows in px. jsdom lays nothing out:
 * this is a tripwire, the frame is for a browser.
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

describe('the disk usage rows from 960 px up to the old 1100 px floor', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const global = read('styles/global.css');
  const appShell = read('lib/components/AppShell.svelte');
  const row = style(read('routes/diskusage/UsageRow.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-2', '--space-3', '--space-4', '--space-5', '--page-x', '--island-gap']) vars[name] = declared(tokens, name);
  vars['--sidebar-rail-w'] = declared(shell, '--sidebar-rail-w');
  const len = (expr: string) => rem(expr, vars);

  const railNow = len(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? '');
  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  const base = body(row, '.row');
  const [padY, padX] = declared(base, 'padding').split(/\s+/).map(len);
  const edge = len(/^(\S+) solid/.exec(declared(base, 'border'))?.[1] ?? 'none');
  const gap = len(declared(base, 'gap'));
  const played = len(declared(body(row, '.played'), 'width'));
  const size = len(declared(body(row, '.size'), 'width'));
  const actions = len(declared(body(row, '.actions'), 'min-width'));

  const widthMedia = blocks(row).filter((b) => /width/.test(b.query));
  const heightMedia = blocks(row).filter((b) => /height/.test(b.query));
  const narrow = widthMedia.find((b) => b.query === '(max-width: 1099px)')?.rules ?? '';

  // A row's content box in a window of `px`: the window less the rail and its gap, the page's
  // scrollbar and insets, the row's border and padding.
  const rowAt = (px: number) => px / 10 - railNow - scrollbar - 2 * len('var(--page-x)') - 2 * edge - 2 * padX;

  it('reads a sane geometry', () => {
    expect(railNow).toBeCloseTo(7.2);
    expect(scrollbar).toBe(1);
    expect(padY).toBe(1.6);
    expect(padX).toBe(2);
    expect(edge).toBeCloseTo(0.1);
    expect(gap).toBe(2);
    expect([played, size, actions]).toEqual([12, 10, 12]);
    expect(rowAt(960)).toBeCloseTo(77.2);
  });

  it('holds one width step, under the old floor, and none by height', () => {
    expect(widthMedia.map((b) => b.query)).toEqual(['(max-width: 1099px)']);
    expect(heightMedia).toEqual([]);
  });

  it('keeps the one-line row from 1100 px up: nothing outside the step lets it wrap', () => {
    expect(base).not.toMatch(/flex-wrap/);
    expect(declared(body(row, '.main'), 'flex')).toBe('1');
    expect(declared(base, 'align-items')).toBe('center');
  });

  // At 960 px the parts of fixed width alone (the date, the size, the actions and four gaps) take 42rem
  // of 77.2: the title, its path and up to five marks shared what was left, the marks first.
  it('gives the title, the path and the reason a line of their own under the step', () => {
    expect(played + size + actions + 4 * gap).toBe(42);
    expect(declared(body(narrow, '.row'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(narrow, '.main'), 'flex-basis')).toBe('100%');
  });

  it('puts the marks, the date, the size and the actions on the next line, at the end, hiding none', () => {
    expect(declared(body(narrow, '.row'), 'justify-content')).toBe('flex-end');
    expect(declared(body(narrow, '.row'), 'row-gap')).toBe('var(--space-3)');
    expect(narrow).not.toMatch(/display\s*:\s*none|visibility\s*:\s*hidden|\.played|\.size|\.actions|\.badges/);
  });

  for (const px of [960, 1099]) {
    it(`fits the second line's parts of fixed width in the row at ${px} px`, () => {
      const line = played + size + actions + 3 * gap;
      expect(line, `${line}rem in ${rowAt(px).toFixed(1)}rem`).toBeLessThanOrEqual(rowAt(px));
    });
  }
});
