/**
 * The arithmetic of a windowed list: a long list laid out in rows of `columns` items (a grid, or a
 * list of one column), of which only the rows near the viewport are drawn, each at the offset it has
 * in the whole list, so the scrollbar and the scroll position behave as if the whole list were there.
 * A row not measured yet takes `estimate`; a row once drawn takes what it measured.
 * lib/utils/recycledList.svelte.ts reads the page and binds its pool of rows to the window.
 */

export interface RowLayout {
  /** Items in the list. */
  count: number;
  /** Items per row, at least 1. */
  columns: number;
  /** Measured height of each row, without the gap; a row not measured takes `estimate`. */
  heights: readonly (number | undefined)[];
  estimate: number;
  /** Space between two rows. */
  gap: number;
}

interface Viewport {
  /** The viewport's top edge, from the list's top: negative while the list starts below it. */
  top: number;
  height: number;
  /** How far past either edge of the viewport rows stay mounted. */
  overscan: number;
}

export function rowsOf(count: number, columns: number): number {
  return count > 0 ? Math.ceil(count / Math.max(1, columns)) : 0;
}

function heightOf(layout: RowLayout, row: number): number {
  return layout.heights[row] ?? layout.estimate;
}

/** `tops[r]` is where row r starts, from the list's top; `tops[rows]` is the total height plus one gap. */
export function rowTops(layout: RowLayout): number[] {
  const rows = rowsOf(layout.count, layout.columns);
  const tops = new Array<number>(rows + 1);
  tops[0] = 0;
  for (let row = 0; row < rows; row++) tops[row + 1] = tops[row] + heightOf(layout, row) + layout.gap;
  return tops;
}

export function totalHeight(layout: RowLayout, tops: readonly number[] = rowTops(layout)): number {
  const rows = rowsOf(layout.count, layout.columns);
  return rows > 0 ? tops[rows] - layout.gap : 0;
}

/** Where the row holding item `index` starts, from the list's top. */
export function itemTop(layout: RowLayout, index: number): number {
  const row = Math.floor(index / Math.max(1, layout.columns));
  let top = 0;
  for (let r = 0; r < row; r++) top += heightOf(layout, r) + layout.gap;
  return top;
}

/** Rows `[start, end)`; empty when `end <= start`. */
export type RowRange = readonly [number, number];

/** The rows across the viewport and its overscan. */
export function rowRange(layout: RowLayout, view: Viewport, tops: readonly number[] = rowTops(layout)): RowRange {
  const rows = rowsOf(layout.count, layout.columns);
  const low = view.top - view.overscan;
  const high = view.top + view.height + view.overscan;
  let first = 0;
  let end = rows;
  while (first < end) {
    const mid = Math.floor((first + end) / 2);
    if (tops[mid] + heightOf(layout, mid) <= low) first = mid + 1;
    else end = mid;
  }
  let last = first;
  while (last < rows && tops[last] < high) last++;
  return [first, last];
}

/**
 * The rows to mount next while the viewport moves: every row across the viewport (`seen`), the rows
 * already mounted that are still within the overscan (`full`), and at most `step` more on either side
 * toward the overscan's edges. A fast flick then mounts what comes into view and little else, instead of
 * a whole overscan of rows it leaves again a few frames later; once the viewport rests, the overscan
 * fills `step` rows a frame. Nothing mounted yet, or no row in view: the whole of `full`.
 */
export function stepRange(mounted: RowRange | undefined, seen: RowRange, full: RowRange, step: number): RowRange {
  const empty = (range: RowRange | undefined) => !range || range[1] <= range[0];
  if (empty(mounted) || empty(full)) return full;
  const kept: RowRange = [Math.max((mounted as RowRange)[0], full[0]), Math.min((mounted as RowRange)[1], full[1])];
  let start: number;
  let end: number;
  // Only the overscan reaches the list (the viewport is past one of its ends): no flick runs through it.
  if (empty(seen) && empty(kept)) return full;
  if (empty(kept)) [start, end] = seen;
  else if (empty(seen)) [start, end] = kept;
  else [start, end] = [Math.min(seen[0], kept[0]), Math.max(seen[1], kept[1])];
  return [Math.max(full[0], start - step), Math.min(full[1], end + step)];
}

/**
 * A pool of row slots bound to the rows `want`: `slots[s]` is the row slot `s` shows, -1 for none. A
 * slot already on a wanted row keeps it; a wanted row no slot shows takes a slot whose row is not
 * wanted, the one farthest from row `near` first (a row just left stays where a turn back finds it);
 * a slot is added only when none is free. A slot on a row past `rows` is freed. Slots keep their place
 * in the pool: the element showing a slot is kept and shows another row.
 */
export function bindSlots(slots: readonly number[], want: Iterable<number>, rows: number, near: number): number[] {
  const next = slots.map((row) => (row >= 0 && row < rows ? row : -1));
  const wanted = new Set<number>();
  for (const row of want) if (row >= 0 && row < rows) wanted.add(row);
  const shown = new Set(next.filter((row) => wanted.has(row)));
  const free = next
    .map((row, slot) => ({ row, slot }))
    .filter(({ row }) => !wanted.has(row))
    .sort((a, b) => (a.row < 0 ? Infinity : Math.abs(a.row - near)) - (b.row < 0 ? Infinity : Math.abs(b.row - near)))
    .reverse()
    .map(({ slot }) => slot);
  for (const row of [...wanted].sort((a, b) => a - b)) {
    if (shown.has(row)) continue;
    const slot = free.shift();
    if (slot === undefined) next.push(row);
    else next[slot] = row;
  }
  return next;
}

/** The first item of the row across `top` (from the list's top); none while the list's top is below it. */
export function anchorAt(layout: RowLayout, top: number): number | undefined {
  if (top <= 0) return undefined;
  const rows = rowsOf(layout.count, layout.columns);
  let y = 0;
  for (let row = 0; row < rows; row++) {
    y += heightOf(layout, row) + layout.gap;
    if (y > top) return row * Math.max(1, layout.columns);
  }
  return undefined;
}
