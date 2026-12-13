import { tick } from 'svelte';
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import GameQuickMenu from '../lib/components/GameQuickMenu.svelte';
import { msg } from '../lib/i18n';
import type { LibraryGame } from '../lib/services/library';
import type { CatalogGame } from '../lib/services/sources';
import { get } from 'svelte/store';
import { closeGameMenu, GAME_MENU_ID, gameMenu } from '../lib/stores/gameMenu';
import { libraryGames, libraryLoaded } from '../lib/stores/library';
import { installedView, libraryView } from '../lib/stores/ui';
import { user } from '../lib/testing/dom';
import Catalog from './catalog/Catalog.svelte';
import Installed from './installed/Installed.svelte';
import Library from './library/Library.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/backend', () => ({ inWails: false }));
vi.mock('../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/services/library')>()),
  steamStatus: vi.fn(async () => ({ supported: false, installed: false, added: false })),
}));
vi.mock('../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/services/sources')>()),
  queryCatalogGames: vi.fn(async (query: { page?: number }) => ({
    items: [
      { id: 'c-hades', title: 'Hades' },
      { id: 'c-celeste', title: 'Celeste' },
    ] as CatalogGame[],
    total: 2,
    page: query.page ?? 1,
    pageSize: 60,
  })),
}));

// Real pages with the game menu mounted next to them, as AppShell has it: every opener must reach the
// menu of its own game. Hades was played (the Library hero), both are installed and in the catalog.
const games = [
  { id: 'g-hades', title: 'Hades', canonicalGameId: 'c-hades', lastPlayed: '2026-11-01T10:00:00Z' },
  { id: 'g-celeste', title: 'Celeste', canonicalGameId: 'c-celeste', lastPlayed: null },
].map((game, i) => ({ ...game, installDir: `C:\\Games\\${i}`, executable: 'game.exe', sizeBytes: 0, uninstalled: false, tags: [] }) as unknown as LibraryGame);

const menuFor = (title: string) => msg('games.installedMenuFor', { title });
const RIGHT_CLICK = { button: 2, clientX: 120, clientY: 80 };

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  libraryGames.set(games);
  libraryLoaded.set(true);
});

afterEach(() => {
  closeGameMenu();
  libraryGames.set([]);
  libraryLoaded.set(false);
  installedView.set('list');
  libraryView.set('grid');
  document.body.replaceChildren();
});

function mount(page: typeof Installed | typeof Library | typeof Catalog) {
  render(page, { target: app });
  render(GameQuickMenu, { target: app });
  return user();
}

// The game menu, and only it, is open, named for `title`.
function gameMenuOf(title: string): HTMLElement {
  const menus = screen.getAllByRole('menu');
  expect(menus.map((menu) => menu.id)).toEqual([GAME_MENU_ID]);
  expect(screen.getByRole('menu', { name: menuFor(title) })).toBe(menus[0]);
  return menus[0];
}

async function opensByPointerAndKeyboard(keys: ReturnType<typeof user>, control: HTMLElement, title: string) {
  await fireEvent.contextMenu(control, RIGHT_CLICK);
  const byPointer = gameMenuOf(title);
  expect(document.activeElement).toBe(byPointer);
  await keys.keyboard('{Escape}');
  expect(screen.queryByRole('menu')).toBeNull();

  control.focus();
  await keys.keyboard('{Shift>}{F10}{/Shift}');
  gameMenuOf(title);
  expect(document.activeElement).toBe(screen.getAllByRole('menuitem')[0]);
  await keys.keyboard('{Escape}');
  expect(document.activeElement).toBe(control);
}

// A game's "…": a menu button that opens its game's menu next to itself, says so while it is open,
// names `item` (its card or capsule) as the menu's source, and takes focus back on Escape; Enter
// opens it on its first item.
async function opensFromItsButton(keys: ReturnType<typeof user>, more: HTMLElement, item: HTMLElement, title: string) {
  expect(more.getAttribute('aria-haspopup')).toBe('menu');
  expect(more.getAttribute('aria-expanded')).toBe('false');

  await keys.click(more);
  const opened = gameMenuOf(title);
  expect(more.getAttribute('aria-expanded')).toBe('true');
  expect(more.getAttribute('aria-controls')).toBe(opened.id);
  expect(get(gameMenu)?.source).toBe(item);

  await keys.keyboard('{Escape}');
  expect(screen.queryByRole('menu')).toBeNull();
  expect(more.getAttribute('aria-expanded')).toBe('false');
  expect(more.getAttribute('aria-controls')).toBeNull();
  expect(document.activeElement).toBe(more);

  await keys.keyboard('{Enter}');
  gameMenuOf(title);
  expect(document.activeElement).toBe(screen.getAllByRole('menuitem')[0]);
  await keys.keyboard('{Escape}');
  expect(document.activeElement).toBe(more);
}

