import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { queryCatalogGames, type CatalogPage as Page } from '../services/sources';
import { user } from '../testing/dom';
import CatalogPage from './components/CatalogPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  queryCatalogGames: vi.fn(),
}));

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  document.body.append(app);
  vi.mocked(queryCatalogGames).mockImplementation(async (query) => ({
    items: [{ id: `game-${query.page}`, title: `Game ${query.page}` }],
    total: 48,
    page: query.page,
    facets: [],
  }) as unknown as Page);
});

afterEach(() => {
  app.remove();
  vi.mocked(queryCatalogGames).mockReset();
});

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]`);

// Chromium drops focus to the page when a focused button turns disabled; jsdom does not. A paging
// button that has nowhere to go refuses the press and stays focusable instead.
describe('Big Picture catalog paging at the first and last page', () => {
  it('keeps Next focused and refusing at the last page', async () => {
    render(CatalogPage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
    const keys = user();
    await vi.waitFor(() => expect(control('catalog:next')).not.toBeNull());
    await vi.waitFor(() => expect(control('catalog:next')?.matches(':disabled, [aria-disabled="true"]')).toBe(false));
    control('catalog:next')!.focus();

    await keys.keyboard('{Enter}');
    await vi.waitFor(() => expect(control('catalog:next')?.getAttribute('aria-disabled')).toBe('true'));

    expect(control('catalog:next')?.disabled).toBe(false);
    expect(document.activeElement).toBe(control('catalog:next'));
    await keys.keyboard('{Enter}');
    expect(queryCatalogGames).toHaveBeenCalledTimes(2);
  });

  it('keeps Previous focusable and refusing at the first page', async () => {
    render(CatalogPage, { target: app, props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
    const keys = user();
    await vi.waitFor(() => expect(control('catalog:previous')).not.toBeNull());

    expect(control('catalog:previous')?.getAttribute('aria-disabled')).toBe('true');
    expect(control('catalog:previous')?.disabled).toBe(false);
    control('catalog:previous')!.focus();
    await keys.keyboard('{Enter}');
    expect(queryCatalogGames).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(control('catalog:previous'));
  });
});
