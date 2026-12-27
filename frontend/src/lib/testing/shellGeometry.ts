import { expect } from 'vitest';
import { WINDOW_FLOOR, windowFloorAt } from '../utils/windowFloor';

/**
 * For the narrow-window guards: the shell's geometry read from its styles, in rem, for a window given
 * in CSS px at an interface scale. `html` is 10px × the scale to the rem, so a step written in rem
 * against a container moves with the scale and a step in px against the window does not. jsdom
 * applies neither: these are tripwires, the frame is for a browser.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string; readdirSync(path: URL, options?: { recursive: true }): string[] };
export const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
export const SRC = new URL('../../', import.meta.url);
export const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8').replace(/\r\n/g, '\n');

export { WINDOW_FLOOR, windowFloorAt };

/** The interface scales the settings offer (routes/settings/GeneralTab.svelte, internal/settings). */
export const SCALES = [0.9, 1, 1.1, 1.25] as const;

/** The value of the first declaration of `name` in `css`. */
export function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

/** The body of the rule written with exactly this selector, at the start of a line or a block. */
export function body(css: string, selector: string): string {
  const rule = new RegExp(`(?:^|\\n|\\{)\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(css)?.[1];
  expect(rule, selector).toBeTypeOf('string');
  return rule as string;
}

/** Every `@media` and `@container` block of a stylesheet: its kind, its query and its rules. */
export function blocks(css: string): { at: 'media' | 'container'; query: string; rules: string }[] {
  return [...css.matchAll(/@(media|container)([^{]*)\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)].map(([, at, query, rules]) => ({
    at: at as 'media' | 'container',
    query: query.trim(),
    rules,
  }));
}

/** The style block of a component, without comments. */
export const style = (source: string) => (/<style>([\s\S]*?)<\/style>/.exec(source)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');

/** The rules under exactly this query (`@container page (width < 102.8rem)` is `page (width < 102.8rem)`). */
export function under(css: string, query: string): string {
  const found = blocks(css).find((b) => b.query === query);
  expect(found, query).toBeDefined();
  return found?.rules ?? '';
}

/** rem of a length made of rem, px (10px to the rem at the default scale), var() and calc() with + - * /. */
export function rem(expr: string, vars: Record<string, string>): number {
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
const shellTokens = read('styles/shell.css');
const appShell = style(read('lib/components/AppShell.svelte'));
const sidebar = style(read('lib/components/Sidebar.svelte'));

/** The tokens the shell's geometry is made of, and any more asked for. */
export function shellVars(more: string[] = []): Record<string, string> {
  const vars: Record<string, string> = {};
  for (const name of ['--sidebar-w', '--island-gap', '--page-x', ...more.filter((n) => tokens.includes(`${n}:`))]) vars[name] = declared(tokens, name);
  for (const name of ['--sidebar-rail-w', ...more.filter((n) => shellTokens.includes(`${n}:`))]) vars[name] = declared(shellTokens, name);
  return vars;
}

const vars = shellVars();
const len = (expr: string) => rem(expr, vars);

/** The query of a `window` container step: `(width <= 114rem)` → 114. */
function edgeOf(query: string, container: string, feature: 'width' | 'height'): { rem: number; inclusive: boolean } {
  const m = new RegExp(`^${container} \\(${feature} (<=?) ([\\d.]+)rem\\)$`).exec(query);
  expect(m, query).not.toBeNull();
  return { rem: Number(m?.[2]), inclusive: m?.[1] === '<=' };
}

const railBlock = blocks(sidebar).find((b) => b.at === 'container' && b.query.startsWith('window (width'));
/** The sidebar's rail step: the window's width in rem at and under which the island is a rail. */
export const RAIL = edgeOf(railBlock?.query ?? 'none', 'window', 'width');

/** What the island takes from the window's edge, its outer gap included, full and as a rail, in rem. */
export const SIDEBAR_NOW = {
  full: len(declared(body(appShell, '.shell ~ :global(*)'), '--sidebar-now')),
  rail: len(declared(body(under(appShell, `window (width ${RAIL.inclusive ? '<=' : '<'} ${RAIL.rem}rem)`), '.shell ~ :global(*)'), '--sidebar-now')),
};

/** Whether a window `px` wide at `scale` shows the rail. */
export function isRail(px: number, scale = 1): boolean {
  const w = px / (10 * scale);
  return RAIL.inclusive ? w <= RAIL.rem : w < RAIL.rem;
}

/** The page column (`.main`, the `page` container) in a window `px` wide at `scale`, in rem. */
export function pageAt(px: number, scale = 1): number {
  return px / (10 * scale) - (isRail(px, scale) ? SIDEBAR_NOW.rail : SIDEBAR_NOW.full);
}

/** Whether a `page` container step (`page (width < 102.8rem)`) applies to a page column `width` rem wide. */
export function pageStepApplies(query: string, width: number): boolean {
  const edge = edgeOf(query, 'page', 'width');
  return edge.inclusive ? width <= edge.rem + 1e-9 : width < edge.rem - 1e-9;
}

/** The page step's edge in window px at a scale, with the rail or the full sidebar: the widest window it applies to. */
export function widestWindow(query: string, scale: number, rail: boolean): number {
  const edge = edgeOf(query, 'page', 'width');
  const px = Math.round((edge.rem + (rail ? SIDEBAR_NOW.rail : SIDEBAR_NOW.full)) * 10 * scale * 1e6) / 1e6;
  return edge.inclusive ? Math.floor(px) : Math.ceil(px) - 1;
}

/** The least window at every scale the settings offer, in px. */
export const LEAST_WINDOWS = SCALES.map((scale) => ({ scale, px: windowFloorAt(scale).width }));
