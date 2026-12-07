import { describe, expect, it } from 'vitest';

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

const appShell = read('lib/components/AppShell.svelte');
const len = (expr: string) => rem(expr, {});

describe('the shell at the smallest window', () => {
  it('lets the shell be as narrow as the window: its own floor is 960 px at the default scale', () => {
    expect(len(declared(body(appShell, '.shell'), 'min-width')) * 10).toBe(FLOOR.width);
  });
});
