import { describe, expect, it } from 'vitest';
import { blocks, body, declared, LEAST_WINDOWS, pageAt, pageStepApplies, read, rem, style, under, widestWindow } from '../../lib/testing/shellGeometry';

/**
 * The disk usage page on a page narrower than the old 1100 px floor gave: the least window at every
 * interface scale, up to 1099 px at the default scale with the rail and up to 1267 px with the full
 * sidebar. A row keeps its last played date, its size and its actions on one line beside its title
 * only on a wider page; under the step the title, the path and the reason take the row's first line
 * whole and the rest follows on a line under them, at the end, so the title never narrows to a few
 * letters a line. The step is a container query on the page column (AppShell.svelte), in rem; widths
 * are read from the styles in rem. jsdom lays nothing out: this is a tripwire, the frame is for a
 * browser.
 */

describe('the disk usage rows on a page narrower than the old 1100 px floor gave', () => {
  const tokens = read('styles/tokens.css');
  const global = read('styles/global.css');
  const row = style(read('routes/diskusage/UsageRow.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-2', '--space-3', '--space-4', '--space-5', '--page-x']) vars[name] = declared(tokens, name);
  const len = (expr: string) => rem(expr, vars);

  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  const base = body(row, '.row');
  const [padY, padX] = declared(base, 'padding').split(/\s+/).map(len);
  const edge = len(/^(\S+) solid/.exec(declared(base, 'border'))?.[1] ?? 'none');
  const gap = len(declared(base, 'gap'));
  const played = len(declared(body(row, '.played'), 'width'));
  const size = len(declared(body(row, '.size'), 'width'));
  const actions = len(declared(body(row, '.actions'), 'min-width'));

  const STEP = 'page (width < 102.8rem)';
  const sizeQueries = blocks(row).filter((b) => /width|height/.test(b.query));
  const narrow = () => under(row, STEP);

  // A row's content box in a window `px` wide at `scale`: the page column less the page's scrollbar
  // and insets, the row's border and padding.
  const rowAt = (px: number, scale = 1) => pageAt(px, scale) - scrollbar - 2 * len('var(--page-x)') - 2 * edge - 2 * padX;
  // The windows the step covers: the least at every scale, the old floor's edge with the rail, the
  // full sidebar from the rail's edge up to its page at the old floor's width.
  const WINDOWS = [...LEAST_WINDOWS, { px: 1099, scale: 1 }, { px: 1141, scale: 1 }, { px: 1267, scale: 1 }];
  const at = (w: { px: number; scale: number }) => `${w.px}px at ${w.scale}`;

  it('reads a sane geometry', () => {
    expect(scrollbar).toBe(1);
    expect(padY).toBe(1.6);
    expect(padX).toBe(2);
    expect(edge).toBeCloseTo(0.1);
    expect(gap).toBe(2);
    expect([played, size, actions]).toEqual([12, 10, 12]);
    expect(rowAt(960)).toBeCloseTo(77.2);
  });

  it('holds one width step, on the page column, and none by height', () => {
    expect(sizeQueries.map((b) => `${b.at} ${b.query}`)).toEqual([`container ${STEP}`]);
  });

  it('switches where the window step did at the default scale with the rail (1099 / 1100 px), and over the full sidebar’s band up to 1267 px', () => {
    expect(widestWindow(STEP, 1, true)).toBe(1099);
    expect(widestWindow(STEP, 1, false)).toBe(1267);
    for (const w of WINDOWS) expect(pageStepApplies(STEP, pageAt(w.px, w.scale)), at(w)).toBe(true);
    for (const px of [1100, 1140, 1268]) expect(pageStepApplies(STEP, pageAt(px)), `${px}px`).toBe(false);
  });

  it('keeps the one-line row on a wider page: nothing outside the step lets it wrap', () => {
    expect(base).not.toMatch(/flex-wrap/);
    expect(declared(body(row, '.main'), 'flex')).toBe('1');
    expect(declared(base, 'align-items')).toBe('center');
  });

  // On one line the parts of fixed width (the date, the size, the actions and four gaps) take 42rem of
  // 77.2 at the least window: the title, its path and up to five marks shared what was left, the marks first.
  it('gives the title, the path and the reason a line of their own under the step', () => {
    expect(played + size + actions + 4 * gap).toBe(42);
    expect(declared(body(narrow(), '.row'), 'flex-wrap')).toBe('wrap');
    expect(declared(body(narrow(), '.main'), 'flex-basis')).toBe('100%');
  });

  it('puts the marks, the date, the size and the actions on the next line, at the end, hiding none', () => {
    expect(declared(body(narrow(), '.row'), 'justify-content')).toBe('flex-end');
    expect(declared(body(narrow(), '.row'), 'row-gap')).toBe('var(--space-3)');
    expect(narrow()).not.toMatch(/display\s*:\s*none|visibility\s*:\s*hidden|\.played|\.size|\.actions|\.badges/);
  });

  it('fits the second line’s parts of fixed width in the row on every page the step covers', () => {
    const line = played + size + actions + 3 * gap;
    expect(declared(body(narrow(), '.row'), 'flex-wrap')).toBe('wrap');
    for (const w of WINDOWS) expect(line, `${line}rem in ${rowAt(w.px, w.scale).toFixed(1)}rem at ${at(w)}`).toBeLessThanOrEqual(rowAt(w.px, w.scale));
  });
});
