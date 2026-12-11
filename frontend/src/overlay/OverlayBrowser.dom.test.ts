import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../lib/i18n';
import { closeBrowser } from '../lib/services/overlay';
import { user } from '../lib/testing/dom';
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
