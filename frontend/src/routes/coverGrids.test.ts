import { describe, expect, it } from 'vitest';
import { COVER_SCALE, COVER_SIZES, DENSITIES, DENSITY_FACTORS, type Density } from '../lib/stores/ui';
import * as geometry from '../lib/testing/shellGeometry';
import { frontendSources } from '../lib/testing/sources';

/**
 * The cover size (Settings → Appearance, stores/ui.ts) scales the narrowest card of every grid of
 * game covers through `--cover-scale` on the root. Each grid keeps its own width steps as
 * `--card-step`; `--card-min` is the step times the scale, so "medium" (1) is the step itself. jsdom
 * lays nothing out: this is a tripwire, the frame is for a browser.
 */

const GRIDS = ['routes/library/LibraryGrid.svelte', 'routes/catalog/CatalogResults.svelte', 'routes/installed/InstalledGrid.svelte'];

// Grids sized by a least column that are not of game covers, or whose covers are not this choice's.
const NOT_COVER_GRIDS = [
  'lib/components/AchievementsCard.svelte', // achievement icons
  'lib/components/profile/BlockPicker.svelte', // the blocks a profile can add
  'lib/components/profile/CollectionBlock.svelte', // a profile block: its tiles fill the block its owner placed
  'routes/friends/FriendsList.svelte', // people
  'routes/game/GameScreenshots.svelte', // screenshots
  'routes/game/GameShots.svelte', // screenshots
  'routes/library/RecentRow.svelte', // one row of wide recent capsules, independent of poster size
  'routes/profile/ProfileExternalBlock.svelte', // recent capsules follow the width of the profile block
  'routes/settings/LayoutEditor.svelte',
  'routes/settings/ThemePreview.svelte',
  'routes/settings/ThemeTiles.svelte',
];

const CARD_MIN = 'calc(var(--card-step) * var(--cover-scale, 1))';
const COLUMNS = 'repeat(auto-fill, minmax(var(--card-min), 1fr))';
const NARROW = 'page (width <= 116rem)';

// What the page reads: the last :root block, the defaults times the density factors.
const scaled = [...geometry.read('styles/tokens.css').matchAll(/:root \{([^}]*)\}/g)].at(-1)?.[1] ?? '';
const FACTOR_OF = { '--density-space': 'space', '--density-page': 'page' } as const;

/** A token of the page in rem, with the factors `density` sets. */
function token(name: string, density: Density): number {
  const value = geometry.declared(scaled, name).replace(/var\((--density-[\w-]+), 1\)/g, (_, factor: keyof typeof FACTOR_OF) => {
    expect(FACTOR_OF[factor], factor).toBeDefined();
    return String(DENSITY_FACTORS[density][FACTOR_OF[factor]]);
  });
  return geometry.rem(value, {});
}

describe('the cover grids read the shared cover size', () => {
  it('names every grid sized by a least column: a cover grid here, any other with its reason', () => {
    const sized = Object.entries(frontendSources)
      .filter(([path, text]) => path.endsWith('.svelte') && !path.startsWith('lib/bigpicture/') && /repeat\(auto-(?:fill|fit), minmax\(/.test(geometry.style(text)))
      .map(([path]) => path)
      .sort();
    expect(sized).toEqual([...GRIDS, ...NOT_COVER_GRIDS].sort());
  });

  for (const path of GRIDS) {
    describe(path, () => {
      const css = geometry.style(geometry.read(path));
      const grid = geometry.body(css, '.grid');

      it('scales its least card by the cover size, and its steps change only the step', () => {
        expect(geometry.declared(grid, '--card-min')).toBe(CARD_MIN);
        expect(geometry.declared(grid, 'grid-template-columns')).toBe(COLUMNS);
        for (const step of geometry.blocks(css)) {
          const rule = /(?:^|\n|\})\s*\.grid \{([^}]*)\}/.exec(step.rules)?.[1];
          if (rule === undefined) continue;
          expect(rule.trim(), `${path} @${step.at} ${step.query}`).toMatch(/^--card-step: [\d.]+rem;$/);
        }
      });

      it('keeps today\'s steps for "medium": 16rem, 18rem from 2200 px, 14.5rem on a page of 116rem and less', () => {
        expect(geometry.declared(grid, '--card-step')).toBe('16rem');
        expect(geometry.declared(geometry.body(geometry.under(css, '(min-width: 2200px)'), '.grid'), '--card-step')).toBe('18rem');
        expect(geometry.declared(geometry.body(geometry.under(css, NARROW), '.grid'), '--card-step')).toBe('14.5rem');
      });

      // The least window of every interface scale, with either density and either sidebar width there.
      for (const size of COVER_SIZES) {
        for (const density of DENSITIES) {
          it(`fits two ${size} covers a line, and no card wider than the row, at the least window (${density})`, () => {
            const gapExpr = geometry.declared(grid, 'gap').split(/\s+/).at(-1) ?? '';
            expect(gapExpr).toBe('var(--space-5)');
            const gap = token('--space-5', density);
            const pageX = token('--page-x', density);
            for (const { scale, px } of geometry.LEAST_WINDOWS) {
              const page = geometry.pageAt(px, scale);
              const inner = page - 2 * pageX;
              const step = geometry.pageStepApplies(NARROW, page) ? 14.5 : 16;
              const card = step * COVER_SCALE[size];
              const columns = Math.floor((inner + gap) / (card + gap));
              expect(columns, `${px}px at ${scale}: ${inner.toFixed(1)}rem for ${card.toFixed(2)}rem cards`).toBeGreaterThanOrEqual(2);
              expect(card).toBeLessThanOrEqual(inner);
            }
          });
        }
      }
    });
  }
});
