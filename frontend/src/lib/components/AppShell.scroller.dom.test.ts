import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetHistory } from '../stores/router';
import { applyStyles } from '../testing/styles';
import AppShell from './AppShell.svelte';
import source from './AppShell.svelte?raw';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

// An absolutely positioned part of a page (a `.sr-only` label is one) belongs to its nearest positioned
// ancestor. Left without one inside the page, it belongs to the window: it is not clipped by the page's
// scroller, makes the document taller than the window, and a scroll into view moves the whole shell.
// jsdom lays nothing out, so the rule is read from the cascade; Chromium shows the document's height.

let app: HTMLDivElement;

beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  resetHistory();
  app = document.createElement('div');
  document.body.append(app);
});

afterEach(() => {
  app.remove();
  vi.restoreAllMocks();
});

describe('the page scroller', () => {
  it('holds what is positioned inside the page, so nothing of a page lies outside it', () => {
    render(AppShell, { target: app });
    const scroller = app.querySelector('main.content');
    if (!(scroller instanceof HTMLElement)) return expect.unreachable('the shell draws no page scroller');
    applyStyles(scroller, source);
    const style = getComputedStyle(scroller);

    expect(style.overflowY).toBe('auto');
    expect(style.position).toBe('relative');
  });
});
