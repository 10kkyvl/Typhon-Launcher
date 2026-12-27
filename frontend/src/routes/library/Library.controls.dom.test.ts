import { screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { LibraryGame } from '../../lib/services/library';
import type { Entry as WatchEntry } from '../../lib/services/watchlist';
import { libraryGames } from '../../lib/stores/library';
import { DEFAULT_CHOICES, libraryChoices } from '../../lib/stores/libraryPrefs';
import { libraryView } from '../../lib/stores/ui';
import { watchlist } from '../../lib/stores/watchlist';
import { renderDom } from '../../lib/testing/dom';
import Library from './Library.svelte';
import { results } from './libraryTesting';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));

const games = [
  { id: 'g-hades', title: 'Hades', lastPlayed: '2026-11-01T10:00:00Z', playtimeSeconds: 3600 },
  { id: 'g-celeste', title: 'Celeste', lastPlayed: null, playtimeSeconds: 0 },
].map((game, i) => ({ ...game, installDir: `C:\\Games\\${i}`, executable: 'game.exe', sizeBytes: 0, uninstalled: false, tags: [] }) as unknown as LibraryGame);

// The accessible name of the one button whose name holds `title`, its menu's "…" aside (named for it).
function nameOf(title: string): string {
  let found = '';
  screen.getByRole('button', {
    name: (name, element) => {
      if (!name.includes(title) || element?.getAttribute('aria-haspopup') === 'menu') return false;
      found = name;
      return true;
    },
  });
  return found;
}

const times = (text: string, word: string) => text.split(word).length - 1;

beforeEach(() => {
  libraryGames.set(games);
});

afterEach(() => {
  libraryGames.set([]);
  watchlist.set([]);
  libraryChoices.set({ ...DEFAULT_CHOICES });
  libraryView.set('grid');
  document.body.replaceChildren();
});

describe('Library: a row of the list view', () => {
  it('is named by its title once: the cover says nothing of its own', () => {
    libraryView.set('list');
    renderDom(Library);

    const name = nameOf('Celeste');
    expect(name.startsWith('Celeste')).toBe(true);
    expect(times(name, 'Celeste')).toBe(1);
  });
});

describe('Library: the "…" of a card in the grid', () => {
  it('is on every game card, its last control', () => {
    renderDom(Library);
    const cards = [...(results() as HTMLElement).children] as HTMLElement[];
    const card = (title: string) => cards.find((item) => item.querySelector('[id$="-title"]')?.textContent?.trim() === title) as HTMLElement;

    for (const title of ['Hades', 'Celeste']) {
      const named = within(card(title)).getAllByRole('button').map((button) => button.getAttribute('aria-label') ?? button.textContent?.trim());
      expect(named.at(-1), title).toBe(msg('games.installedMenuFor', { title }));
    }
  });

  it('is not on a watched game, which has no game menu and keeps its Unwatch', () => {
    watchlist.set([{ gameId: 'c-watch', title: 'Watched Game' } as WatchEntry]);
    libraryChoices.set({ ...DEFAULT_CHOICES, filter: 'watched' });
    renderDom(Library);
    const watched = (results() as HTMLElement).children[0] as HTMLElement;
    expect(within(watched).getByRole('button', { name: msg('games.unwatchAction') })).toBeTruthy();
    expect(watched.querySelector('[aria-haspopup="menu"]')).toBeNull();
  });
});

describe('Library: "Show all" of the recent games', () => {
  it('is a text link the keyboard presses, and it lists the recent games', async () => {
    // Three more played games than the carousel's three: the row holds the rest.
    const played = ['Dead Cells', 'Limbo', 'Inside', 'Tunic'].map(
      (title, i) => ({ ...games[1], id: `g-${i}`, title, lastPlayed: `2026-10-0${i + 1}T10:00:00Z` }) as LibraryGame,
    );
    libraryGames.set([...games, ...played]);
    const { user } = renderDom(Library);
    const recent = msg('games.recentLabel');
    expect(screen.getAllByRole('heading', { level: 2, name: recent })).toHaveLength(1);

    const all = screen.getByRole('button', { name: msg('games.libraryShowAllButton') });
    expect(all.classList.contains('text-link')).toBe(true);
    all.focus();
    await user.keyboard('{Enter}');

    expect(screen.getAllByRole('heading', { level: 2, name: recent })).toHaveLength(2);
  });
});
