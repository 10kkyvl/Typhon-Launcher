import { afterEach, describe, expect, it } from 'vitest';
import { moveFocus } from './navigation';

let reads = 0;

function track(root: HTMLElement, count: number, columns: number, y = 0, row = '') {
  const container = document.createElement('div');
  container.dataset.bpTrack = row ? 'rail' : 'grid';
  root.append(container);
  return Array.from({ length: count }, (_, i) => {
    const card = document.createElement('button');
    card.dataset.bpFocus = '';
    if (row) card.dataset.bpRow = row;
    const rect = new DOMRect((i % columns) * 110, y + Math.floor(i / columns) * 110, 100, 100);
    card.getClientRects = () => [rect] as unknown as DOMRectList;
    card.getBoundingClientRect = () => { reads++; return rect; };
    container.append(card);
    return card;
  });
}

afterEach(() => {
  document.body.replaceChildren();
  reads = 0;
});

describe('Big Picture card tracks', () => {
  it('moves in all four directions without measuring the entire grid', () => {
    const grid = track(document.body, 500, 10);
    grid[275].focus();
    for (const [direction, index] of [['right', 276], ['down', 286], ['left', 285], ['up', 275]] as const) {
      expect(moveFocus(document.body, direction)).toBe(true);
      expect(document.activeElement).toBe(grid[index]);
    }
    expect(reads).toBeLessThan(60);
  });

  it('does not scan other rows at grid edges and retains outside controls', () => {
    const grid = track(document.body, 500, 10);
    grid[250].focus();
    expect(moveFocus(document.body, 'left')).toBe(false);
    grid[259].focus();
    expect(moveFocus(document.body, 'right')).toBe(false);
    grid[495].focus();
    expect(moveFocus(document.body, 'down')).toBe(false);
    grid[1].focus();
    expect(moveFocus(document.body, 'up')).toBe(false);
    const side = document.createElement('button');
    side.dataset.bpFocus = '';
    side.getClientRects = grid[0].getClientRects;
    grid[259].focus();
    document.body.append(side);
    side.getBoundingClientRect = () => new DOMRect(1100, 2750, 100, 100);
    expect(moveFocus(document.body, 'right')).toBe(true);
    expect(document.activeElement).toBe(side);
    expect(reads).toBeLessThan(30);
  });

  it('searches only the end of a grid when the last row is shorter', () => {
    const grid = track(document.body, 503, 10);
    grid[499].focus();
    expect(moveFocus(document.body, 'down')).toBe(true);
    expect(document.activeElement).toBe(grid[502]);
    expect(reads).toBeLessThan(20);
  });

  it('falls back for disabled targets, inert controls and incomplete last rows', () => {
    const grid = track(document.body, 23, 10);
    grid[11].disabled = true;
    grid[12].setAttribute('inert', '');
    grid[10].focus();
    expect(moveFocus(document.body, 'right')).toBe(true);
    expect(document.activeElement).toBe(grid[13]);
    expect(moveFocus(document.body, 'down')).toBe(true);
    expect(document.activeElement).toBe(grid[22]);
    expect(moveFocus(document.body, 'right')).toBe(false);
  });

  it('uses the nearest column in the next shelf and skips an unavailable card', () => {
    const a = track(document.body, 400, 400, 0, 'first');
    const b = track(document.body, 300, 300, 150, 'second');
    a[199].focus();
    expect(moveFocus(document.body, 'down')).toBe(true);
    expect(document.activeElement).toBe(b[199]);
    expect(reads).toBeLessThan(30);
    a[199].disabled = true;
    expect(moveFocus(document.body, 'up')).toBe(true);
    expect(document.activeElement).toBe(a[198]);
  });
});
