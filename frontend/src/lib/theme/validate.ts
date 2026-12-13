import { msg } from '../i18n';
import { tokenRangeProblem, tokenRangeText } from './tokenRanges';
/**
 * The density factors: the player's density choice sets them on the root (stores/ui.ts), a theme cannot
 * (internal/theme settingsOwnedTokens). Each scales the tokens apply.ts `densityScaled` gives it.
 */
export const DENSITY_SPACE = '--density-space';
export const DENSITY_PAGE = '--density-page';

/** Tokens a setting owns: a theme may not carry them, and one that does is not listened to. */
export const SETTINGS_OWNED_TOKENS: readonly string[] = ['--ui-scale', DENSITY_SPACE, DENSITY_PAGE];

const RESERVED_TOKEN_NAMES = new Set(SETTINGS_OWNED_TOKENS);

export function validateTokenName(name: string, allowed: Set<string> | string[]): string | null {
  if (name.length === 0) return msg('settings.appearanceTokenNameEmpty');
  if (RESERVED_TOKEN_NAMES.has(name)) return msg('settings.appearanceTokenReserved', { name });
  const set = allowed instanceof Set ? allowed : new Set(allowed);
  if (!set.has(name)) return msg('settings.appearanceTokenUnknown', { name });
  return null;
}

const FORBIDDEN_VALUE_SUBSTRINGS = [';', '{', '}', '/*', '\\', 'url(', '@', 'expression('];

export function validateTokenValue(value: string): string | null {
  if (value.length === 0) return msg('settings.appearanceTokenValueEmpty');
  if (value.length > 120) return msg('settings.appearanceTokenValueTooLong');
  const lower = value.toLowerCase();
  for (const substring of FORBIDDEN_VALUE_SUBSTRINGS) {
    if (lower.includes(substring)) return msg('settings.appearanceTokenValueForbidden', { substring });
  }
  return null;
}

/** Every problem with a draft's tokens: unknown or reserved names, refused values, numbers out of range. */
export function validateTokens(tokens: Record<string, string>, allowed: Set<string> | string[]): string[] {
  const found: string[] = [];
  for (const [name, value] of Object.entries(tokens)) {
    const nameError = validateTokenName(name, allowed);
    if (nameError) found.push(nameError);
    const valueError = validateTokenValue(value);
    if (valueError) {
      found.push(msg('settings.appearanceTokenValueErrorWrap', { name, error: valueError }));
      continue;
    }
    const range = tokenRangeProblem(name, value);
    if (range) found.push(tokenRangeText(range));
  }
  return found;
}

const CSS_MAX_BYTES = 32 * 1024;

const FORBIDDEN_CSS_SUBSTRINGS = [
  '@import',
  'url(',
  'expression(',
  'javascript:',
  'behavior:',
  '-moz-binding',
  '</style',
  '--ui-scale',
  DENSITY_SPACE,
  DENSITY_PAGE,
  'src(',
  'image-set(',
  'cross-fade(',
  'image(',
  'attr(',
  '@font-face',
  '@namespace',
];

// Mirrors internal/theme validateCSS: a backslash escape can spell any
// forbidden name, so none is accepted, and comments and spaces before "(" are
// removed before the names are looked up.
export function validateCss(css: string): string | null {
  if (new TextEncoder().encode(css).length > CSS_MAX_BYTES) return msg('settings.appearanceCssTooLong');
  if (css.includes('\\')) return msg('settings.appearanceCssForbidden', { substring: '\\' });
  const lower = css
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .toLowerCase()
    .replace(/\s+\(/g, '(');
  for (const substring of FORBIDDEN_CSS_SUBSTRINGS) {
    if (lower.includes(substring)) return msg('settings.appearanceCssForbidden', { substring });
  }
  let balance = 0;
  for (const char of css) {
    if (char === '{') balance += 1;
    else if (char === '}') {
      balance -= 1;
      if (balance < 0) return msg('settings.appearanceCssExtraClosingBrace');
    }
  }
  if (balance !== 0) return msg('settings.appearanceCssUnclosedBrace');
  return null;
}
