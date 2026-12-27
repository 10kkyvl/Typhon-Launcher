import type { MessageKey } from '../i18n';
import { luminance } from './accent';
import { tokenLabelKey } from './tokens';

export type RGBA = [number, number, number, number];

export interface ContrastCheck {
  id: string;
  fg: string;
  backgrounds: readonly string[];
  min: number;
  /** The surfaces a translucent background is laid over: where the control stands. --bg by default. */
  grounds?: readonly string[];
}

// The label of the danger button: no token holds it, the button mixes it from two (Button.svelte;
// theme-contrast.test.ts holds the two equal).
export const DANGER_LABEL = 'danger-button-label';

// The two extremes a game's picture brings under the text plate on the stage (.stage-copy).
export const ART_BLACK = 'art-black';
export const ART_WHITE = 'art-white';

// Each kind of status badge: the tone its fill is mixed from and the colour of its label
// (StatusBadge.svelte draws `.<kind>` with exactly this fill; theme-contrast.test.ts holds the two equal).
const BADGES = [
  { kind: 'success', id: 'badgeSuccess', tone: '--success', label: '--success' },
  { kind: 'warning', id: 'badgeWarning', tone: '--warning', label: '--warning' },
  { kind: 'danger', id: 'badgeDanger', tone: '--danger', label: '--danger' },
  { kind: 'accent', id: 'badgeAccent', tone: '--accent-bright', label: '--accent-text' },
  { kind: 'neutral', id: 'badgeNeutral', tone: '--text', label: '--text-2' },
] as const;

const badgeFill = (kind: string) => `badge-${kind}-fill`;
const BADGE_FILLS = new Set(BADGES.map((badge) => badgeFill(badge.kind)));

// Colours a control draws that no single token holds, written exactly as the component writes them.
// The browser computes them from the theme like a token (resolveColors).
export const DERIVED_COLORS: Readonly<Record<string, string>> = {
  [DANGER_LABEL]: 'color-mix(in srgb, var(--danger) 80%, var(--text))',
  [ART_BLACK]: '#000000',
  [ART_WHITE]: '#ffffff',
  ...Object.fromEntries(BADGES.map((badge) => [badgeFill(badge.kind), `color-mix(in srgb, var(${badge.tone}) 8%, var(--surface-2))`])),
};

/** The words for a surface a row can be hard to see on: a theme token's label, or the badge fill. */
export function surfaceLabelKey(name: string): MessageKey {
  return BADGE_FILLS.has(name) ? 'settings.themeContrast.badgeFill' : tokenLabelKey(name);
}

// Where a button can stand: the page, a card, a raised panel.
const CONTROL_GROUNDS = ['--bg', '--surface', '--surface-2'];

// WCAG 2.2: 4.5:1 for body text, 3:1 for large or secondary text and for
// controls that carry meaning. The report warns, it never blocks a save:
// some authored themes go low on contrast on purpose.
export const CONTRAST_CHECKS: readonly ContrastCheck[] = [
  { id: 'text', fg: '--text', backgrounds: ['--bg', '--island-fill', '--surface', '--surface-2', '--surface-3'], min: 4.5 },
  { id: 'text2', fg: '--text-2', backgrounds: ['--bg', '--island-fill', '--surface', '--surface-2'], min: 4.5 },
  { id: 'text3', fg: '--text-3', backgrounds: ['--bg', '--surface', '--surface-2'], min: 3 },
  { id: 'button', fg: '--accent-on', backgrounds: ['--accent', '--accent-hover'], min: 4.5 },
  { id: 'dangerButton', fg: DANGER_LABEL, backgrounds: ['--danger-subtle'], grounds: CONTROL_GROUNDS, min: 4.5 },
  { id: 'dangerButtonHover', fg: '--bg', backgrounds: ['--danger'], grounds: CONTROL_GROUNDS, min: 4.5 },
  { id: 'links', fg: '--accent-text', backgrounds: ['--accent-subtle', '--surface', '--bg'], min: 4.5 },
  { id: 'accent', fg: '--accent-bright', backgrounds: ['--bg', '--surface', '--surface-2'], min: 3 },
  { id: 'ring', fg: '--accent-ring', backgrounds: ['--bg', '--surface', '--surface-2'], min: 3 },
  { id: 'danger', fg: '--danger', backgrounds: ['--bg', '--surface'], min: 3 },
  { id: 'success', fg: '--success', backgrounds: ['--bg', '--surface'], min: 3 },
  { id: 'warning', fg: '--warning', backgrounds: ['--bg', '--surface'], min: 3 },
  // Words standing on a game's art: one colour on the plate, whatever the picture is.
  { id: 'stagePlate', fg: '--text', backgrounds: ['--scrim-copy'], grounds: [ART_BLACK, ART_WHITE], min: 4.5 },
  // A badge's word on its own tinted fill, wherever the badge stands.
  ...BADGES.map((badge) => ({ id: badge.id, fg: badge.label, backgrounds: [badgeFill(badge.kind)], min: 4.5 })),
];

