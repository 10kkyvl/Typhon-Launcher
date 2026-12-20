import { describe, expect, it } from 'vitest';
import { anchorAt, bindSlots, itemTop, rowRange, rowTops, stepRange, totalHeight, type RowLayout } from './rowWindow';

const layout = (patch: Partial<RowLayout> = {}): RowLayout => ({ count: 100, columns: 4, heights: [], estimate: 300, gap: 20, ...patch });

describe('the rows a window binds', () => {
  it('takes the rows across the viewport and the overscan on either side, no more', () => {
    // Rows every 320 px: row 10 starts at 3200.
    expect(rowRange(layout(), { top: 3200, height: 640, overscan: 320 })).toEqual([9, 13]);
    expect(totalHeight(layout())).toBe(25 * 300 + 24 * 20);
  });

  it('places each row where the whole list has it, with measured and estimated rows mixed', () => {
    const heights = Array.from({ length: 25 }, (_, row) => (row % 3 === 0 ? 280 + row : undefined));
    const rows = layout({ heights, gap: 24 });
    const tops = rowTops(rows);
    for (let row = 0; row < 25; row++) expect(tops[row]).toBeCloseTo(itemTop(rows, row * 4), 6);
    expect(tops[25] - rows.gap).toBeCloseTo(totalHeight(rows), 6);
  });

  it('shares the row offsets across both ranges and total height without walking from the top', () => {
    let reads = 0;
    const heights = new Proxy(Array(600).fill(300), {
      get(target, key, receiver) {
        if (typeof key === 'string' && /^\d+$/.test(key)) reads++;
        return Reflect.get(target, key, receiver);
      },
    });
    const rows = layout({ count: 600, columns: 1, heights });
    const tops = rowTops(rows);
    reads = 0;
    const view = { top: 590 * 320, height: 640 };
    expect(rowRange(rows, { ...view, overscan: 320 }, tops)).toEqual([589, 593]);
    expect(rowRange(rows, { ...view, overscan: 0 }, tops)).toEqual([590, 592]);
    expect(totalHeight(rows, tops)).toBe(600 * 320 - 20);
    expect(reads).toBeLessThan(30);
  });

  it('takes nothing of an empty list', () => {
    expect(rowRange(layout({ count: 0 }), { top: 0, height: 800, overscan: 400 })).toEqual([0, 0]);
    expect(totalHeight(layout({ count: 0 }))).toBe(0);
  });

  it('takes the partial last row', () => {
    expect(rowRange(layout({ count: 10 }), { top: 0, height: 2000, overscan: 0 })).toEqual([0, 3]);
  });

  it('takes nothing while the viewport is above or below the list', () => {
    const rows = layout();
    for (const top of [-3000, totalHeight(rows) + 500]) {
      const [start, end] = rowRange(rows, { top, height: 800, overscan: 400 });
      expect(end).toBeLessThanOrEqual(start);
    }
  });
});

describe('a change of columns', () => {
  it('keeps the item at the viewport top in the window, at the top where that item now starts', () => {
    const four = layout({ count: 600 });
    const six = layout({ count: 600, columns: 6 });
    const top = 12345;
    // The first item of the row across the viewport's top: rows every 320 px, row 38.
    const item = 38 * 4;
    const into = top - itemTop(four, item);

    const [start, end] = rowRange(six, { top: itemTop(six, item) + into, height: 800, overscan: 0 });

    const row = Math.floor(item / 6);
    expect(start).toBe(row);
    expect(end).toBeGreaterThan(row);
  });
});

describe('the rows mounted next while the viewport moves', () => {
  it('mounts the whole overscan at once when nothing is mounted yet', () => {
    expect(stepRange(undefined, [10, 12], [8, 15], 1)).toEqual([8, 15]);
    expect(stepRange([0, 0], [10, 12], [8, 15], 1)).toEqual([8, 15]);
  });

  it('after a jump, mounts the rows in view and one more on either side', () => {
    expect(stepRange([0, 5], [40, 43], [37, 46], 1)).toEqual([39, 44]);
  });

  it('keeps the mounted rows still within the overscan, joins them to the rows in view and grows a row a side', () => {
    expect(stepRange([30, 37], [34, 36], [31, 39], 1)).toEqual([31, 38]);
    expect(stepRange([31, 38], [34, 36], [31, 39], 1)).toEqual([31, 39]);
  });

  it('stops growing at the overscan', () => {
    expect(stepRange([31, 39], [34, 36], [31, 39], 1)).toEqual([31, 39]);
  });

  it('mounts the whole overscan when no row is in view and none of the mounted ones is kept', () => {
    expect(stepRange([50, 55], [0, 0], [0, 3], 1)).toEqual([0, 3]);
  });
});

describe('the item at the viewport top', () => {
  it('is the first item of the row across it, gap included; none while the list starts below it', () => {
    expect(anchorAt(layout(), 3300)).toBe(40);
    expect(anchorAt(layout(), 3170)).toBe(36);
    expect(anchorAt(layout(), 3190)).toBe(36);
    expect(anchorAt(layout(), 0)).toBeUndefined();
    expect(anchorAt(layout({ count: 0 }), 500)).toBeUndefined();
  });
});

describe('bindSlots', () => {
  it('keeps a slot on a row still wanted and binds a row that came in to the slot farthest from the window', () => {
    // Rows 10 to 14 shown; the window moved to rows 12 to 16.
    const next = bindSlots([10, 11, 12, 13, 14], [12, 13, 14, 15, 16], 100, 14);
    expect(next.slice(2)).toEqual([12, 13, 14]);
    expect(next).toEqual([15, 16, 12, 13, 14]);
  });

  it('leaves a slot whose row is not wanted on it while no row needs it', () => {
    expect(bindSlots([3, 4, 5, 6], [4, 5], 100, 4)).toEqual([3, 4, 5, 6]);
  });

  it('adds a slot only when every slot shows a wanted row', () => {
    expect(bindSlots([0, 1], [0, 1, 2, 3], 100, 1)).toEqual([0, 1, 2, 3]);
  });

  it('frees a slot past the last row and binds it before any other', () => {
    expect(bindSlots([8, 9, 50], [8, 9], 10, 9)).toEqual([8, 9, -1]);
    expect(bindSlots([2, 9, 50], [8, 9], 10, 8)).toEqual([2, 9, 8]);
  });
});
