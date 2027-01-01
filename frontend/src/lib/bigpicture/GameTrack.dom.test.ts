import { moveFocus } from './navigation';
import { tick } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { renderDom, user } from '../testing/dom';
import { libraryGames } from '../stores/library';
import type { LibraryGame } from '../services/library';
import { requestArt } from '../stores/metadata';
import HomePage from './components/HomePage.svelte';
import LibraryPage from './components/LibraryPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../stores/metadata', async (load) => ({
  ...(await load<typeof import('../stores/metadata')>()),
  requestArt: vi.fn(),
}));

const games = Array.from({ length: 300 }, (_, index) => ({
  id: String(index), canonicalGameId: 'game-' + index, title: 'Game ' + String(index).padStart(3, '0'),
  executable: 'game.exe', installDir: '/games', cover: '', version: '', sizeBytes: 0, lastPlayed: null, playtimeSeconds: 0, installedAt: '',
} satisfies LibraryGame));

afterEach(() => {
  libraryGames.set([]);
  vi.mocked(requestArt).mockClear();
});

it.each(['home', 'library'])('bounds mounted cards and art requests on a large %s page', async (page) => {
  libraryGames.set(games);
  const props = { ongame: vi.fn(), oncatalog: vi.fn(), onlaunch: vi.fn(async () => false) };
  if (page === 'home') renderDom(HomePage, props);
  else renderDom(LibraryPage, { ...props, onback: vi.fn(), requestText: async () => 'Game 222' });
  await tick();
  const cards = () => document.querySelectorAll<HTMLButtonElement>('[data-bp-track] button');
  expect(cards().length).toBeLessThan(100);
  const requested = new Set(vi.mocked(requestArt).mock.calls.flatMap(([ids]) => ids));
  expect(requested.has('game-0')).toBe(true);
  expect(requested.has('game-222')).toBe(false);
  await user().click(cards()[0]);
  expect(props.ongame).toHaveBeenCalledWith('0');
  if (page === 'library') {
    const search = document.querySelector<HTMLButtonElement>('[data-bp-focus="library-search"]')!;
    await user().click(search);
    expect(document.activeElement).toBe(search);
    expect(cards()).toHaveLength(1);
    expect(cards()[0].textContent).toContain('Game 222');
    expect(requestArt).toHaveBeenCalledWith(['game-222']);
    await user().click(cards()[0]);
    expect(props.ongame).toHaveBeenLastCalledWith('222');
  }
});

it('moves beyond the mounted shelf in both directions and keeps the chosen game on a reorder', async () => {
  libraryGames.set(games);
  const ongame = vi.fn();
  renderDom(HomePage, { ongame, oncatalog: vi.fn(), onlaunch: async () => false });
  const button = (id: number) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="installed:${id}"]`)!;
  const rect = function (this: HTMLElement) {
    return new DOMRect(Number(this.dataset.gameId) * 110, 150, 100, 100);
  };
  const bounds = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(rect);
  const boxes = vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(function (this: Element) {
    return [this.getBoundingClientRect()] as unknown as DOMRectList;
  });
  try {
    button(0).focus();
    for (let i = 1; i <= 35; i++) {
      await tick();
      expect(moveFocus(document.body, 'right')).toBe(true);
      expect(document.activeElement).toBe(button(i));
    }
    await tick();
    expect(moveFocus(document.body, 'left')).toBe(true);
    expect(document.activeElement).toBe(button(34));
    const changed = games.map((game) => game.id === '34' ? { ...game, title: 'Game 250b' } : game);
    libraryGames.set(changed);
    await tick();
    expect(document.activeElement).toBe(button(34));
    await user().keyboard('{Enter}');
    expect(ongame).toHaveBeenCalledWith('34');
  } finally {
    bounds.mockRestore();
    boxes.mockRestore();
  }
});