export const CONTRAST_TOKENS: readonly string[] = [
  ...new Set(CONTRAST_CHECKS.flatMap((c) => [c.fg, ...c.backgrounds, ...(c.grounds ?? [])])),
];

// Not theme tokens: values the window falls back to where it reads them.
// --accent-on comes from a personal accent; without one, buttons draw white.
export const CONTRAST_FALLBACKS: Readonly<Record<string, string>> = { '--accent-on': '#fff' };

// Optional theme colours the report measures, as styles/tokens.css sets them (contrastReport.test.ts holds
// them equal). A theme that leaves one out is drawn with this value, whatever theme the window shows now.
const STYLESHEET_COLORS: Readonly<Record<string, string>> = { '--scrim-copy': 'rgba(8, 9, 10, 0.66)' };

/**
 * The variables to resolve a theme's colours with: the theme's own, and the stylesheet's value for an
 * optional colour it leaves out. The probe they are set on inherits the window's current theme, which is
 * not what the window would draw for this one.
 */
export function measuredVars(vars: Record<string, string>): Record<string, string> {
  return { ...STYLESHEET_COLORS, ...vars };
}

/** The CSS value whose computed colour is the one a name stands for. */
export function colorExpression(name: string): string {
  const derived = DERIVED_COLORS[name];
  if (derived) return derived;
  const fallback = CONTRAST_FALLBACKS[name];
  return fallback ? `var(${name}, ${fallback})` : `var(${name})`;
}

export interface ContrastRow {
  id: string;
  min: number;
  // ratio and against describe the worst background; null when a colour of
  // the pair could not be read, so the row says "unknown" rather than pass.
  ratio: number | null;
  against: string | null;
  ok: boolean | null;
}

function over(top: RGBA, below: RGBA): RGBA {
  const a = top[3];
  return [0, 1, 2].map((i) => top[i] * a + below[i] * (1 - a)).concat(1) as RGBA;
}

function ratio(a: RGBA, b: RGBA): number {
  const x = luminance([a[0], a[1], a[2]]);
  const y = luminance([b[0], b[1], b[2]]);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

// Surfaces may be translucent, so each one is laid over --bg (or over the
// surfaces the check names), and the foreground over that, the way the
// window paints them.
export function contrastReport(colors: Record<string, RGBA | undefined>): ContrastRow[] {
  const base = colors['--bg'];
  const opaque = (name: string, ground: RGBA | undefined = base): RGBA | undefined => {
    const c = colors[name];
    if (!c) return undefined;
    if (c[3] >= 1 || name === '--bg') return c;
    return ground ? over(c, ground) : undefined;
  };
  return CONTRAST_CHECKS.map((check) => {
    const fg = colors[check.fg];
    let worst: { ratio: number; against: string } | null = null;
    let unknown = !fg;
    const grounds = check.grounds ? check.grounds.map((name) => opaque(name)) : [base];
    for (const name of check.backgrounds) {
      for (const ground of grounds) {
        const bg = ground ? opaque(name, ground) : undefined;
        if (!bg || !fg) {
          unknown = true;
          continue;
        }
        const r = ratio(over(fg, bg), bg);
        if (!worst || r < worst.ratio) worst = { ratio: r, against: name };
      }
    }
    if (!worst) return { id: check.id, min: check.min, ratio: null, against: null, ok: null };
    const ok = worst.ratio >= check.min ? (unknown ? null : true) : false;
    return { id: check.id, min: check.min, ratio: worst.ratio, against: worst.against, ok };
  });
}

export function formatRatio(value: number, locale: string): string {
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(Math.floor(value * 10) / 10)}:1`;
}
