import { describe, expect, it } from 'vitest';

/**
 * The own profile in a window from 960 px up to the old 1100 px floor. The editor's panel stays beside
 * the canvas, as it does wider; the canvas's parts take their one-column forms by their own container
 * rules; the editor's bar gives its text a line of its own; the header's buttons wrap instead of
 * standing out of it. Widths are read from the styles, in rem at the default interface scale
 * (1rem = 10px); windows in px. jsdom lays nothing out: this is a tripwire, the frame is for a browser.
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

describe('the own profile from 960 px up to the old 1100 px floor', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const appShell = read('lib/components/AppShell.svelte');
  const page = style(read('routes/profile/Profile.svelte'));
  const header = style(read('routes/profile/ProfileHeader.svelte'));
  const canvas = style(read('lib/components/ProfileCanvas.svelte'));
  const grid = style(read('lib/components/profile/BlockGrid.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-3', '--space-4', '--page-x', '--island-gap']) vars[name] = declared(tokens, name);
  vars['--sidebar-rail-w'] = declared(shell, '--sidebar-rail-w');
  const len = (expr: string) => rem(expr, vars);

  const railNow = len(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? '');
  const sideWidth = len(declared(body(page, '.side'), 'width'));
  const workspaceGap = len(declared(body(page, '.workspace'), 'gap'));
  const canvasPad = len(declared(body(canvas, '.canvas'), 'padding').split(/\s+/)[1]);
  const [barPadY, barPadX] = declared(body(page, '.topbar'), 'padding').split(/\s+/).map(len);
  const barEdge = len(/^(\S+) solid/.exec(declared(body(page, '.topbar'), 'border'))?.[1] ?? 'none');

  const pageMedia = blocks(page).filter((b) => b.query.startsWith('('));
  const step = pageMedia.map((b) => Number(/^\(max-width: (\d+)px\)$/.exec(b.query)?.[1])).filter((n) => n > 0);
  const headerStep = blocks(header).find((b) => /^\(max-width: \d+px\)$/.test(b.query));
  const gridStep = blocks(grid).find((b) => /^\(max-width: \d+px\)$/.test(b.query));
  const containerAt = (b: { query: string } | undefined) => Number(/(\d+)px/.exec(b?.query ?? '')?.[1]) / 10;

  // The canvas's width in a window of `px`, the panel beside it: the window less the rail and its gap,
  // the page's insets, the panel and the gap between them.
  const canvasAt = (px: number) => px / 10 - railNow - 2 * len('var(--page-x)') - sideWidth - workspaceGap;

  it('reads a sane geometry', () => {
    expect(railNow).toBeCloseTo(7.2);
    expect(sideWidth).toBe(30);
    expect(canvasPad).toBe(2);
    expect(barPadY).toBeCloseTo(1.2);
    expect(barPadX).toBeCloseTo(1.6);
    expect(barEdge).toBeCloseTo(0.1);
    expect(declared(body(header, '.profile-header'), 'container-type')).toBe('inline-size');
    expect(declared(body(grid, '.grid'), 'container-type')).toBe('inline-size');
  });

  it('holds one width step on the page, under the old floor, and none by height', () => {
    expect(pageMedia.map((b) => b.query)).toEqual(['(max-width: 1099px)']);
    expect(step).toEqual([1099]);
  });

  it('keeps the panel beside the canvas at every width: no rule moves or widens it', () => {
    for (const b of pageMedia) {
      expect(b.rules, b.query).not.toMatch(/\.side\b|\.workspace\b|flex-direction|column-reverse/);
    }
    expect(declared(body(page, '.side'), 'flex-shrink')).toBe('0');
    expect(declared(body(page, '.side'), 'position')).toBe('sticky');
  });

  for (const px of [960, 1099]) {
    it(`gives the canvas's parts their one-column forms at ${px} px`, () => {
      const inside = canvasAt(px) - 2 * canvasPad;
      // The header's row wraps under its own container step, the blocks stand one per line under theirs.
      expect(inside, `header ${inside.toFixed(1)}rem`).toBeLessThanOrEqual(containerAt(headerStep));
      expect(inside, `grid ${inside.toFixed(1)}rem`).toBeLessThanOrEqual(containerAt(gridStep));
      expect(declared(body(gridStep?.rules ?? '', '.cell'), 'grid-column')).toBe('span 6');
    });
  }

  it("puts the bar's text on a line of its own under the step, the buttons wrapping after it at the end", () => {
    const narrow = pageMedia.find((b) => b.query === '(max-width: 1099px)')?.rules ?? '';
    expect(declared(body(narrow, '.topbar'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(narrow, '.topbar'), 'justify-content')).toBe('flex-end');
    expect(declared(body(narrow, '.topbar-text'), 'flex-basis')).toBe('100%');
    // The text keeps its own wrapping; the bar keeps one gap for its rows and its buttons.
    expect(declared(body(page, '.topbar-sub'), 'overflow-wrap')).toBe('anywhere');
    expect(declared(body(page, '.topbar'), 'gap')).toBe('var(--space-3)');
    // At 960 the text's line is the whole bar.
    const row = canvasAt(960) - 2 * canvasPad - 2 * barPadX - 2 * barEdge;
    expect(row).toBeCloseTo(43.4);
  });

  it("lets the header's buttons wrap inside its row under its container step, never standing out of it", () => {
    const rules = headerStep?.rules ?? '';
    expect(declared(body(rules, '.head-actions'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(rules, '.head-actions'), 'max-width')).toBe('100%');
    expect(declared(body(rules, '.right'), 'width')).toBe('100%');
    expect(rules).not.toMatch(/display\s*:\s*none|visibility\s*:\s*hidden/);
    // Wider than the step the row keeps its one line: nothing outside the step lets it wrap.
    expect(declared(body(header, '.head-actions'), 'flex-shrink')).toBe('0');
    expect(body(header, '.head-actions')).not.toMatch(/flex-wrap/);
  });
});
