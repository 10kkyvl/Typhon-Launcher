import { describe, expect, it } from 'vitest';
import { blocks, LEAST_WINDOWS, pageAt, pageStepApplies, read, style, widestWindow } from '../../lib/testing/shellGeometry';

/**
 * The activity page's columns by the page column's width in rem (AppShell.svelte): what the window
 * steps did at the default scale with the rail, the same page width with the full sidebar, and the
 * same at every interface scale. Which column goes is pinned in Activity.states.dom.test.ts. jsdom lays
 * nothing out: this is a tripwire, the frame is for a browser.
 */

describe('the activity page’s columns', () => {
  const steps = blocks(style(read('routes/activity/Activity.svelte'))).filter((b) => /width|height/.test(b.query));
  const [right, left] = steps.map((b) => b.query);

  it('holds two steps on the page column and none by the window', () => {
    expect(steps.map((b) => `${b.at} ${b.query}`)).toEqual(['container page (width <= 116rem)', 'container page (width <= 102.8rem)']);
  });

  it('drops the right column at 1400 px and below at the default scale with either sidebar, as the window step did', () => {
    // With the rail (up to 1140 px) the page is never wider than 106.8rem: the column is gone there, as it was.
    expect(widestWindow(right, 1, true)).toBeGreaterThanOrEqual(1140);
    expect(widestWindow(right, 1, false)).toBe(1400);
  });

  it('drops the left column at 1100 px and below with the rail, as the window step did, and up to 1268 px with the full sidebar, whose page is no wider there', () => {
    expect(widestWindow(left, 1, true)).toBe(1100);
    expect(widestWindow(left, 1, false)).toBe(1268);
    for (const px of [1100, 1141, 1268]) expect(pageStepApplies(left, pageAt(px)), `${px}px`).toBe(true);
    for (const px of [1101, 1140, 1269]) expect(pageStepApplies(left, pageAt(px)), `${px}px`).toBe(false);
  });

  it('shows the feed alone at the least window of every scale', () => {
    for (const w of LEAST_WINDOWS) expect(pageStepApplies(left, pageAt(w.px, w.scale)), `${w.px}px at ${w.scale}`).toBe(true);
  });
});
