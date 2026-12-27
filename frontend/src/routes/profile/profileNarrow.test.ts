import { describe, expect, it } from 'vitest';
import { blocks, body, declared, LEAST_WINDOWS, pageAt, pageStepApplies, read, rem, style, under, widestWindow } from '../../lib/testing/shellGeometry';

/**
 * The own profile on a page narrower than the old 1100 px floor gave: the least window at every
 * interface scale, up to 1099 px at the default scale with the rail and up to 1267 px with the full
 * sidebar. The editor's panel stays beside the canvas, as it does wider; the canvas's parts take their
 * one-column forms by their own container rules; the editor's bar gives its text a line of its own; the
 * header's buttons wrap instead of standing out of it. Every step is a container query in rem (the
 * page's on the page column, AppShell.svelte), so it follows the interface scale; widths are read from
 * the styles in rem. jsdom lays nothing out: this is a tripwire, the frame is for a browser.
 */

describe('the own profile on a page narrower than the old 1100 px floor gave', () => {
  const tokens = read('styles/tokens.css');
  // The page and its editing bar, one stylesheet as the screen wears it.
  const page = style(read('routes/profile/Profile.svelte')) + style(read('routes/profile/ProfileEditBar.svelte'));
  const header = style(read('routes/profile/ProfileHeader.svelte'));
  const canvas = style(read('lib/components/ProfileCanvas.svelte'));
  const grid = style(read('lib/components/profile/BlockGrid.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-3', '--space-4', '--page-x']) vars[name] = declared(tokens, name);
  const len = (expr: string) => rem(expr, vars);

  const STEP = 'page (width < 102.8rem)';
  const sideWidth = len(declared(body(page, '.side'), 'width'));
  const workspaceGap = len(declared(body(page, '.workspace'), 'gap'));
  const canvasPad = len(declared(body(canvas, '.canvas'), 'padding').split(/\s+/)[1]);
  const [barPadY, barPadX] = declared(body(page, '.topbar'), 'padding').split(/\s+/).map(len);
  const barEdge = len(/^(\S+) solid/.exec(declared(body(page, '.topbar'), 'border'))?.[1] ?? 'none');

  const sizeQueries = (css: string) => blocks(css).filter((b) => /width|height/.test(b.query));
  // A part's own container step, in rem: `(max-width: 90rem)` → 90.
  const ownStep = (css: string) => {
    const steps = sizeQueries(css).filter((b) => b.at === 'container' && /^\(max-width: [\d.]+rem\)$/.test(b.query));
    expect(steps.map((b) => b.query)).toHaveLength(1);
    return { at: Number(/([\d.]+)rem/.exec(steps[0]?.query ?? '')?.[1]), rules: steps[0]?.rules ?? '' };
  };

  // The canvas's width in a window `px` wide at `scale`, the panel beside it: the page column less the
  // page's insets, the panel and the gap between them.
  const canvasAt = (px: number, scale = 1) => pageAt(px, scale) - 2 * len('var(--page-x)') - sideWidth - workspaceGap;
  const WINDOWS = [...LEAST_WINDOWS, { px: 1099, scale: 1 }, { px: 1141, scale: 1 }, { px: 1267, scale: 1 }];
  const at = (w: { px: number; scale: number }) => `${w.px}px at ${w.scale}`;

  it('reads a sane geometry', () => {
    expect(sideWidth).toBe(30);
    expect(canvasPad).toBe(2);
    expect(barPadY).toBeCloseTo(1.2);
    expect(barPadX).toBeCloseTo(1.6);
    expect(barEdge).toBeCloseTo(0.1);
    expect(declared(body(header, '.profile-header'), 'container-type')).toBe('inline-size');
    expect(declared(body(grid, '.grid'), 'container-type')).toBe('inline-size');
  });

  it('holds one width step on the page, on the page column, and none by height', () => {
    expect(sizeQueries(page).map((b) => `${b.at} ${b.query}`)).toEqual([`container ${STEP}`]);
  });

  it('switches where the window step did at the default scale with the rail (1099 / 1100 px), and over the full sidebar’s band up to 1267 px', () => {
    expect(widestWindow(STEP, 1, true)).toBe(1099);
    expect(widestWindow(STEP, 1, false)).toBe(1267);
    for (const w of WINDOWS) expect(pageStepApplies(STEP, pageAt(w.px, w.scale)), at(w)).toBe(true);
    for (const px of [1100, 1140, 1268]) expect(pageStepApplies(STEP, pageAt(px)), `${px}px`).toBe(false);
  });

  it('keeps the panel beside the canvas at every width: no rule moves or widens it', () => {
    for (const b of sizeQueries(page)) {
      expect(b.rules, b.query).not.toMatch(/\.side\b|\.workspace\b|flex-direction|column-reverse/);
    }
    expect(declared(body(page, '.side'), 'flex-shrink')).toBe('0');
    expect(declared(body(page, '.side'), 'position')).toBe('sticky');
  });

  it('steps the header and the blocks by their own width in rem, so the steps follow the scale', () => {
    expect(ownStep(header).at).toBe(90);
    expect(ownStep(grid).at).toBe(64);
    expect(sizeQueries(header).filter((b) => b.at === 'media')).toEqual([]);
    expect(sizeQueries(grid).filter((b) => b.at === 'media')).toEqual([]);
  });

  for (const w of WINDOWS) {
    it(`gives the canvas's parts their one-column forms at ${at(w)}`, () => {
      const inside = canvasAt(w.px, w.scale) - 2 * canvasPad;
      // The header's row wraps under its own container step, the right part on a line of its own.
      expect(inside, `header ${inside.toFixed(1)}rem`).toBeLessThanOrEqual(ownStep(header).at);
      expect(declared(body(ownStep(header).rules, '.head'), 'flex-wrap')).toBe('wrap');
      expect(declared(body(ownStep(header).rules, '.right'), 'width')).toBe('100%');
      // The blocks stand one per line under theirs.
      expect(inside, `grid ${inside.toFixed(1)}rem`).toBeLessThanOrEqual(ownStep(grid).at);
      expect(declared(body(ownStep(grid).rules, '.cell'), 'grid-column')).toBe('span 6');
    });
  }

  it("puts the bar's text on a line of its own under the step, the buttons wrapping after it at the end", () => {
    const narrow = under(page, STEP);
    expect(declared(body(narrow, '.topbar'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(narrow, '.topbar'), 'justify-content')).toBe('flex-end');
    expect(declared(body(narrow, '.topbar-text'), 'flex-basis')).toBe('100%');
    // The text keeps its own wrapping; the bar keeps one gap for its rows and its buttons.
    expect(declared(body(page, '.topbar-sub'), 'overflow-wrap')).toBe('anywhere');
    expect(declared(body(page, '.topbar'), 'gap')).toBe('var(--space-3)');
    // At the least window the text's line is the whole bar.
    const row = canvasAt(960) - 2 * canvasPad - 2 * barPadX - 2 * barEdge;
    expect(row).toBeCloseTo(43.4);
  });

  it("lets the header's buttons wrap inside its row under its container step, never standing out of it", () => {
    const rules = ownStep(header).rules;
    expect(declared(body(rules, '.head-actions'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(rules, '.head-actions'), 'max-width')).toBe('100%');
    expect(declared(body(rules, '.right'), 'width')).toBe('100%');
    expect(rules).not.toMatch(/display\s*:\s*none|visibility\s*:\s*hidden/);
    // Wider than the step the row keeps its one line: nothing outside the step lets it wrap.
    const outside = header.replace(/@container[\s\S]*$/, '');
    expect(declared(body(outside, '.head-actions'), 'flex-shrink')).toBe('0');
    expect(body(outside, '.head-actions')).not.toMatch(/flex-wrap/);
  });
});