describe('the game menu from the Installed page', () => {
  it('a row: right-click and Shift+F10 open the menu of that row’s game', async () => {
    const keys = mount(Installed);
    const row = screen.getByRole('button', { name: menuFor('Celeste') }).closest('[role="presentation"]') as HTMLElement;

    await opensByPointerAndKeyboard(keys, within(row).getByRole('button', { name: msg('games.openFolder') }), 'Celeste');
  });

  it('a card: right-click and Shift+F10 open the menu of that card’s game', async () => {
    installedView.set('grid');
    const keys = mount(Installed);

    await opensByPointerAndKeyboard(keys, screen.getByRole('button', { name: 'Celeste' }), 'Celeste');
  });

  it('a card’s "…" opens the menu of that card’s game, after the cover and Play in the Tab order', async () => {
    installedView.set('grid');
    const keys = mount(Installed);
    const more = screen.getByRole('button', { name: menuFor('Celeste') });
    const card = more.closest('[data-game-row]') as HTMLElement;
    expect(card.dataset.gameRow).toBe('g-celeste');
    // The cover's link, its Play, then the "…": nothing else of the card is a Tab stop before it.
    const stops = [...card.querySelectorAll<HTMLElement>('a[href], button:not([tabindex="-1"])')];
    expect(stops.map((stop) => stop.getAttribute('aria-label') ?? stop.textContent?.trim())).toEqual(['Celeste', msg('games.play'), menuFor('Celeste')]);

    await opensFromItsButton(keys, more, card, 'Celeste');
  });

  it('a right-click on a card that has a "…" opens one menu, the game menu', async () => {
    installedView.set('grid');
    mount(Installed);
    const more = screen.getByRole('button', { name: menuFor('Celeste') });

    await fireEvent.contextMenu(more.closest('[data-game-row]') as HTMLElement, RIGHT_CLICK);

    gameMenuOf('Celeste');
    expect(more.getAttribute('aria-expanded')).toBe('false');
  });

  it('a right-click on a row’s own "…" while its menu is open leaves one menu open: the game menu, holding focus', async () => {
    const keys = mount(Installed);
    const more = screen.getByRole('button', { name: menuFor('Hades') });
    await keys.click(more);
    expect(screen.getAllByRole('menu')).toHaveLength(1);
    expect(more.getAttribute('aria-expanded')).toBe('true');

    await keys.pointer({ keys: '[MouseRight]', target: more, coords: { clientX: 300, clientY: 200 } });
    await tick();

    const opened = gameMenuOf('Hades');
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(opened);
    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(within(opened).getAllByRole('menuitem')[0]);
  });
});

