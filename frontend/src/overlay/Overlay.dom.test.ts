import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());

vi.mock('../lib/services/overlay', async (original) => ({
  ...(await original<typeof import('../lib/services/overlay')>()),
  closeBrowser: vi.fn(async () => {}),
  openBrowser: vi.fn(async (address: string) => address),
}));

import { closeBrowser, openBrowser } from '../lib/services/overlay';
import Overlay from './Overlay.svelte';
import { locale, msg } from '../lib/i18n';
import { user } from '../lib/testing/dom';

let app: HTMLDivElement;

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  locale.set('en');
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  vi.mocked(closeBrowser).mockReset();
  vi.mocked(openBrowser).mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.replaceChildren();
  locale.set('ru');
});

describe('the overlay browser button', () => {
  it('closes the native page from the globe or the pane and restores focus', async () => {
    render(Overlay, { target: app });
    const keys = user();
    const globe = screen.getByRole('button', { name: msg('overlay.browserOpen') });
    const pane = () => screen.queryByRole('region', { name: msg('overlay.browserLabel') });
    await keys.click(globe);
    await keys.click(globe);
    expect(closeBrowser).toHaveBeenCalledTimes(1);
    expect(pane()).toBeNull();
    expect(globe.getAttribute('aria-expanded')).toBe('false');
    expect(globe.classList.contains('lit')).toBe(false);
    expect(document.activeElement).toBe(globe);
    await keys.keyboard('{Enter}');
    await keys.click(screen.getByRole('button', { name: msg('overlay.browserClose') }));
    expect(closeBrowser).toHaveBeenCalledTimes(2);
    expect(pane()).toBeNull();
    expect(document.activeElement).toBe(globe);
  });

  it('closes once after a delayed open, keeping a failed close on screen for retry', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const opening = Promise.withResolvers<string>();
    const closing = Promise.withResolvers<void>();
    vi.mocked(openBrowser).mockReturnValueOnce(opening.promise);
    vi.mocked(closeBrowser).mockReturnValueOnce(closing.promise);
    render(Overlay, { target: app });
    const keys = user();
    const globe = screen.getByRole('button', { name: msg('overlay.browserOpen') });
    await keys.click(globe);
    const close = screen.getByRole('button', { name: msg('overlay.browserClose') });
    const address = screen.getByRole('textbox', { name: msg('overlay.browserAddress') });
    await keys.type(address, 'https://example.invalid{Enter}');
    expect(openBrowser).toHaveBeenCalledTimes(1);
    await keys.click(globe);
    await keys.click(close);
    expect(closeBrowser).not.toHaveBeenCalled();
    opening.resolve('https://example.invalid');
    await vi.waitFor(() => expect(closeBrowser).toHaveBeenCalledTimes(1));
    await keys.click(globe);
    await keys.type(address, '{Enter}');
    expect(openBrowser).toHaveBeenCalledTimes(1);
    expect(closeBrowser).toHaveBeenCalledTimes(1);
    closing.reject(new Error('window gone'));
    const error = await screen.findByRole('alert');
    expect(error.textContent).toBe(msg('overlay.browserError', { reason: msg('overlay.browserFailed') }));
    expect(globe.getAttribute('aria-expanded')).toBe('true');
    await keys.click(globe);
    expect(closeBrowser).toHaveBeenCalledTimes(2);
    expect(globe.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('opens the browser pane and then says the pane is open, lit as before, without claiming a pressed state', async () => {
    render(Overlay, { target: app });
    const globe = screen.getByRole('button', { name: msg('overlay.browserOpen') });
    expect(globe.getAttribute('aria-expanded')).toBe('false');
    expect(globe.classList.contains('lit')).toBe(false);
    expect(screen.queryByRole('region', { name: msg('overlay.browserLabel') })).toBeNull();

    await user().click(globe);

    expect(screen.getByRole('region', { name: msg('overlay.browserLabel') })).toBeTruthy();
    expect(globe.getAttribute('aria-expanded')).toBe('true');
    expect(globe.classList.contains('lit')).toBe(true);
    expect(globe.hasAttribute('aria-pressed')).toBe(false);
  });
});
