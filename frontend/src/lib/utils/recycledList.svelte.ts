import { flushSync, untrack } from 'svelte';
import type { Attachment } from 'svelte/attachments';
import { on } from 'svelte/events';
import { get } from 'svelte/store';
import { focusableIn, focusQuietly } from '../layers/focus';
import { recallRoute, route, stashRoute } from '../stores/router';
import { anchorAt, bindSlots, itemTop, rowRange, rowsOf, rowTops, stepRange, totalHeight, type RowLayout, type RowRange } from './rowWindow';

// Full game lists already cost more to render at 60 items than larger windowed collections.
export const FULL_GAME_LIST_LIMIT = 32;

export interface RecycledListOptions {
  /** Items in the list; read inside an effect, so a change re-lays the window. */
  count: () => number;
  /** Who item `index` is (a game's id). Read reactively: focus never stays on a slot that shows another item. */
  keyOf: (index: number) => string | undefined;
  /** Where the item `key` stands now; -1 when it left the list. */
  indexOf: (key: string) => number;
  /** Height of a row, in px, before any row was measured. */
  estimate: number;
  /**
   * Items per row. Without it the list is a grid measured the way `repeat(auto-fill, minmax(<min>,
   * 1fr))` lays it out: `<min>` is the width of the list's `[data-probe]` child.
   */
  columns?: number;
  /** A route stash slot: the measured rows outlive the page, so the way back lands where it was. */
  memory?: string;
  /** An element whose row stays bound while it is there (what an open menu was opened on). */
  hold?: () => Element | null | undefined;
  /** Shared by lists that show the same items in turn (a grid and its list view): see `SharedPlace`. */
  place?: SharedPlace;
  /** Rows brought in while the list is dragged fast are drawn as placeholders (`RowSlot.placeholder`). */
  placeholders?: boolean;
  /** Keep a shorter offscreen buffer at the top of the page. */
  compactStart?: boolean;
  /** Target items per frame on first entry at the top, in whole rows (at least one). */
  initialBatchSize?: number;
  /** Release unused slots near the ends instead of retaining their decoded covers. */
  releaseSpare?: boolean;
  /** A roving list manages its own keyboard order. Keep its single Tab stop mounted. */
  rovingIndex?: () => number;
}

/**
 * Where the list that left the page stood: the item across the viewport's top, by key. The other list
 * attached in the same update (the view switched) brings that item's row to the viewport's top
 * before the page paints; a scroll position in px means another item in a view of other rows.
 */
export interface SharedPlace {
  left?: { key: string; by: object };
}

/** A slot of the pool, and the row it shows: items `items`, `top` px down the list, `height` tall. */
export interface RowSlot {
  slot: number;
  row: number;
  top: number;
  height: number;
  items: readonly number[];
  /** The items the slot's elements are bound to: `items`, but in a placeholder whatever they showed before, or none. */
  cards: readonly number[];
  /**
   * Brought in while the list was dragged fast: drawn as one placeholder per item over its elements,
   * which stay hidden, unmeasured and without `data-index`, bound to `cards`, until the drag rests.
   */
  placeholder: boolean;
}

interface Memory {
  columns: number;
  heights: (number | undefined)[];
  estimate: number;
  gap: number;
}

export type RecycledList = ReturnType<typeof createRecycledList>;

// Rows bound past the viewport per frame on either side while the overscan fills.
const STEP = 1;
// One fast step is a jump (End, a click in the track). Two in a row are a drag.
const FAST_VIEWPORTS_PER_SECOND = 24;
// From the drag's last fast frame to the binding of the rows in view: longer than a hand's pause
// mid-drag, short enough to read as a stop.
const SETTLE_MS = 100;

function scrollParent(node: HTMLElement): HTMLElement {
  let parent = node.parentElement;
  while (parent && !/auto|scroll/.test(getComputedStyle(parent).overflowY)) parent = parent.parentElement;
  return parent ?? document.documentElement;
}

// The list's top in the scroller's content, by layout offsets, so a page's entrance transform does
// not move it; by the boxes where no offset chain reaches the scroller.
function offsetIn(node: HTMLElement, scroller: HTMLElement): number {
  let top = 0;
  let at: HTMLElement | null = node;
  while (at && at !== scroller) {
    top += at.offsetTop;
    const parent: Element | null = at.offsetParent;
    if (!(parent instanceof HTMLElement)) break;
    if (parent !== scroller) top += parent.clientTop;
    at = parent;
  }
  if (at === scroller) return top;
  return node.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop - scroller.clientTop;
}

