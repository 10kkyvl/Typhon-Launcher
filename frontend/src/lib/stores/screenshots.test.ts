import { afterEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../i18n';
import { screenshotErrorText } from './screenshots';

vi.mock('../services/screenshots', () => ({ onScreenshotFailed: vi.fn(), onScreenshotSaved: vi.fn() }));

afterEach(() => locale.set('ru'));

describe('screenshotErrorText', () => {
  it('says the failed action, then the reason of a screenshots code, in ru and en', () => {
    for (const lang of ['ru', 'en'] as const) {
      locale.set(lang);
      const text = screenshotErrorText(new Error('typhon:screenshots.no_library: no root'), msg('screenshots.loadError'));
      expect(text.startsWith(msg('screenshots.loadError'))).toBe(true);
      expect(text.toLocaleLowerCase()).toContain(msg('screenshots.no_library').toLocaleLowerCase());
    }
    locale.set('ru');
    expect(screenshotErrorText(new Error('typhon:screenshots.no_library'), msg('screenshots.actionError'))).toBe(
      msg('common.failedReason', { action: msg('screenshots.actionError'), reason: msg('screenshots.no_library') }),
    );
  });

  it('says the action alone for a code with no words', () => {
    expect(screenshotErrorText(new Error('typhon:screenshots.unknown_thing'), msg('screenshots.loadError'))).toBe(msg('screenshots.loadError'));
  });
});
