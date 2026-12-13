import { describe, expect, it } from 'vitest';
import { densityScaled } from '../lib/theme/apply';
import { declarations } from '../lib/testing/css';
import * as geometry from '../lib/testing/shellGeometry';

/**
 * Density scales the spaces and the page edge, never replaces them: the defaults here and a theme's own
 * values (theme/apply.ts `themeVars`) reach the page as `calc(<value> * var(<factor>, 1))`, the factor set
 * on the root by the player's density choice (stores/ui.ts). Nothing outranks a theme.
 */

const tokens = geometry.read('styles/tokens.css').replace(/\/\*[\s\S]*?\*\//g, '');
const roots = [...tokens.matchAll(/(^|\n)([^{}\n]+)\{([^}]*)\}/g)].map(([, , selector, body]) => ({ selector: selector.trim(), body }));

describe('the density in the default tokens', () => {
  it('is two :root blocks: the plain defaults, then what the page reads; no other selector, nothing important', () => {
    expect(roots.map((block) => block.selector)).toEqual([':root', ':root']);
    expect(tokens).not.toContain('!important');
  });

  it('scales each default the theme API lets density scale, by its factor, and no other token', () => {
    const plain = Object.fromEntries(declarations(`{${roots[0].body}`).map((d) => [d.prop, d.value]));
    const scaled = declarations(`{${roots[1].body}`);
    expect(scaled.map((d) => d.prop).sort()).toEqual(Object.keys(densityScaled).sort());
    for (const { prop, value } of scaled) expect(value, prop).toBe(`calc(${plain[prop]} * var(${densityScaled[prop]}, 1))`);
  });
});