const px = (value: string) => {
  const n = parseFloat(value);
  return Number.isFinite(n) ? n : 0;
};

const sizeOf = (entry: ResizeObserverEntry) => {
  const box = entry.borderBoxSize?.[0];
  return box ? { width: box.inlineSize, height: box.blockSize } : { width: entry.contentRect.width, height: entry.contentRect.height };
};

interface Held {
  key: string;
  index: number;
  stop: number;
  after: string | undefined;
  cell: HTMLElement;
}

const fallen = () => {
  const active = document.activeElement;
  return !active || active === document.body || !active.isConnected;
};

const sameItems = (a: readonly number[], b: readonly number[]) => a.length === b.length && a.every((item, i) => item === b[i]);

/**
 * A long list (a grid, or one column) drawn by a fixed pool of row elements: each slot of the pool is
 * placed at its row's offset (`top`, as a transform) and shows that row's items; when the viewport
 * moves, a slot whose row left the window is bound to a row that came in, so a scroll step changes
 * the text and pictures of elements already on the page instead of creating and destroying cards.
 * The rows are out of flow: binding a row lays out that row, not the list.
 *
 * Created once in the component's init. The list's element takes `{@attach list.attach}`, the height
 * `total` and, for a grid, `--columns` (`grid-template-columns: repeat(var(--columns), minmax(0,
 * 1fr))` on each row) and a `[data-probe]` child as wide as one column at its narrowest. It renders
 * `rows` keyed by `slot`, each a direct child with `data-slot`, `top` as its offset and `height` as its
 * height, sized and laid out apart from the page (`contain: size layout`), so a row bound to other
 * games is laid out alone. Its one child holds the items, each with `data-index`, at their own height:
 * the row is measured by it. The `{#each}` over a row's items is not keyed by the item: an element
 * shows whatever item its slot is bound to.
 *
 * Scrolling costs arithmetic: the scroll event records the position and asks for one frame that binds
 * the window from the rows' cached heights. Heights come from a ResizeObserver on every row's child,
 * observed anew when its slot is bound to another row; a measured height moves the rows below it and
 * the scroll position in the same frame, so the item at the viewport's top stays where it is.
 *
 * With `placeholders`, a drag of the scrollbar's thumb (`FAST_VIEWPORTS_PER_SECOND`) binds nothing: a slot that takes
 * a row meanwhile keeps its elements on the games they showed and is a `placeholder`; `SETTLE_MS`
 * after the drag's last fast frame the rows in view are bound, then the overscan a step a frame. The
 * markup iterates `cards` for its elements and `items` for the placeholders drawn over them.
 *
 * The row holding focus and the `hold` row stay bound. Focus never stays on a slot whose item the
 * list replaced (a game put away, a new order), nor comes back to one from a menu or another window:
 * it follows the item where it moved, or goes to the item that followed it in the list where it left. Tab and Shift+Tab walk the items in their order, whatever slots hold
 * them. `reveal` brings an item into view and answers its element.
 */
