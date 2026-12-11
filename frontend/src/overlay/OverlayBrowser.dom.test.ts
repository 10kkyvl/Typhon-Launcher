import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../lib/i18n';
import { browserBack, browserForward, browserReload, closeBrowser } from '../lib/services/overlay';
import { user } from '../lib/testing/dom';
import { description, tabbable } from '../lib/testing/hints';
import OverlayBrowser from './OverlayBrowser.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/backend', () => ({ inWails: false }));
vi.mock('../lib/services/overlay', () => ({
  browserArea: vi.fn(() => ({ x: 0, y: 0, width: 0, height: 0 })),
  browserBack: vi.fn(async () => {}),
  browserForward: vi.fn(async () => {}),
  browserReload: vi.fn(async () => {}),
  closeBrowser: vi.fn(async () => {}),
  onOverlayEvent: vi.fn(() => () => {}),
  openBrowser: vi.fn(async (address: string) => address),
  placeBrowser: vi.fn(async () => {}),
}));

class Observer {
  observe() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', Observer);

afterEach(() => {
  vi.mocked(closeBrowser).mockReset();
  for (const fn of [browserBack, browserForward, browserReload]) vi.mocked(fn).mockClear();
  document.body.replaceChildren();
  locale.set('ru');
});

describe('the overlay browser: a failure', () => {
  it.each(['ru', 'en'] as const)("%s: one with no code says the catalog's reason, never Go's text", async (lang) => {
    locale.set(lang);
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(closeBrowser).mockRejectedValueOnce(new Error('webview: window gone'));
    render(OverlayBrowser, { props: { shown: false, onclose: () => {} } });

    await user().click(screen.getByRole('button', { name: msg('overlay.browserClose') }));

    const said = await screen.findByText(msg('overlay.browserError', { reason: msg('overlay.browserFailed') }));
    expect(said.textContent).not.toContain('window gone');
  });

  it('one with a code says its words after "Browser:"', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(closeBrowser).mockRejectedValueOnce(new Error('typhon:overlay.browser_url: scheme'));
    render(OverlayBrowser, { props: { shown: false, onclose: () => {} } });

    await user().click(screen.getByRole('button', { name: msg('overlay.browserClose') }));

    expect(await screen.findByText(msg('overlay.browserError', { reason: msg('overlay.browser_url') }))).toBeTruthy();
  });
});

describe('the overlay browser bar', () => {
  it('holds Back, Forward and Reload until a page is open, says why and sends nothing', async () => {
    render(OverlayBrowser, { props: { shown: true, onclose: () => {} } });
    const keys = user();

    for (const name of ['overlay.browserBack', 'overlay.browserForward', 'overlay.browserReload'] as const) {
      const button = screen.getByRole('button', { name: msg(name) });
      expect(tabbable(button)).toBe(true);
      expect(button.getAttribute('aria-disabled')).toBe('true');
      expect(description(button)).toBe(msg('overlay.browserNoPage'));
      button.focus();
      await keys.keyboard('{Enter}');
      await keys.click(button);
    }

    for (const fn of [browserBack, browserForward, browserReload]) expect(fn).not.toHaveBeenCalled();
  });
});
