import { describe, expect, it } from 'vitest';
import { attributes, hasSpread, usesIn, type Use } from '../testing/markup';
import { frontendSources } from '../testing/sources';

/**
 * A bar whose amount is unknown (`indeterminate`) claims no value and does not say `valueText`, which
 * may still hold the last number: without `pendingText` a screen reader hears a busy bar with a name
 * and nothing else. So every ProgressBar of the main window that can be indeterminate says what it
 * waits on through `pendingText`, or is `decorative` (the control it sits in says it). One that cannot
 * yet is pinned here by file, with why; a pin above its file's count fails, so a fixed site lowers it.
 *
 * Limit: see lib/testing/markup.ts. A spread is refused: it would hide both props. Big Picture, the
 * showcase and the test harnesses are not on this path.
 */

interface Pin {
  count: number;
  why: string;
}

const PINNED: Record<string, Pin> = {};

const OFF_PATH = (path: string) => path.startsWith('lib/bigpicture/') || path.startsWith('lib/testing/') || path.startsWith('routes/showcase/');

const callers = Object.entries(frontendSources).filter(([path]) => path.endsWith('.svelte') && !OFF_PATH(path));
const uses = callers.flatMap(([path, text]) => usesIn(path, text, 'ProgressBar'));

/** A bar that can be indeterminate and says nothing while it is: no `pendingText`, not decorative. */
function silent(tag: string): boolean {
  if (hasSpread(tag)) return true;
  const own = attributes(tag);
  const can = own.has('indeterminate') && own.get('indeterminate') !== '{false}';
  return can && !own.has('pendingText') && !own.has('decorative');
}

function counts(): Record<string, number> {
  const out: Record<string, number> = {};
  for (const { path, tag } of uses) if (silent(tag)) out[path] = (out[path] ?? 0) + 1;
  return out;
}

const where = ({ path, tag }: Use) => `${path}: ${tag.replace(/\s+/g, ' ')}`;

describe('ProgressBar call sites', () => {
  it('reads them', () => {
    expect(uses.length).toBe(callers.reduce((count, [, text]) => count + (text.match(/<ProgressBar\b/g)?.length ?? 0), 0));
    expect(uses.filter(({ tag }) => attributes(tag).has('indeterminate')).length).toBeGreaterThanOrEqual(5);
  });

  it('tells a waiting bar that says what it waits on from one that says nothing', () => {
    expect(silent('<ProgressBar value={0} indeterminate label="Logs" />')).toBe(true);
    expect(silent('<ProgressBar value={v} indeterminate={busy} label="Logs" valueText={text} />')).toBe(true);
    expect(silent('<ProgressBar value={v} {indeterminate} label="Logs" />')).toBe(true);
    expect(silent('<ProgressBar {...bar} />')).toBe(true);
    expect(silent('<ProgressBar\n  value={v}\n  indeterminate={busy}\n  label="Logs"\n  pendingText={stage}\n/>')).toBe(false);
    expect(silent('<ProgressBar value={v} indeterminate={busy} stretch decorative />')).toBe(false);
    expect(silent('<ProgressBar value={v} label="Logs" valueText={text} />')).toBe(false);
    expect(silent('<ProgressBar value={v} indeterminate={false} label="Logs" />')).toBe(false);
  });

  it('finds no waiting bar of the main window that says nothing, beyond its pin, and no pin above its count', () => {
    const found = counts();
    const over = uses.filter(({ path, tag }) => silent(tag) && (found[path] ?? 0) > (PINNED[path]?.count ?? 0)).map(where);
    const stale = Object.entries(PINNED)
      .filter(([path, pin]) => pin.count > (found[path] ?? 0))
      .map(([path, pin]) => `${path}: pinned ${pin.count}, found ${found[path] ?? 0}: lower the pin`);
    expect(over).toEqual([]);
    expect(stale).toEqual([]);
  });

  it('gives every pin a reason', () => {
    expect(Object.entries(PINNED).filter(([, pin]) => pin.count < 1 || !pin.why.trim())).toEqual([]);
  });
});