export function createRecycledList(options: RecycledListOptions) {
  const routeKey = get(route).key;
  const saved = options.memory ? recallRoute<Memory>(routeKey, options.memory) : undefined;
  const fixed = options.columns;
  let columns = fixed ?? saved?.columns ?? 1;
  let heights: (number | undefined)[] = saved && (fixed === undefined || saved.columns === fixed) ? [...saved.heights] : [];
  // Fixed once the first rows of these columns are measured: a row never measured keeps the height it
  // was laid out with, so the space above the window does not move under the viewport.
  let estimate = saved?.estimate ?? options.estimate;
  let estimated = Boolean(saved);
  let gap = saved?.gap ?? 0;
  let wantColumns = columns;
  // Heights heard since the last frame, by row, for the columns they were measured in.
  const pending = new Map<number, number>();

  let container: HTMLElement | undefined;
  let scroller: HTMLElement | undefined;
  let probe: HTMLElement | null = null;
  let offset = 0;
  let scrollTop = 0;
  let viewHeight = typeof window === 'undefined' ? 0 : window.innerHeight;
  let listWidth = 0;
  let columnMin = 0;
  let columnGap = 0;
  // Each slot element observed, and the row and columns it was observed for.
  const watched = new Map<Element, string>();
  const boxes = new Map<Element, { width: number; height: number }>();
  let sizes: ResizeObserver | undefined;
  let mounted: RowRange | undefined;
  let openingRows = 0;
  let openingEnd = 0;
  const batchRows = () => options.initialBatchSize ? Math.max(1, Math.floor(options.initialBatchSize / columns)) : 0;
  let tabbing: 'forward' | 'back' | undefined;
  let frame = 0;
  let gauged = 0;
  let lastFrame: number | undefined;
  let firstStep = 0;
  let leapt = false;
  let fast = false;
  let calmTimer: ReturnType<typeof setTimeout> | undefined;
  let calmed = false;
  let keyboardUntil = 0;
  let wheelUntil = 0;
  let lastCount = untrack(() => options.count());
  let slotRows: number[] = [];

  const layout = (): RowLayout => ({ count: options.count(), columns, heights, estimate, gap });
  const self = {};
  // Many visits never leave the top. Prepare an extra row there and use the full buffer
  // as soon as the page moves, including when restoring a saved position.
  const overscan = (rows: RowLayout, top: number) => options.compactStart && top === 0
    ? Math.max(viewHeight / 3, rows.estimate + rows.gap)
    : Math.max(viewHeight, 1.5 * rows.estimate);

  let current = $state.raw<RowSlot[]>([]);
  // Items that left the list are dropped in the render that sees them go, before the window binds
  // anew: a slot never names an item past the end.
  const rows = $derived.by(() => {
    const count = options.count();
    const within = (slot: RowSlot) => (slot.items.at(-1) ?? -1) < count && (slot.cards.at(-1) ?? -1) < count;
    if (current.every(within)) return current;
    const kept = (items: readonly number[]) => items.filter((index) => index < count);
    return current
      .map((slot) => (within(slot) ? slot : { ...slot, items: kept(slot.items), cards: kept(slot.cards) }))
      .filter((slot) => slot.items.length > 0);
  });
  let total = $state(0);
  let shownColumns = $state(columns);
  // The item focus is on (or a menu was opened on, while focus is in the menu): who it is, where it
  // stands, which of its controls, the item after it and the slot element showing it.
  let focused = $state.raw<Held | undefined>();

  function cellAt(index: number): HTMLElement | undefined {
    return container?.querySelector<HTMLElement>(`[data-index="${index}"]`) ?? undefined;
  }

  function cellOf(node: EventTarget | null | undefined): HTMLElement | undefined {
    if (!(node instanceof Element) || !container) return undefined;
    const cell = node.closest<HTMLElement>('[data-index]');
    return cell && container.contains(cell) ? cell : undefined;
  }

  const indexOf = (node: EventTarget | null | undefined) => {
    const cell = cellOf(node);
    return cell ? Number(cell.dataset.index) : undefined;
  };

  function pins(): number[] {
    const held = [indexOf(document.activeElement), indexOf(options.hold?.()), options.rovingIndex?.()];
    return held.filter((index): index is number => index !== undefined);
  }

  function schedule() {
    if (!frame && container) frame = requestAnimationFrame(onFrame);
  }

  function onFrame(time: number) {
    const again = gauge(time);
    pass();
    // The first callback precedes paint. Grow the budget for the following frame.
    if (openingRows) openingRows += batchRows();
    if (again) schedule();
    if (!frame && !fast) lastFrame = undefined;
  }

  function gauge(time: number): boolean {
    if (!options.placeholders) return false;
    const step = Math.abs(scrollTop - gauged);
    gauged = scrollTop;
    if (time < keyboardUntil || time < wheelUntil) return false;
    const elapsed = lastFrame === undefined ? 0 : time - lastFrame;
    lastFrame = time;
    // The list asks for no frames at rest. Use the next frame's duration for the first step
    // rather than counting the idle time as part of the drag.
    if (elapsed <= 0) {
      firstStep = step;
      leapt = false;
      return step > 0;
    }
    const threshold = (viewHeight * FAST_VIEWPORTS_PER_SECOND * elapsed) / 1000;
    const previousFast = leapt || firstStep > threshold;
    firstStep = 0;
    leapt = step > threshold;
    if (!leapt) return false;
    if (!previousFast && !fast) return true;
    fast = true;
    clearTimeout(calmTimer);
    calmTimer = setTimeout(calm, SETTLE_MS);
    return false;
  }

  function calm() {
    calmTimer = undefined;
    fast = false;
    calmed = true;
    schedule();
  }

  function still() {
    clearTimeout(calmTimer);
    calmTimer = undefined;
    fast = false;
    lastFrame = undefined;
    firstStep = 0;
    leapt = false;
  }

  function measuredColumns(): number {
    if (fixed !== undefined) return fixed;
    if (listWidth <= 0 || columnMin <= 0) return columns;
    return Math.max(1, Math.floor((listWidth + columnGap + 0.01) / (columnMin + columnGap)));
  }

  // Binds the pool to `range` and the pinned rows, and places every slot on its row. While the list
  // moves fast a slot keeps the items its elements show, and a row it takes is a placeholder until it
  // is in `range` at rest. A pinned row is always bound.
  function bind(rows: RowLayout, range: RowRange, tops: readonly number[]) {
    const count = rowsOf(rows.count, rows.columns);
    const want = new Set<number>();
    for (let row = range[0]; row < range[1]; row++) want.add(row);
    const pinned = new Set(pins().map((index) => Math.floor(index / rows.columns)));
    for (const row of pinned) want.add(row);
    slotRows = bindSlots(slotRows, want, count, Math.floor((range[0] + range[1]) / 2));
    const before = new Map(current.map((slot) => [slot.slot, slot]));
    const next: RowSlot[] = [];
    let changed = false;
    slotRows.forEach((row, slot) => {
      if (row < 0 || (options.releaseSpare && !want.has(row))) return;
      const start = row * rows.columns;
      const end = Math.min(rows.count, start + rows.columns);
      const height = rows.heights[row] ?? rows.estimate;
      const last = before.get(slot);
      const held = options.placeholders && !pinned.has(row) && (fast || (last?.placeholder === true && (row < range[0] || row >= range[1])));
      const items = last && last.items[0] === start && last.items.length === end - start
        ? last.items : Array.from({ length: end - start }, (_, i) => start + i);
      // Keep the hidden card array stable while the slot moves. Only a shorter result can trim it.
      const kept = last?.cards ?? [];
      const cards = !held ? items : (kept.at(-1) ?? -1) < rows.count ? kept : kept.filter((index) => index < rows.count);
      if (last && last.row === row && last.top === tops[row] && last.height === height && sameItems(last.items, items) && sameItems(last.cards, cards)) {
        next.push(last);
        return;
      }
      changed = true;
      const placeholder = !sameItems(cards, items);
      next.push({ slot, row, top: tops[row], height, items, cards: placeholder ? cards : items, placeholder });
    });
    if (changed || next.length !== current.length) current = next;
    total = totalHeight(rows, tops);
    shownColumns = rows.columns;
  }

  /**
   * Binds the window where the viewport is, from cached geometry alone. Heights measured since the
   * last frame and a change of columns are taken in a frame (`now`) only: the rows move with the
   * scroll position, which holds the item at the viewport's top where it stood on screen.
   */
  function pass(now = true) {
    if (now) frame = 0;
    if (!container || !scroller) return;
    let top = scrollTop;
    let moved = false;
    if (wantColumns !== columns || pending.size > 0) {
      if (now) {
        const before = layout();
        const anchor = anchorAt(before, scrollTop - offset);
        const at = anchor === undefined ? 0 : offset + itemTop(before, anchor) - scrollTop;
        if (wantColumns !== columns) {
          columns = wantColumns;
          heights = [];
          estimated = false;
          pending.clear();
        }
        for (const [row, height] of pending) heights[row] = height;
        if (pending.size > 0 && !estimated && (!openingRows || scrollTop !== 0)) {
          // Use the same initial window as an unbatched render. The first row can be
          // shorter (no divider), so sampling only the first batch shifts distant rows.
          const sample = options.initialBatchSize && scrollTop === 0
            ? heights.filter((height) => height !== undefined)
            : [...pending.values()];
          estimate = sample.reduce((sum, height) => sum + height, 0) / sample.length;
          estimated = true;
        }
        pending.clear();
        heights.length = Math.min(heights.length, rowsOf(options.count(), columns));
        if (anchor !== undefined) {
          top = Math.max(0, offset + itemTop(layout(), anchor) - at);
          moved = Math.abs(top - scrollTop) >= 0.5;
        }
      } else schedule();
    }
    const rows = layout();
    const view = { top: top - offset, height: viewHeight, overscan: overscan(rows, top) };
    const tops = rowTops(rows);
    const full = rowRange(rows, view, tops);
    const seen = rowRange(rows, { ...view, overscan: 0 }, tops);
    // A scroll or an explicit reveal takes priority over filling the first screen.
    if (top !== 0 || full[0] !== 0) openingRows = 0;
    // After a drag, bind the rows in view first and fill the overscan a step a frame.
    let next: RowRange;
    if (openingRows) {
      // Measuring the first few rows can change the range. Finish the original sample.
      if (!openingEnd) openingEnd = full[1];
      const end = Math.min(openingEnd, tops.length - 1);
      next = [0, Math.min(openingRows, end)];
      if (openingRows >= end) openingRows = 0;
    } else {
      next = stepRange(calmed && !fast ? seen : mounted, seen, full, STEP);
    }
    calmed = false;
    mounted = next;
    bind(rows, next, tops);
    if (moved) {
      // Moved by the list, not by the player: not a step of a drag.
      gauged += top - scrollTop;
      flushSync();
      scroller.scrollTop = top;
      scrollTop = top;
    }
    if (openingRows || next[0] !== full[0] || next[1] !== full[1]) schedule();
  }

  /**
   * Sizes heard after the browser laid the page out, so reading geometry here costs no extra layout.
   * Row heights wait for the next frame, where the rows and the scroll position move together; a
   * change above the list has already moved it, and the scroll position follows here.
   */
  function resized(entries: ResizeObserverEntry[]) {
    if (!container || !scroller) return;
    const list = container;
    let sized = false;
    let widthChanged = false;
    for (const entry of entries) {
      const size = sizeOf(entry);
      if (entry.target === scroller || entry.target === list.parentElement) {
        const last = boxes.get(entry.target);
        boxes.set(entry.target, size);
        if (!last || Math.abs(last.width - size.width) >= 0.5 || Math.abs(last.height - size.height) >= 0.5) sized = true;
        continue;
      }
      if (entry.target === list) {
        if (Math.abs(size.width - listWidth) >= 0.5) widthChanged = true;
        listWidth = size.width;
        continue;
      }
      if (entry.target === probe) {
        if (Math.abs(size.width - columnMin) >= 0.5) widthChanged = true;
        columnMin = size.width;
        continue;
      }
      const key = watched.get(entry.target);
      if (key === undefined || !entry.target.isConnected || size.height <= 0) continue;
      const [row, measuredIn] = key.split(':').map(Number);
      if (row < 0 || measuredIn !== columns) continue;
      const known = pending.get(row) ?? heights[row];
      if (known === undefined || Math.abs(known - size.height) >= 0.5) pending.set(row, size.height);
    }

    if (sized) {
      const anchor = anchorAt(layout(), scrollTop - offset);
      const was = offset;
      offset = offsetIn(list, scroller);
      viewHeight = scroller.clientHeight || window.innerHeight;
      gap = px(getComputedStyle(list).rowGap);
      // Content above the list changed: the list moved, the item at the viewport's top stays.
      if (anchor !== undefined && Math.abs(offset - was) >= 0.5) {
        const from = scrollTop;
        scrollTop = Math.max(0, scrollTop + offset - was);
        gauged += scrollTop - from;
        scroller.scrollTop = scrollTop;
      }
    }
    if (widthChanged) {
      columnGap = px(getComputedStyle(list).columnGap);
      wantColumns = measuredColumns();
    }
    if (pending.size > 0 || wantColumns !== columns || sized) schedule();
  }

  // Every slot is observed for the row it shows, by its child: a slot bound to another row is observed
  // anew, so its height is heard even when it did not change. A placeholder's child holds the elements
  // of another row: it is observed, and heard, once it is bound.
  function watchRows() {
    if (!sizes || !container) return;
    const blank = new Set(current.filter((slot) => slot.placeholder).map((slot) => slot.slot));
    for (const child of container.children) {
      if (!(child instanceof HTMLElement) || child.dataset.slot === undefined) continue;
      // A single native list item can be both slot and cell, without a wrapper inside its ul.
      const body = child.dataset.index === undefined ? child.firstElementChild : child;
      if (!body) continue;
      const slot = Number(child.dataset.slot);
      if (blank.has(slot)) {
        if (watched.delete(body)) sizes.unobserve(body);
        continue;
      }
      const key = `${slotRows[slot] ?? -1}:${columns}`;
      if (watched.get(body) === key) continue;
      if (watched.has(body)) sizes.unobserve(body);
      watched.set(body, key);
      sizes.observe(body);
    }
    for (const [node] of watched) {
      if (node.isConnected) continue;
      sizes.unobserve(node);
      watched.delete(node);
    }
  }

  /** Brings item `index` into view, binding its row first; its element, or nothing outside the list. */
  function reveal(index: number): HTMLElement | undefined {
    if (!container || !scroller || index < 0 || index >= options.count()) return undefined;
    const rows = layout();
    const top = offset + itemTop(rows, index);
    const bottom = top + (rows.heights[Math.floor(index / columns)] ?? rows.estimate);
    let target = scrollTop;
    if (top < target) target = top;
    else if (bottom > target + viewHeight) target = Math.min(top, bottom - viewHeight);
    let cell = cellAt(index);
    if (!cell || target !== scrollTop) {
      // Not a drag: the item is about to take focus, and its row is bound now.
      still();
      scrollTop = target;
      gauged = target;
      // Bound at once, around the item: it is about to take focus.
      if (!cell) mounted = undefined;
      openingRows = 0;
      if (frame) cancelAnimationFrame(frame);
      pass();
      flushSync();
      scroller.scrollTop = scrollTop;
      scrollTop = scroller.scrollTop;
      cell = cellAt(index);
    }
    return cell;
  }

  function focusItem(index: number, stop: number | 'first' | 'last') {
    const cell = reveal(index);
    const stops = cell ? focusableIn(cell) : [];
    const target = stop === 'first' ? stops[0] : stop === 'last' ? stops.at(-1) : (stops[stop] ?? stops[0]);
    if (target) focusQuietly(target);
  }

  // The control the page's Tab order reaches next past the list's end (or before its start).
  function pastList(back: boolean): HTMLElement | undefined {
    if (!container) return undefined;
    const list = container;
    const outside = focusableIn(document.body).filter((stop) => !list.contains(stop));
    return back
      ? outside.filter((stop) => stop.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).at(-1)
      : outside.find((stop) => stop.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_PRECEDING);
  }

  // Slots stand in the page in pool order, not in the items' order: Tab out of an item goes to the
  // next item (or past the list), as it would in the whole list.
  function onkeydown(event: KeyboardEvent) {
    if (options.placeholders && !event.defaultPrevented && ['Home', 'End', 'PageUp', 'PageDown'].includes(event.key)) {
      // A native jump can span several fast frames. Bound the wait if the key cannot scroll.
      still();
      keyboardUntil = performance.now() + 600;
      schedule();
    }
    if (event.key !== 'Tab' || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
    const back = event.shiftKey;
    tabbing = back ? 'back' : 'forward';
    // Focus moves after this handler returns: the mark lasts until then.
    setTimeout(() => {
      tabbing = undefined;
    });
    const cell = cellOf(document.activeElement);
    if (!cell) return;
    const stops = focusableIn(cell);
    if (document.activeElement !== (back ? stops[0] : stops.at(-1))) return;
    const next = Number(cell.dataset.index) + (back ? -1 : 1);
    if (next < 0 || next >= options.count()) {
      const past = pastList(back);
      if (!past) return;
      event.preventDefault();
      tabbing = undefined;
      focusQuietly(past);
      return;
    }
    event.preventDefault();
    tabbing = undefined;
    focusItem(next, back ? 'last' : 'first');
  }

  function heldAt(node: HTMLElement): Held | undefined {
    const cell = cellOf(node);
    if (!cell) return undefined;
    const index = Number(cell.dataset.index);
    return untrack(() => ({ key: options.keyOf(index) ?? '', index, stop: focusableIn(cell).indexOf(node), after: options.keyOf(index + 1), cell }));
  }

  // Where focus goes for an item replaced in its slot: the item where it moved; where it left, the one
  // that followed it in the list, else the one now in its place.
  function placeOf(held: Held, count: number): number {
    const moved = options.indexOf(held.key);
    if (moved >= 0) return moved;
    const follower = held.after === undefined ? -1 : options.indexOf(held.after);
    return follower >= 0 ? follower : Math.min(held.index, count - 1);
  }

  // Tab from before the list enters at its first item, Shift+Tab from after it at its last, wherever
  // the window stands. Focus given back from outside to a slot that shows another item now than when
  // focus left it (a menu closing, the window coming back) goes on to that item.
  function onfocusin(event: FocusEvent) {
    const target = event.target;
    const index = indexOf(target);
    const returning = !(event.relatedTarget instanceof Node && container?.contains(event.relatedTarget));
    if (target instanceof HTMLElement && target === document.activeElement) {
      const now = heldAt(target);
      const held = focused;
      if (now && held && returning && held.cell === now.cell && held.key !== now.key) {
        const place = placeOf(held, options.count());
        if (place >= 0 && place !== now.index) {
          tabbing = undefined;
          queueMicrotask(() => {
            if (document.activeElement === target) focusItem(place, now.stop);
          });
          return;
        }
      }
      if (now) focused = now;
    }
    const way = tabbing;
    if (!way || !container || !returning) return;
    const want = way === 'forward' ? 0 : options.count() - 1;
    if (index === undefined || index === want) return;
    tabbing = undefined;
    focusItem(want, way === 'back' ? 'last' : 'first');
  }

  // The item is forgotten once neither focus nor an open menu's source is in the list; a window that
  // loses focus keeps its focused element, and a menu keeps its source.
  function release() {
    if (!container) return;
    const active = document.activeElement;
    if (active && container.contains(active)) return;
    const source = options.hold?.();
    if (source && container.contains(source)) return;
    focused = undefined;
  }

  function onfocusout(event: FocusEvent) {
    if (event.relatedTarget instanceof Node && container?.contains(event.relatedTarget)) return;
    queueMicrotask(release);
  }

  // Other items: laid at once, before the page paints them. A list that was empty and is filled again
  // holds other items (a new query): its rows are measured anew.
  $effect(() => {
    const count = options.count();
    options.rovingIndex?.();
    untrack(() => {
      if (lastCount === 0 && count > 0) {
        heights = [];
        estimated = false;
        pending.clear();
      }
      lastCount = count;
      if (container) pass(false);
    });
  });

  $effect(() => {
    void current;
    untrack(watchRows);
  });

  // A menu opened on an item: that item is the one focus comes back to.
  $effect(() => {
    const source = options.hold?.();
    untrack(() => {
      const held = source instanceof HTMLElement && container?.contains(source) ? heldAt(source) : undefined;
      if (held) focused = held;
      else queueMicrotask(release);
    });
  });

  // The item under focus was replaced in its slot (put away, a new order) or its slot went: focus
  // follows the item, or goes to the one in its place in the list's order, brought into view.
  $effect(() => {
    const held = focused;
    void current;
    const count = options.count();
    if (!held || !container) return;
    const active = untrack(() => document.activeElement);
    const index = untrack(() => indexOf(active));
    if (index === undefined) {
      if (held.cell.isConnected || !untrack(fallen)) return;
    } else {
      const key = options.keyOf(index);
      const after = options.keyOf(index + 1);
      if (key === held.key) {
        if (after !== held.after) untrack(() => (focused = { ...held, after }));
        return;
      }
    }
    untrack(() => {
      focused = undefined;
      const place = placeOf(held, count);
      if (place < 0) return;
      if (place === index && active instanceof HTMLElement) {
        focused = heldAt(active);
        queueMicrotask(() => reveal(place));
        return;
      }
      if (index !== undefined && active instanceof HTMLElement) active.blur();
      queueMicrotask(() => {
        if (fallen()) focusItem(place, held.stop);
      });
    });
  });

  // The element is drawn with the height this list had when it last left the page (none the first
  // time): it takes the whole list's height before anything reads the page, or the browser cuts the
  // scroll position to the shorter page that read lays out.
  function fit(node: HTMLElement) {
    total = totalHeight(layout());
    node.style.height = `${total}px`;
  }

  // The item the other list left at the viewport's top, where it stands in this one; taken once.
  function takePlace(): number | undefined {
    const left = options.place?.left;
    if (!options.place || !left || left.by === self) return undefined;
    options.place.left = undefined;
    const index = options.indexOf(left.key);
    return index >= 0 ? offset + itemTop(layout(), index) : undefined;
  }

  function leavePlace() {
    const place = options.place;
    if (!place) return;
    const anchor = anchorAt(layout(), scrollTop - offset);
    const key = anchor === undefined ? undefined : options.keyOf(anchor);
    const left = key === undefined ? undefined : { key, by: self };
    place.left = left;
    // For the list attached in this same update, or for none.
    if (left) queueMicrotask(() => {
      if (place.left === left) place.left = undefined;
    });
  }

  const attach: Attachment<HTMLElement> = (node) => {
    container = node;
    untrack(() => fit(node));
    const page = scrollParent(node);
    scroller = page;
    probe = node.querySelector<HTMLElement>(':scope > [data-probe]');
    const scrolling = page === document.documentElement ? window : page;
    const style = getComputedStyle(node);
    offset = offsetIn(node, page);
    viewHeight = page.clientHeight || window.innerHeight;
    gap = px(style.rowGap);
    columnGap = px(style.columnGap);
    scrollTop = page.scrollTop;
    if (fixed === undefined) {
      listWidth = node.clientWidth;
      columnMin = probe?.getBoundingClientRect().width ?? 0;
      const measured = measuredColumns();
      if (measured !== columns) {
        columns = measured;
        heights = [];
        estimated = false;
        untrack(() => fit(node));
      }
    }
    wantColumns = columns;
    const target = untrack(takePlace);
    if (target !== undefined && Math.abs(target - scrollTop) >= 0.5) {
      page.scrollTop = target;
      scrollTop = page.scrollTop;
    }
    gauged = scrollTop;
    const offs = [
      on(scrolling, 'scroll', () => {
        scrollTop = page.scrollTop;
        schedule();
      }, { passive: true }),
      ...(options.rovingIndex ? [] : [on(page, 'keydown', onkeydown)]),
      on(page, 'wheel', () => {
        if (!options.placeholders) return;
        // A fast wheel or trackpad can cross the same distance as a thumb drag.
        wheelUntil = performance.now() + 250;
        if (fast) {
          still();
          schedule();
        }
      }, { passive: true }),
      on(scrolling, 'scrollend', () => { keyboardUntil = 0; }),
      on(node, 'focusin', onfocusin),
      on(node, 'focusout', onfocusout),
    ];
    sizes = typeof ResizeObserver === 'function' ? new ResizeObserver(resized) : undefined;
    sizes?.observe(page);
    if (node.parentElement) sizes?.observe(node.parentElement);
    if (fixed === undefined) {
      sizes?.observe(node);
      if (probe) sizes?.observe(probe);
    }
    untrack(() => {
      mounted = undefined;
      openingRows = target === undefined && !current.length ? batchRows() : 0;
      openingEnd = 0;
      pass(false);
      watchRows();
    });
    return () => {
      for (const off of offs) off();
      sizes?.disconnect();
      sizes = undefined;
      watched.clear();
      boxes.clear();
      cancelAnimationFrame(frame);
      frame = 0;
      still();
      calmed = false;
      keyboardUntil = 0;
      wheelUntil = 0;
      untrack(leavePlace);
      if (options.memory) stashRoute(routeKey, options.memory, { columns, heights: [...heights], estimate, gap } satisfies Memory);
      container = undefined;
      scroller = undefined;
      probe = null;
      mounted = undefined;
    };
  };

  return {
    /** The slots of the pool, in pool order, each with its row. */
    get rows(): RowSlot[] { return rows; },
    /** The whole list's height, in px. */
    get total() { return total; },
    /** Items per row the rows are bound with. */
    get columns() { return shownColumns; },
    attach,
    reveal,
  };
}
