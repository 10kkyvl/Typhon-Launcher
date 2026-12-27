import { describe, expect, it } from 'vitest';
import { read, style } from '../lib/testing/shellGeometry';
import { mediaBlocks } from '../lib/testing/styles';

/**
 * Controls that show on hover or focus are shown, and take a tap, when the primary pointer cannot
 * hover (a touch screen with no mouse): there a tap on the card lands on what is under the control,
 * and the control is never reached. A trackpad can be primary on a touch laptop. Include its
 * secondary coarse pointer on game cards and in the catalogue so a tap reaches a visible action.
 *
 * jsdom applies no `@media`: this is a tripwire on the sources, one block per file. The cascade inside
 * it is checked in GameCard.touch.dom.test.ts; the frame in headless Chromium with `hover: none`
 * emulated.
 */

const HOVER_NONE = '(hover: none)';
const TOUCH = '(hover: none), (any-pointer: coarse)';

// The file, and the controls its block must show: `pointer-events` too where the resting rule takes
// it away.
const FILES: { file: string; query?: string; shows: string[]; taps?: string[] }[] = [
  { file: 'lib/components/GameCard.svelte', query: TOUCH, shows: ['.play', '.quick-btn'], taps: ['.quick-btn'] },
  { file: 'routes/installed/InstalledGrid.svelte', query: TOUCH, shows: ['.card-play', '.card-more'] },
  { file: 'routes/catalog/CatalogResults.svelte', query: TOUCH, shows: ['.list-action'], taps: ['.list-action'] },
  { file: 'routes/game/GameScreenshots.svelte', shows: ['.remove'] },
  { file: 'routes/settings/ThemeTiles.svelte', shows: ['.preset-delete'] },
];

/** The declarations of the rules in `css` whose selector list names `selector` alone in one of its items. */
function declarationsFor(css: string, selector: string): string {
  return [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
    .filter((m) => m[1].split(',').some((item) => item.trim() === selector))
    .map((m) => m[2])
    .join(';');
}

describe('controls shown without hover', () => {
  it.each(FILES)('$file: the touch block shows its controls', ({ file, query = HOVER_NONE, shows, taps = [] }) => {
    const blocks = mediaBlocks(style(read(file)), query);
    expect(blocks, `@media ${query} blocks`).toHaveLength(1);
    for (const selector of shows) expect(declarationsFor(blocks[0], selector), selector).toMatch(/(^|;)\s*opacity:\s*1\s*(;|$)/);
    for (const selector of taps) expect(declarationsFor(blocks[0], selector), selector).toMatch(/(^|;)\s*pointer-events:\s*auto\s*(;|$)/);
  });
});
