import { writable, type Readable } from 'svelte/store';
import { accentPalette, contrast, validAccent } from './accent';
import type { Theme } from '../../../bindings/typhon/internal/theme';
import { msg, type MessageKey } from '../i18n';
import { DENSITY_PAGE, DENSITY_SPACE, SETTINGS_OWNED_TOKENS } from './validate';

const STYLE_ELEMENT_ID = 'typhon-theme';
// The built-in presets' own values (internal/theme/presets.go) for what is drawn before a theme
// loads or where a theme leaves the token out; apply.test.ts holds them equal to the presets.
export const fallbackAccent = '#0B7285';
export const fallbackBackground = { dark: '#0e0f11', light: '#eef1f4' } as const;
export const displayedAccent = writable<string>(fallbackAccent);

const applied = writable(0);
/**
 * Moves each time the window has taken a new look: a theme's variables and custom CSS, a cleared
 * theme or a personal accent are on the root by then. Whatever reads the window's computed colours
 * recomputes on it.
 */
export const themeApplied: Readable<number> = { subscribe: applied.subscribe };
const announce = () => applied.update((n) => n + 1);

interface NamedTheme {
  id: string;
  name: string;
  builtIn: boolean;
}

// internal/theme/presets.go hardcodes each built-in preset's `Name` in
// Russian — it stays the stored value and the fallback (no migration needed
// for themes already saved by users), but the window resolves a built-in
// theme's label from its stable `id` through the catalog instead, so it
// matches the current interface language and switches immediately when the
// language does. A new preset id needs a new key here or its label stays in
// the stored language. An imported theme (`builtIn: false`) has no catalog
// entry and nothing else to translate to, so its own name passes through.
const builtInThemeNameKeys: Record<string, MessageKey> = {
  dark: 'settings.appearanceThemeNameDark',
  light: 'settings.appearanceThemeNameLight',
  contrast: 'settings.appearanceThemeNameContrast',
  blush: 'settings.appearanceThemeNameBlush',
};

export function themeDisplayName(theme: NamedTheme): string {
  if (!theme.builtIn) return theme.name;
  const key = builtInThemeNameKeys[theme.id];
  return key ? msg(key) : theme.name;
}

let appliedTokenNames: string[] = [];
let currentTheme: Theme | null = null;
let personalColor = '';

export function applyPersonalAccent(color: string): void {
  if ((color && !validAccent(color)) || color === personalColor) return;
  personalColor = color;
  if (currentTheme) {
    applyTheme(currentTheme);
    return;
  }
  const root = document.documentElement;
  // Base stylesheet remains usable when ActiveTheme fails during startup.
  for (const name of appliedTokenNames) root.style.removeProperty(name);
  appliedTokenNames = [];
  const computed = typeof getComputedStyle === 'function' ? getComputedStyle(root) : null;
  const tokens = Object.fromEntries(['--bg', '--surface', '--surface-2', '--surface-3', '--surface-4', '--bg-sidebar'].map(name => [name, computed?.getPropertyValue(name).trim()]));
  const background = tokens['--bg'] || fallbackBackground.dark;
  const base = contrast(background, '#000000') > contrast(background, '#ffffff') ? 'light' : 'dark';
  const vars = accentPalette(personalColor, base, tokens);
  for (const [name, value] of Object.entries(vars)) root.style.setProperty(name, value, 'important');
  appliedTokenNames = Object.keys(vars);
  displayedAccent.set(personalColor || computed?.getPropertyValue('--accent').trim() || fallbackAccent);
  announce();
}

export function personalThemeVars(theme: Theme): Record<string, string> {
  return { ...themeVars(theme), ...accentPalette(personalColor, theme.base, theme.tokens ?? {}) };
}

/** The tokens density scales, a theme's values and the defaults (styles/tokens.css) alike, and by which factor. */
export const densityScaled: Readonly<Record<string, string>> = {
  '--space-1': DENSITY_SPACE,
  '--space-2': DENSITY_SPACE,
  '--space-3': DENSITY_SPACE,
  '--space-4': DENSITY_SPACE,
  '--space-5': DENSITY_SPACE,
  '--space-6': DENSITY_SPACE,
  '--space-8': DENSITY_SPACE,
  '--space-10': DENSITY_SPACE,
  '--space-12': DENSITY_SPACE,
  '--page-x': DENSITY_PAGE,
};

export function themeVars(theme: Theme): Record<string, string> {
  const tokens = theme.tokens ?? {};
  const vars: Record<string, string> = {};
  for (const name of Object.keys(tokens)) {
    if (SETTINGS_OWNED_TOKENS.includes(name)) continue;
    const value = tokens[name];
    if (value === undefined) continue;
    const factor = densityScaled[name];
    vars[name] = factor ? `calc(${value} * var(${factor}, 1))` : value;
  }
  return vars;
}

function styleElement(): HTMLStyleElement {
  const existing = document.getElementById(STYLE_ELEMENT_ID) as HTMLStyleElement | null;
  if (existing) return existing;
  const created = document.createElement('style');
  created.id = STYLE_ELEMENT_ID;
  document.head.appendChild(created);
  return created;
}

export function applyTheme(theme: Theme): void {
  currentTheme = theme;
  const vars = personalThemeVars(theme);
  const root = document.documentElement;
  for (const name of appliedTokenNames) {
    if (!(name in vars)) root.style.removeProperty(name);
  }
  for (const [name, value] of Object.entries(vars)) {
    root.style.setProperty(name, value, personalColor && name.startsWith('--accent') ? 'important' : '');
  }
  appliedTokenNames = Object.keys(vars);
  styleElement().textContent = theme.css ?? '';
  const themeAccent = typeof getComputedStyle === 'function'
    ? getComputedStyle(root).getPropertyValue('--accent').trim()
    : vars['--accent'];
  displayedAccent.set(personalColor || themeAccent || fallbackAccent);
  announce();
}

export function clearTheme(): void {
  currentTheme = null;
  const root = document.documentElement;
  for (const name of appliedTokenNames) {
    root.style.removeProperty(name);
  }
  appliedTokenNames = [];
  const existing = document.getElementById(STYLE_ELEMENT_ID) as HTMLStyleElement | null;
  if (existing) existing.textContent = '';
  announce();
}
