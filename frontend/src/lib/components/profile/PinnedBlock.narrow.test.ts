import { describe, expect, it } from 'vitest';
import { blocks, body, declared, LEAST_WINDOWS, pageAt, read, rem, style, under } from '../../testing/shellGeometry';

/**
 * The pinned game on a narrow block. Its picture is 16:9 of the block's width, and the words over it
 * stand on a plate that fades in above them: on a third-width block a two-line title, the fade and the
 * meta covered the whole picture. Under a width step of its own, in rem on the block, the fade is
 * shorter and the title keeps one line with an ellipsis (the whole title stays in the text, read out
 * in full). The step sits above every third-width block of a grid that has columns and under every
 * half-width or full one, viewing and editing, so the wider sizes keep their look. jsdom lays nothing
 * out: a tripwire, the frame is for a browser.
 */

describe('the pinned game on a narrow block', () => {
  const tokens = read('styles/tokens.css');
  const pinned = style(read('lib/components/profile/PinnedBlock.svelte'));
  const grid = style(read('lib/components/profile/BlockGrid.svelte'));
  const canvas = style(read('lib/components/ProfileCanvas.svelte'));
  const page = style(read('routes/profile/Profile.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-1', '--space-2', '--space-4', '--space-5', '--space-6', '--space-12', '--font-xs', '--font-xl', '--page-x']) vars[name] = declared(tokens, name);
  const len = (expr: string) => rem(expr, vars);

  const sizeSteps = (css: string) => blocks(css).filter((b) => /width|height/.test(b.query));
  const steps = sizeSteps(pinned);
  const query = steps[0]?.query ?? '';
  const edge = Number(/^pinned \(width < ([\d.]+)rem\)$/.exec(query)?.[1]);
  const narrow = steps[0]?.rules ?? '';

  // The grid stands one block per line at and under its own step; above it, in columns.
  const columns = Number(/\(max-width: ([\d.]+)rem\)/.exec(sizeSteps(grid)[0]?.query ?? '')?.[1]);
  const viewGap = len(declared(body(grid, '.grid'), 'gap'));
  const editGap = len(declared(body(grid, '.grid.editing'), 'gap'));
  // While editing a block stands in a frame: its padding and its hairline on each side.
  const frame = 2 * len(declared(body(grid, '.frame'), 'padding')) + 2 * 0.1;
  const narrowest = (share: 2 | 3, editing: boolean) => {
    const gap = editing ? editGap : viewGap;
    return (columns - (share - 1) * gap) / share - (editing ? frame : 0);
  };

  it('reads a sane geometry', () => {
    expect(columns).toBe(64);
    expect([viewGap, editGap, frame]).toEqual([2.4, 1.6, expect.closeTo(1.8)]);
    expect(narrowest(3, false)).toBeCloseTo(19.73, 2);
    expect(narrowest(2, true)).toBeCloseTo(29.4, 2);
  });

  it('is one width step in rem on the block itself, none by the window or by height', () => {
    expect(declared(body(pinned, '.pinned'), 'container')).toBe('pinned / inline-size');
    expect(steps.map((b) => `${b.at} ${b.query}`)).toEqual([`container ${query}`]);
    expect(edge).toBeGreaterThan(0);
  });

  it('takes every third-width block of a grid with columns, and no half-width or full one', () => {
    for (const editing of [false, true]) {
      expect(narrowest(3, editing), `third, editing ${editing}`).toBeLessThan(edge);
      expect(narrowest(2, editing), `half, editing ${editing}`).toBeGreaterThanOrEqual(edge);
    }
    // One block per line: the least window at every scale, editing, the panel beside the canvas.
    const side = len(declared(body(page, '.side'), 'width'));
    const workspaceGap = len(declared(body(page, '.workspace'), 'gap'));
    const canvasPad = len(declared(body(canvas, '.canvas'), 'padding').split(/\s+/)[1]);
    for (const w of LEAST_WINDOWS) {
      const full = pageAt(w.px, w.scale) - 2 * len('var(--page-x)') - side - workspaceGap - 2 * canvasPad - frame;
      expect(full, `${w.px}px at ${w.scale}`).toBeGreaterThanOrEqual(edge);
    }
  });

  it('under the step, shortens the fade and keeps the title on one line with an ellipsis', () => {
    const wide = len(declared(body(pinned, '.info'), '--plate-fade'));
    const short = len(declared(body(narrow, '.info'), '--plate-fade'));
    expect(short).toBeLessThan(wide);
    const title = body(narrow, '.title');
    expect(declared(title, 'white-space')).toBe('nowrap');
    expect(declared(title, 'overflow')).toBe('hidden');
    expect(declared(title, 'text-overflow')).toBe('ellipsis');
    // The step changes nothing else: the plate's colours, padding and the gradient follow the variable.
    expect(narrow.match(/[\w-]+\s*:/g)?.map((d) => d.replace(/\s*:$/, ''))).toEqual(['--plate-fade', 'white-space', 'overflow', 'text-overflow']);
  });

  it('keeps the wider sizes as they were: the long fade and the title that wraps', () => {
    expect(declared(body(pinned, '.info'), '--plate-fade')).toBe('var(--space-12)');
    const title = body(pinned, '.title');
    expect(declared(title, 'overflow-wrap')).toBe('anywhere');
    expect(title).not.toMatch(/white-space|text-overflow|line-clamp/);
  });

  // The words' box: eyebrow and meta at the body's 1.5, the title's lines at its 1.2, the gaps between
  // them and the plate's foot padding. What is left of the 16:9 picture above the fade is the art seen.
  it('leaves picture above the fade on the narrowest third-width block, where it left none', () => {
    const info = body(pinned, '.info');
    const pad = declared(info, 'padding').split(/\s+/);
    const foot = len(pad[2] ?? pad[0]);
    const gap = len(declared(info, 'gap'));
    const words = (lines: number) => 2 * len('var(--font-xs)') * 1.5 + lines * len('var(--font-xl)') * 1.2 + 2 * gap + foot;
    const art = (narrowest(3, false) * 9) / 16;
    const before = art - words(2) - len('var(--space-12)');
    const after = art - words(1) - len(declared(body(narrow, '.info'), '--plate-fade'));
    expect(before).toBeLessThan(0);
    expect(after).toBeGreaterThan(0);
  });
});
