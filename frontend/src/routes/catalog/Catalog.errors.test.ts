import { describe, expect, it } from 'vitest';
import results from './CatalogResults.svelte?raw';
import pageData from './catalogPageData.svelte.ts?raw';
import pages from './catalogPages.svelte.ts?raw';

const screen = import.meta.glob<string>(['./*.svelte', './*.svelte.ts'], { query: '?raw', import: 'default', eager: true });

describe('Catalog error toasts', () => {
  it('reads every file of the page', () => {
    expect(Object.keys(screen).sort()).toEqual([
      './Catalog.svelte',
      './CatalogNotes.svelte',
      './CatalogResults.svelte',
      './CatalogToolbar.svelte',
      './catalogPageData.svelte.ts',
      './catalogPages.svelte.ts',
    ]);
  });

  it.each(Object.entries(screen))('%s never shows the raw backend error message to the user', (_name, source) => {
    expect(source).not.toMatch(/err\.message/);
    expect(source).not.toMatch(/instanceof Error/);
  });

  const sites: Array<{ name: string; source: string; snippet: string }> = [
    {
      name: 'toggleRun',
      source: results,
      snippet: "toast(lateErrorText(err, msg(stopping ? 'games.errorStopFailedFor' : 'games.errorPlayFailedFor', { title })), 'danger');",
    },
    { name: 'toggleFavorite', source: pageData, snippet: "toast(actionErrorText(err, msg('games.errorFavoriteFailed')), 'danger');" },
  ];

  it.each(sites)('$name resolves the error through a translated catalog lookup, not raw text', ({ source, snippet }) => {
    expect(source).toContain(snippet);
  });
});
