import { afterEach, describe, expect, it, vi } from 'vitest';
import { get, writable } from 'svelte/store';
import type { Theme } from '../../../bindings/typhon/internal/theme';

// The cover size and the density are this device's view choices (browser storage, as the library's
// grid or list): read as the launcher starts, put on the document by initViewChoices (main.ts, before
// the first paint), kept across a reload. Density scales the theme's spaces and page edge; Big Picture
// keeps its own sizes, so the choice rests while it is on.

class MemoryStorage {
  readonly items = new Map<string, string>();
  getItem(key: string) {
    return this.items.get(key) ?? null;
  }
  setItem(key: string, value: string) {
    this.items.set(key, value);
  }
  removeItem(key: string) {
    this.items.delete(key);
  }
}

const COVERS = 'typhon:view:covers';
const DENSITY = 'typhon:view:density';
const root = document.documentElement;
const FACTORS = ['--cover-scale', '--density-space', '--density-page'];

let dispose: (() => void) | undefined;

async function load(stored: Record<string, string> = {}) {
  const local = new MemoryStorage();
  for (const [key, value] of Object.entries(stored)) local.setItem(key, value);
  vi.stubGlobal('localStorage', local);
  vi.resetModules();
  return { local, ui: await import('./ui') };
}

async function start(stored: Record<string, string> = {}, bigPicture = writable(false)) {
  const loaded = await load(stored);
  dispose = loaded.ui.initViewChoices(bigPicture);
  return { ...loaded, bigPicture };
}

const factor = (name: string) => root.style.getPropertyValue(name);

/** A token the theme wrote, as the page gets it: its value times its density factor (1 while none is set), in rem. */
function applied(name: string): number {
  const value = root.style.getPropertyValue(name);
  const parts = /^calc\((\d*\.?\d+)rem \* var\((--[\w-]+), 1\)\)$/.exec(value);
  expect(parts, `${name}: ${value}`).not.toBeNull();
  const [, length, by] = parts as RegExpExecArray;
  return Number(length) * Number(factor(by) || '1');
}

afterEach(() => {
  dispose?.();
  dispose = undefined;
  vi.unstubAllGlobals();
  // The theme's tokens and the factors: each test applies its own.
  root.removeAttribute('style');
});

describe('the cover size and the density', () => {
  it('put nothing on the document on import alone', async () => {
    await load({ [COVERS]: '"large"', [DENSITY]: '"compact"' });

    for (const name of FACTORS) expect(factor(name), name).toBe('');
  });

  it('start medium and comfortable, today\'s look, once init runs', async () => {
    const { ui } = await start();

    expect(get(ui.coverSize)).toBe('medium');
    expect(get(ui.density)).toBe('comfortable');
    expect(factor('--cover-scale')).toBe('1');
    expect(factor('--density-space')).toBe('');
    expect(factor('--density-page')).toBe('');
  });

  it('come back from storage after a reload, both applied by init', async () => {
    const { ui } = await start({ [COVERS]: '"large"', [DENSITY]: '"compact"' });

    expect(get(ui.coverSize)).toBe('large');
    expect(get(ui.density)).toBe('compact');
    expect(factor('--cover-scale')).toBe(String(ui.COVER_SCALE.large));
    expect(factor('--density-space')).toBe('0.85');
    expect(factor('--density-page')).toBe('0.75');
  });

  it.each([
    ['an unknown value', '"huge"', '"cosy"'],
    ['a value of another type', '3', 'true'],
    ['text that is not JSON', 'large', 'compact'],
  ])('fall back to the defaults from %s', async (_name, covers, density) => {
    const { ui } = await start({ [COVERS]: covers, [DENSITY]: density });

    expect(get(ui.coverSize)).toBe('medium');
    expect(get(ui.density)).toBe('comfortable');
    expect(factor('--cover-scale')).toBe('1');
    expect(factor('--density-space')).toBe('');
  });

  it('apply a change at once, keep it for the next start, and take everything off when disposed', async () => {
    const { ui, local } = await start();

    ui.coverSize.set('small');
    ui.density.set('compact');

    expect(factor('--cover-scale')).toBe(String(ui.COVER_SCALE.small));
    expect(factor('--density-space')).toBe('0.85');
    expect(local.getItem(COVERS)).toBe('"small"');
    expect(local.getItem(DENSITY)).toBe('"compact"');

    dispose?.();
    dispose = undefined;
    ui.density.set('comfortable');
    ui.density.set('compact');
    for (const name of FACTORS) expect(factor(name), name).toBe('');
  });

  it('scale the covers as the prototype\'s 15.2, 17.2 and 20rem relate, medium exactly today\'s', async () => {
    const { ui } = await load();

    expect(ui.COVER_SCALE.medium).toBe(1);
    expect(ui.COVER_SCALE.small).toBeCloseTo(15.2 / 17.2, 3);
    expect(ui.COVER_SCALE.large).toBeCloseTo(20 / 17.2, 3);
  });
});

describe('the density with a theme', () => {
  const theme = (tokens: Record<string, string>): Theme => ({ id: 'mine', name: 'Mine', base: 'dark', tokens, css: '', builtIn: false, updatedAt: '' });

  it('scales the spaces and the page edge a theme writes, and follows an edit of them while compact', async () => {
    const { applyTheme } = await import('../theme/apply');
    const { ui } = await start({ [DENSITY]: '"compact"' });

    applyTheme(theme({ '--space-4': '2rem', '--page-x': '4rem' }));
    expect(applied('--space-4')).toBeCloseTo(1.7);
    expect(applied('--page-x')).toBeCloseTo(3);

    applyTheme(theme({ '--space-4': '3rem', '--page-x': '4rem' }));
    expect(applied('--space-4')).toBeCloseTo(2.55);

    ui.density.set('comfortable');
    expect(applied('--space-4')).toBe(3);
    expect(applied('--page-x')).toBe(4);
  });

  it('gives the built-in values the compact numbers: spaces at 0.85, the page edge 3.2 to 2.4rem', async () => {
    const { applyTheme } = await import('../theme/apply');
    await start({ [DENSITY]: '"compact"' });

    applyTheme(theme({ '--space-1': '0.4rem', '--space-12': '4.8rem', '--page-x': '3.2rem', '--control-md': '3.6rem' }));

    expect(applied('--space-1')).toBeCloseTo(0.34);
    expect(applied('--space-12')).toBeCloseTo(4.08);
    expect(applied('--page-x')).toBeCloseTo(2.4);
    expect(root.style.getPropertyValue('--control-md')).toBe('3.6rem');
  });

  it('rests while Big Picture is on, and comes back after it', async () => {
    const { applyTheme } = await import('../theme/apply');
    const { bigPicture } = await start({ [DENSITY]: '"compact"' });
    applyTheme(theme({ '--space-4': '2rem' }));

    bigPicture.set(true);
    expect(factor('--density-space')).toBe('');
    expect(factor('--density-page')).toBe('');
    expect(applied('--space-4')).toBe(2);

    bigPicture.set(false);
    expect(applied('--space-4')).toBeCloseTo(1.7);
  });
});