describe('the game menu from the Library page', () => {
  it('a card: right-click and Shift+F10 open the menu of that card’s game', async () => {
    const keys = mount(Library);
    const cover = screen.getAllByRole('button', { name: 'Celeste' })[0];

    await opensByPointerAndKeyboard(keys, cover, 'Celeste');
  });

  it('the carousel: right-click and Shift+F10 open the menu of the game it shows', async () => {
    const keys = mount(Library);
    const carousel = screen.getByRole('region', { name: msg('library.carousel.label') });

    await opensByPointerAndKeyboard(keys, within(carousel).getByRole('button', { name: 'Hades' }), 'Hades');
  });

  it('a list row: right-click and Shift+F10 open the menu of that row’s game', async () => {
    libraryView.set('list');
    const keys = mount(Library);
    const list = screen.getByRole('list', { name: msg('games.allGamesTitle') });
    const title = within(list).getByRole('button', { name: 'Celeste' });

    await opensByPointerAndKeyboard(keys, title, 'Celeste');
  });

  // The way to a game's menu a Mac keyboard surely has: Shift+F10 and the ContextMenu key are not on it.
  it.each(['grid', 'list'] as const)('the "…" of a game in the %s opens its menu, says so while it is open and takes focus back', async (view) => {
    libraryView.set(view);
    const keys = mount(Library);
    const list = screen.getByRole('list', { name: msg('games.allGamesTitle') });
    const more = within(list).getByRole('button', { name: menuFor('Celeste') });
    const item = [...list.children].find((child) => child.contains(more)) as HTMLElement;
    expect(more.getAttribute('aria-haspopup')).toBe('menu');
    expect(more.getAttribute('aria-expanded')).toBe('false');

    await keys.click(more);
    const opened = gameMenuOf('Celeste');
    expect(more.getAttribute('aria-expanded')).toBe('true');
    expect(more.getAttribute('aria-controls')).toBe(opened.id);
    // Where focus goes after a dialog of the menu, or near it when the game leaves: its card or row.
    expect(get(gameMenu)?.source).toBe(item);

    await keys.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(more.getAttribute('aria-controls')).toBeNull();
    expect(document.activeElement).toBe(more);

    await keys.keyboard('{Enter}');
    gameMenuOf('Celeste');
    expect(document.activeElement).toBe(screen.getAllByRole('menuitem')[0]);
    expect(within(list).getByRole('button', { name: menuFor('Hades') }).getAttribute('aria-expanded')).toBe('false');
    await keys.keyboard('{Escape}');
    expect(document.activeElement).toBe(more);
  });
});

describe('the game menu from the Library’s "Recent" row', () => {
  // Three played games fill the carousel; the fourth, played longest ago, is the row's capsule.
  const played = (id: string, title: string, day: number) =>
    ({ id, title, lastPlayed: `2026-11-0${day}T10:00:00Z`, installDir: `C:\\Games\\${id}`, executable: 'game.exe', sizeBytes: 0, uninstalled: false, tags: [] }) as unknown as LibraryGame;

  beforeEach(() => {
    libraryGames.set([played('g-hades', 'Hades', 4), played('g-celeste', 'Celeste', 3), played('g-ori', 'Ori', 2), played('g-tunic', 'Tunic', 1)]);
  });

  it('a capsule’s "…" opens the menu of its game, from a row named by its heading', async () => {
    const keys = mount(Library);
    const row = screen.getByRole('region', { name: msg('games.recentLabel') });
    const more = within(row).getByRole('button', { name: menuFor('Tunic') });
    const capsule = more.closest('.recent-item') as HTMLElement;
    expect(row.contains(capsule)).toBe(true);

    await opensFromItsButton(keys, more, capsule, 'Tunic');
  });

  it('a right-click on a capsule that has a "…" opens one menu, the game menu', async () => {
    mount(Library);
    const row = screen.getByRole('region', { name: msg('games.recentLabel') });
    const more = within(row).getByRole('button', { name: menuFor('Tunic') });

    // On the cover, the capsule's pointer target.
    await fireEvent.contextMenu((more.closest('.recent-item') as HTMLElement).querySelector('button.cover') as HTMLElement, RIGHT_CLICK);

    gameMenuOf('Tunic');
    expect(more.getAttribute('aria-expanded')).toBe('false');
  });
});

describe('the game menu from the Catalog page', () => {
  it('a card’s "…" opens the menu of the library game it stands for and says so while it is open', async () => {
    const keys = mount(Catalog);
    const more = await screen.findByRole('button', { name: menuFor('Celeste') });
    expect(more.getAttribute('aria-haspopup')).toBe('menu');
    expect(more.getAttribute('aria-expanded')).toBe('false');

    await keys.click(more);
    const opened = gameMenuOf('Celeste');
    expect(more.getAttribute('aria-expanded')).toBe('true');
    expect(more.getAttribute('aria-controls')).toBe(opened.id);

    await keys.keyboard('{Escape}');
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(more);

    await keys.keyboard('{Enter}');
    gameMenuOf('Celeste');
    expect(document.activeElement).toBe(screen.getAllByRole('menuitem')[0]);
    expect(screen.getByRole('button', { name: menuFor('Hades') }).getAttribute('aria-expanded')).toBe('false');
  });
});
