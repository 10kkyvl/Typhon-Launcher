import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { focusableIn, initialFocus } from '../../lib/layers/focus';
import type { CloudGameStatus } from '../../lib/services/cloudsaves';
import type { LibraryGame } from '../../lib/services/library';
import { defaultPreferences, emptyProfile, getDiscovery, getRecommendationPreferences, getRecommendationProfile, setNotInterested } from '../../lib/services/recommendations';
import { queryCatalogGames, type CatalogGame } from '../../lib/services/sources';
import { cloudStatus } from '../../lib/stores/cloudsaves';
import { closeGameMenu, gameMenu } from '../../lib/stores/gameMenu';
import { libraryGames } from '../../lib/stores/library';
import { resetHistory } from '../../lib/stores/router';
import { toasts } from '../../lib/stores/toasts';
import { catalogView } from '../../lib/stores/ui';
import { user } from '../../lib/testing/dom';
import Catalog from './Catalog.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/recommendations', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/recommendations')>()),
  setNotInterested: vi.fn(),
  getRecommendationPreferences: vi.fn(),
  getRecommendationProfile: vi.fn(),
  getDiscovery: vi.fn(),
}));
vi.mock('../../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/sources')>()),
  queryCatalogGames: vi.fn(),
}));

// jsdom lays nothing out: these tests lay the results out as a browser would and answer the boxes
// from that. The page scroller has a viewport of 800 px and a scroll position whose change sends
// `scroll`; the results start 300 px down its content, 1000 px wide; a card is 250 px wide at its
// narrowest (four across) and 400 px tall, a row of the list 60, 70 or 80 px by its game, `taller`
// more from game 100 on. Each row of the pool stands where its transform puts it. The window reads
// the page through these boxes, as it reads Chromium's.
const VIEW = 800;
const OFFSET = 300;
const WIDTH = 1000;
const CARD = { width: 250, height: 400 };
let cardWidth = CARD.width;
let width = WIDTH;
let offset = OFFSET;
let frameTime = 0;
let hz = 60;
let taller = 0;
// What the hidden cards of a placeholder row measure, when set.
let hiddenHeight: number | undefined;
// The page under the results, as tall as the controls after the list.
const FOOT = 200;
// Off by default: as in a browser, the scroll position never passes the end of the content laid out
// when it is read or set, and a position cut so sends `scroll` in the next frame.
let bounded = false;
const rowHeight = (index: number) => 60 + (index % 3) * 10 + (index >= 100 ? taller : 0);

const games = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => ({ id: `c-${from + i}`, title: `Game ${from + i}` }));
const page = (items: Partial<CatalogGame>[], total = items.length, number = 1) => ({ items: items as CatalogGame[], total, page: number, pageSize: 60 });

const results = () => document.querySelector<HTMLElement>('.grid:not(.catalog-skeleton), .list');
const shown = () => [...document.querySelectorAll<HTMLElement>('.grid > .row > .row-body > .cell, .list > .row > .row-body > .list-entry')];
const numberOf = (node: Element | null | undefined) => Number(node?.textContent?.match(/Game (\d+)/)?.[1] ?? NaN);
const shownNumbers = () => shown().map(numberOf);
const entryOf = (n: number) => shown().find((cell) => numberOf(cell) === n);

let scroller: HTMLElement;
let position = 0;

const rowTop = (row: Element) => Number((row as HTMLElement).style.transform.match(/translateY\((-?[\d.]+)px\)/)?.[1] ?? NaN);
// A row's natural height: its tallest item.
const rowHeightOf = (row: Element) => (row.closest('.grid') ? CARD.height : Math.max(0, ...[...row.querySelectorAll('.list-entry')].map((entry) => rowHeight(numberOf(entry)))));

// Where each shown game starts in the scroller's content and how tall it is: its row's place.
function laidOut(list: Element): Map<Element, { top: number; height: number }> {
  const placed = new Map<Element, { top: number; height: number }>();
  for (const row of list.querySelectorAll(':scope > .row')) {
    for (const cell of row.querySelectorAll('.cell, .list-entry')) placed.set(cell, { top: offset + rowTop(row), height: rowHeightOf(row) });
  }
  return placed;
}

const placeOf = (cell: Element | undefined) => {
  const list = cell?.closest('.grid, .list');
  return list ? laidOut(list).get(cell as Element) : undefined;
};

const listHeight = (list: HTMLElement) => parseFloat(list.style.height) || 0;

// A browser's ResizeObserver over the laid-out page: after each frame it reports the targets whose
// size changed since it last reported them (a new target at once).
function sizeOf(target: Element): { width: number; height: number } {
  if (target === scroller) return { width: WIDTH, height: VIEW };
  const list = results();
  if (list && target === list.parentElement) return { width, height: offset + listHeight(list) };
  if (target === list) return { width, height: listHeight(list) };
  if (target.matches('.probe')) return { width: cardWidth, height: 0 };
  if (target.matches('.row-body')) return { width, height: hiddenHeight !== undefined && target.closest('.row.blank') ? hiddenHeight : rowHeightOf(target) };
  return { width: 0, height: 0 };
}

class FakeResizeObserver {
  static live = new Set<FakeResizeObserver>();
  private readonly targets = new Map<Element, string>();
  constructor(private readonly callback: (entries: ResizeObserverEntry[], observer: unknown) => void) {
    FakeResizeObserver.live.add(this);
  }
  observes(target: Element) {
    return this.targets.has(target);
  }
  observe(target: Element) {
    this.targets.set(target, '');
  }
  unobserve(target: Element) {
    this.targets.delete(target);
  }
  disconnect() {
    this.targets.clear();
    FakeResizeObserver.live.delete(this);
  }
  deliver(): boolean {
    const entries: unknown[] = [];
    for (const [target, last] of this.targets) {
      if (!target.isConnected) continue;
      const size = sizeOf(target);
      const key = `${size.width}x${size.height}`;
      if (key === last) continue;
      this.targets.set(target, key);
      entries.push({ target, borderBoxSize: [{ inlineSize: size.width, blockSize: size.height }], contentRect: size });
    }
    if (entries.length) this.callback(entries as ResizeObserverEntry[], this);
    return entries.length > 0;
  }
}

const nextFrame = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));

// One frame of the browser: the frame callbacks, the page laid out, then its sizes reported.
async function frame(): Promise<boolean> {
  frameTime += 1000 / hz;
  await nextFrame();
  await tick();
  let heard = false;
  for (const observer of [...FakeResizeObserver.live]) heard = observer.deliver() || heard;
  await tick();
  return heard;
}

const snapshot = () => `${results()?.style.height}|${[...document.querySelectorAll<HTMLElement>('.row')].map((row) => `${row.style.transform}/${row.style.height}`).join(',')}|${shownNumbers().join(',')}|${position}`;

function scrollTo(top: number) {
  scroller.scrollTop = top;
}

beforeEach(() => {
  resetHistory();
  vi.mocked(queryCatalogGames).mockReset();
  vi.mocked(setNotInterested).mockReset();
  vi.mocked(getRecommendationProfile).mockResolvedValue(emptyProfile());
  vi.mocked(getDiscovery).mockResolvedValue({ items: [], fallback: false, profile: emptyProfile() });
  vi.mocked(getRecommendationPreferences).mockResolvedValue(defaultPreferences());

  position = 0;
  scroller = document.createElement('main');
  scroller.className = 'content';
  scroller.style.overflowY = 'auto';
  Object.defineProperty(scroller, 'clientHeight', { configurable: true, get: () => VIEW });
  const end = () => {
    const list = results();
    return Math.max(0, offset + (list ? listHeight(list) : 0) + FOOT - VIEW);
  };
  Object.defineProperty(scroller, 'scrollTop', {
    configurable: true,
    get: () => {
      if (bounded && position > end()) {
        position = end();
        requestAnimationFrame(() => scroller.dispatchEvent(new Event('scroll')));
      }
      return position;
    },
    set: (value: number) => {
      const next = Math.max(0, bounded ? Math.min(end(), value) : value);
      if (next === position) return;
      position = next;
      scroller.dispatchEvent(new Event('scroll'));
    },
  });
  document.body.append(scroller);
  vi.stubGlobal('ResizeObserver', FakeResizeObserver);
  // Keep scroll speed independent of the time jsdom takes to render a frame.
  const request = window.requestAnimationFrame.bind(window);
  vi.stubGlobal('requestAnimationFrame', (run: FrameRequestCallback) => request(() => run(frameTime)));
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockImplementation(function (this: Element) {
    return this.matches('.grid, .list') ? width : 0;
  });

  const box = (top: number, width: number, height: number) =>
    ({ top, left: 0, right: width, bottom: top + height, width, height, x: 0, y: top, toJSON: () => ({}) }) as DOMRect;
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    if (this === scroller) return box(0, WIDTH, VIEW);
    if (this.matches('.grid:not(.catalog-skeleton), .list')) return box(offset - position, WIDTH, 0);
    if (this.matches('.probe')) return box(offset - position, cardWidth, 0);
    if (this.matches('.row-body > .cell, .row-body > .list-entry')) {
      const place = placeOf(this);
      return box((place?.top ?? 0) - position, this.matches('.cell') ? cardWidth : WIDTH, place?.height ?? 0);
    }
    return box(0, 0, 0);
  });
});

afterEach(() => {
  cardWidth = CARD.width;
  width = WIDTH;
  offset = OFFSET;
  frameTime = 0;
  hz = 60;
  taller = 0;
  hiddenHeight = undefined;
  bounded = false;
  vi.unstubAllGlobals();
  closeGameMenu();
  catalogView.set('grid');
  libraryGames.set([]);
  cloudStatus.set(null);
  toasts.set([]);
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

async function open(items: Partial<CatalogGame>[], total = items.length) {
  vi.mocked(queryCatalogGames).mockResolvedValue(page(items, total));
  render(Catalog, { target: scroller });
  await screen.findAllByText('Game 0');
  await settle();
  return user();
}

// Frames until the page stops changing.
async function settle() {
  let quiet = 0;
  for (let i = 0; i < 30 && quiet < 2; i++) {
    const before = snapshot();
    const heard = await frame();
    quiet = !heard && snapshot() === before ? quiet + 1 : 0;
  }
}

async function scrollAndSettle(top: number) {
  scrollTo(top);
  await settle();
}

function listTops(): Map<number, number> {
  return new Map([...laidOut(results() as HTMLElement)].map(([cell, place]) => [numberOf(cell), place.top]));
}

function gameAtViewTop(): number {
  for (const [cell, place] of laidOut(results() as HTMLElement)) if (place.top <= position && position < place.top + place.height) return numberOf(cell);
  return NaN;
}

// Where game `n` stands on screen, from the viewport's top.
const onScreen = (n: number) => (placeOf(entryOf(n))?.top ?? NaN) - position;

function gameAtViewTopOf(selector: string): number {
  const container = document.querySelector(selector) as HTMLElement;
  for (const [cell, place] of laidOut(container)) if (place.top <= position && position < place.top + place.height) return numberOf(cell);
  return NaN;
}

const inView = (top: number, height: number) => top >= position && top + height <= position + VIEW;

describe('Catalog: opening a large result', () => {
  it('keeps the list height based on the whole initial window across batches', async () => {
    catalogView.set('list');
    await open(games(0, 600));
    // The viewport and its buffer reach 1300 px into the list, or 22 estimated 60 px rows.
    const sample = Array.from({ length: 22 }, (_, i) => rowHeight(i));
    const average = sample.reduce((sum, height) => sum + height, 0) / sample.length;
    expect(listHeight(results()!)).toBeCloseTo(600 * average, 0);
  });

  it.each(['grid', 'list'] as const)('paints a first batch before filling the %s and lets a scroll take priority', async (view) => {
    catalogView.set(view);
    const frames = new Map<number, FrameRequestCallback>();
    let id = 0;
    vi.stubGlobal('requestAnimationFrame', (fn: FrameRequestCallback) => {
      frames.set(++id, fn);
      return id;
    });
    vi.stubGlobal('cancelAnimationFrame', (key: number) => frames.delete(key));
    const advance = async () => {
      frameTime += 1000 / hz;
      const callbacks = [...frames.values()];
      frames.clear();
      for (const callback of callbacks) callback(frameTime);
      await tick();
    };
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games(0, 600)));
    const { unmount } = render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    const first = shown().length;
    expect(first).toBeGreaterThan(0);
    expect(first).toBeLessThanOrEqual(view === 'grid' ? 4 : 6);
    const height = listHeight(results()!);
    expect(height).toBeGreaterThan(30_000);
    const control = focusableIn(entryOf(0)!)[0];
    control.focus();
    await advance();
    // The first animation callback runs before the browser paints the first batch.
    expect(shown()).toHaveLength(first);
    await advance();
    expect(shown().length).toBeGreaterThan(first);
    expect(shown().length).toBeLessThanOrEqual(first * 2);
    expect(document.activeElement).toBe(control);
    expect(listHeight(results()!)).toBe(height);
    scrollTo(12_000);
    await advance();
    expect(shownNumbers()).toContain(view === 'grid' ? 120 : 195);
    expect(document.activeElement).toBe(control);
    unmount();
    await advance();
    expect(shown()).toHaveLength(0);
  });
});

describe('Catalog: the windowed grid', () => {
  it('mounts a bounded number of cards, the ones near the viewport, and follows the scroll', { timeout: 60_000 }, async () => {
    await open(games(0, 600));

    // Four across, rows of 400 px, 800 px of viewport and 800 px of overscan on either side: at most
    // four cards times seven rows.
    expect(shown().length).toBeGreaterThan(0);
    expect(shown().length).toBeLessThanOrEqual(28);
    expect(shownNumbers()).toContain(0);

    await scrollAndSettle(40_000);

    // The viewport's top is 39 700 px into the grid: row 99, games 396 to 399.
    expect(shown().length).toBeLessThanOrEqual(28);
    expect(shownNumbers()).toContain(396);
    expect(shownNumbers()).not.toContain(0);
    expect(listHeight(results() as HTMLElement)).toBe(150 * CARD.height);
    // Every card stands at its row's place in the whole grid.
    for (const cell of shown()) expect(placeOf(cell)?.top).toBe(OFFSET + Math.floor(numberOf(cell) / 4) * CARD.height);
  });

  it('keeps the focused card mounted and focused when it is scrolled far away', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    const card = entryOf(5) as HTMLElement;
    const control = focusableIn(card)[0];
    control.focus();

    await scrollAndSettle(40_000);

    expect(control.isConnected).toBe(true);
    expect(document.activeElement).toBe(control);
    expect(shownNumbers()).toContain(396);
    expect(shown().length).toBeLessThanOrEqual(28 + 4);
  });

  it('keeps a card mounted while its game menu is open', { timeout: 60_000 }, async () => {
    libraryGames.set([
      { id: 'g-0', title: 'Game 0', canonicalGameId: 'c-0', installDir: 'C:\\Games\\0', executable: 'g.exe', sizeBytes: 0, uninstalled: false, tags: [] } as unknown as LibraryGame,
    ]);
    const keys = await open(games(0, 600));
    const more = screen.getByRole('button', { name: msg('games.installedMenuFor', { title: 'Game 0' }) });
    await keys.click(more);
    expect(get(gameMenu)?.gameId).toBe('g-0');
    (document.activeElement as HTMLElement | null)?.blur();

    await scrollAndSettle(40_000);

    expect(more.isConnected).toBe(true);
    expect(entryOf(0)?.contains(more)).toBe(true);
    closeGameMenu();
    // Released: its slot is the first taken by a jump far from it.
    await scrollAndSettle(59_000);
    expect(screen.queryByRole('button', { name: msg('games.installedMenuFor', { title: 'Game 0' }) })).toBeNull();
    expect(shownNumbers()).not.toContain(0);
  });

  it('keeps the game at the viewport top where it is when the cover size changes the columns', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(40_123);
    const top = gameAtViewTopOf('.grid');
    const before = onScreen(top);

    cardWidth = 200;
    await settle();

    // Five across now: the same game is still at the viewport's top, where it was.
    expect(shownNumbers()).toContain(top);
    expect(onScreen(top)).toBe(before);
    expect(shown().length % 5).toBe(0);
  });

  it('a retried next page hands focus to the first game it brought, brought into view first', { timeout: 60_000 }, async () => {
    let fails = true;
    vi.mocked(queryCatalogGames).mockImplementation(async (query) => {
      if ((query.page ?? 1) === 1) return page(games(0, 600), 660);
      if (fails) throw new Error('offline');
      return page(games(600, 660), 660, 2);
    });
    render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    const keys = user();
    (await screen.findByRole('button', { name: msg('games.catalogShowMore') })).focus();
    await keys.keyboard('{Enter}');
    const notice = (await screen.findByText(msg('games.catalogMoreFailed'))).closest('.notice') as HTMLElement;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    await vi.waitFor(() => expect(document.activeElement).toBe(retry));
    await scrollAndSettle(0);
    fails = false;

    await keys.keyboard('{Enter}');

    await vi.waitFor(() => expect(numberOf(document.activeElement?.closest('.cell'))).toBe(600));
    // Game 600 is the first of row 150.
    expect(inView(OFFSET + 150 * CARD.height, CARD.height)).toBe(true);
  });
});

const owned = (n: number) =>
  ({ id: `c-${n}`, title: `Game ${n}`, canonicalGameId: `c-${n}`, installDir: '', executable: '', sizeBytes: 0, uninstalled: true, tags: [] }) as unknown as LibraryGame;
const inConflict = (gameId: string): CloudGameStatus => ({ gameId, state: 'conflict', code: '', message: '', at: '', syncedAt: '' });
const withCovers = (items: Partial<CatalogGame>[]) => items.map((game) => ({ ...game, coverUrl: `https://img.test/${game.id}.jpg` }));

// Each card stands at its game's place and says which game it is.
function expectBound() {
  for (const cell of shown()) {
    expect(cell.dataset.index).toBe(String(numberOf(cell)));
    expect(placeOf(cell)?.top).toBe(OFFSET + Math.floor(numberOf(cell) / 4) * CARD.height);
  }
}

describe('Catalog: the recycled grid', () => {
  it('a scroll binds the cards already on the page to other games and creates none', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(10_000);
    await scrollAndSettle(12_000);
    const cells = new Set(shown());
    const rows = new Set(document.querySelectorAll('.grid > .row'));

    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    for (let top = 12_400; top <= 30_000; top += 400) {
      scrollTo(top);
      await frame();
      for (const cell of shown()) expect(cells.has(cell)).toBe(true);
    }
    // A fast drag can leave the layout still while the cards await the rest timer.
    vi.advanceTimersByTime(100);
    await settle();

    for (const row of document.querySelectorAll('.grid > .row')) expect(rows.has(row)).toBe(true);
    expect(shown().length).toBe(cells.size);
    expectBound();
    expect(shownNumbers()).toContain(4 * Math.floor((30_000 - OFFSET) / CARD.height));
  });

  it('a card bound to another game shows the cover of that game, never the one it showed before', { timeout: 60_000 }, async () => {
    await open(withCovers(games(0, 600)));
    await scrollAndSettle(10_000);

    for (let top = 10_600; top <= 20_000; top += 600) {
      scrollTo(top);
      await frame();
      for (const cell of shown()) {
        const covers = [...cell.querySelectorAll('img')].map((img) => img.getAttribute('src'));
        expect(covers).toEqual([`https://img.test/c-${numberOf(cell)}.jpg`]);
      }
    }
  });

  it('a save conflict mark follows its game, not the card that showed it', { timeout: 60_000 }, async () => {
    libraryGames.set([owned(5)]);
    cloudStatus.set({ enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games: [inConflict('c-5')] });
    await open(games(0, 600));
    const marked = () => shown().filter((cell) => within(cell).queryByRole('img', { name: msg('ui.liveIslandSaveConflict') })).map(numberOf);
    expect(marked()).toEqual([5]);

    for (const top of [4_000, 12_000, 20_000, 2_000, 0]) {
      await scrollAndSettle(top);
      expect(marked()).toEqual(shownNumbers().includes(5) ? [5] : []);
    }
  });

  it('a right-click on a recycled card opens the menu of the game it shows now', { timeout: 60_000 }, async () => {
    libraryGames.set(Array.from({ length: 600 }, (_, n) => owned(n)));
    await open(games(0, 600));
    await scrollAndSettle(10_000);
    const before = new Map(shown().map((cell) => [cell, numberOf(cell)]));
    await scrollAndSettle(20_000);
    const cell = shown().find((node) => before.has(node) && before.get(node) !== numberOf(node)) as HTMLElement;
    expect(cell).toBeDefined();

    await fireEvent.contextMenu(cell.querySelector('.card') as HTMLElement, { button: 2, clientX: 40, clientY: 40 });

    expect(get(gameMenu)?.gameId).toBe(`c-${numberOf(cell)}`);
  });

  it('focus stays with its game when the list shifts under it', { timeout: 60_000 }, async () => {
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    await open(games(0, 600));
    const stops = focusableIn(entryOf(5) as HTMLElement);
    const control = stops.at(-1) as HTMLElement;
    control.focus();
    vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-0'] });

    // Put away by a press that moves no focus (a pointer in WebKit).
    within(entryOf(0) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') }).click();
    await vi.waitFor(() => expect(shownNumbers()).not.toContain(0));
    await settle();

    // Game 5 stands at index 4 now; the slot that held it shows game 6.
    const cell = document.activeElement?.closest<HTMLElement>('.cell');
    expect(numberOf(cell)).toBe(5);
    expect(cell?.dataset.index).toBe('4');
    expect(focusableIn(cell as HTMLElement).indexOf(document.activeElement as HTMLElement)).toBe(stops.length - 1);
  });

  it('focus left on a card while the window is away stays with its game when the list shifts', { timeout: 60_000 }, async () => {
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    await open(games(0, 600));
    const control = focusableIn(entryOf(5) as HTMLElement).at(-1) as HTMLElement;
    control.focus();
    // The window loses focus: Chromium sends focusout with no relatedTarget, and the control stays the
    // document's active element.
    control.dispatchEvent(new FocusEvent('focusout', { bubbles: true, relatedTarget: null }));
    vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-0'] });

    within(entryOf(0) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') }).click();
    await vi.waitFor(() => expect(shownNumbers()).not.toContain(0));
    await settle();
    // The window comes back.
    document.activeElement?.dispatchEvent(new FocusEvent('focusin', { bubbles: true, relatedTarget: null }));

    const cell = document.activeElement?.closest<HTMLElement>('.cell');
    expect(numberOf(cell)).toBe(5);
    expect(focusableIn(cell as HTMLElement).at(-1)).toBe(document.activeElement);
  });

  it('focus coming back from a game menu lands on the game it was opened for, when the list shifted meanwhile', { timeout: 60_000 }, async () => {
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    libraryGames.set([owned(5)]);
    await open(games(0, 600));
    await fireEvent.contextMenu(entryOf(5)?.querySelector('.card') as HTMLElement, { button: 2, clientX: 40, clientY: 40 });
    const menu = get(gameMenu);
    expect(menu?.gameId).toBe('c-5');
    const source = menu?.source as HTMLElement;
    vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-0'] });

    within(entryOf(0) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') }).click();
    await vi.waitFor(() => expect(shownNumbers()).not.toContain(0));
    await settle();
    // The menu closes and gives focus back to what it was opened on (GameQuickMenu's home).
    closeGameMenu();
    const home = initialFocus(source);
    home.focus();
    await settle();

    const cell = document.activeElement?.closest<HTMLElement>('.cell');
    expect(numberOf(cell)).toBe(5);
    expect(focusableIn(cell as HTMLElement).indexOf(document.activeElement as HTMLElement)).toBe(focusableIn(source.closest('.cell') as HTMLElement).indexOf(home));
  });

  it('Tab walks the games in their order, whatever slots show them, and leaves after the last', { timeout: 60_000 }, async () => {
    const keys = await open(games(0, 600), 1200);
    await scrollAndSettle(10_000);
    await scrollAndSettle(8_000);
    const first = 4 * Math.floor((8_000 - OFFSET) / CARD.height);

    for (let n = first; n < first + 8; n++) {
      focusableIn(entryOf(n) as HTMLElement).at(-1)?.focus();
      await keys.tab();
      expect(numberOf(document.activeElement?.closest('.cell'))).toBe(n + 1);
      expect(focusableIn(entryOf(n + 1) as HTMLElement)[0]).toBe(document.activeElement);
      await keys.tab({ shift: true });
      expect(numberOf(document.activeElement?.closest('.cell'))).toBe(n);
      expect(focusableIn(entryOf(n) as HTMLElement).at(-1)).toBe(document.activeElement);
    }

    await scrollAndSettle(60_000);
    focusableIn(entryOf(599) as HTMLElement).at(-1)?.focus();
    await keys.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: msg('games.catalogShowMore') }));
  });
});

// Every read of the page's geometry the code makes, but the scroll position.
function countReads() {
  const reads = { total: 0 };
  const count = <T,>(value: T) => {
    reads.total++;
    return value;
  };
  const boxes = vi.mocked(Element.prototype.getBoundingClientRect).getMockImplementation();
  vi.mocked(Element.prototype.getBoundingClientRect).mockImplementation(function (this: Element) {
    return count(boxes?.call(this) as DOMRect);
  });
  const style = window.getComputedStyle.bind(window);
  vi.spyOn(window, 'getComputedStyle').mockImplementation((element, pseudo) => count(style(element, pseudo)));
  for (const name of ['offsetTop', 'offsetHeight', 'offsetWidth', 'offsetParent'] as const) {
    const getter = Object.getOwnPropertyDescriptor(HTMLElement.prototype, name)?.get;
    vi.spyOn(HTMLElement.prototype, name, 'get').mockImplementation(function (this: HTMLElement) {
      return count(getter?.call(this));
    });
  }
  const width = vi.mocked(Object.getOwnPropertyDescriptor(Element.prototype, 'clientWidth')?.get as () => number).getMockImplementation();
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockImplementation(function (this: Element) {
    return count(width?.call(this) ?? 0);
  });
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockImplementation(() => count(0));
  Object.defineProperty(scroller, 'clientHeight', { configurable: true, get: () => count(VIEW) });
  return reads;
}

describe('Catalog: what scrolling the windowed grid costs', () => {
  it('reads nothing of the page but the scroll position while it scrolls through rows already measured', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    for (let top = 0; top <= 8000; top += 400) await scrollAndSettle(top);
    await scrollAndSettle(0);
    const reads = countReads();

    for (let top = 120; top <= 7000; top += 120) {
      scrollTo(top);
      await frame();
    }
    await settle();

    expect(shownNumbers()).toContain(68);
    expect(reads.total).toBe(0);
  });

  it('asks for no frame while nothing moves', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(5000);
    const frames = vi.spyOn(window, 'requestAnimationFrame');

    for (let i = 0; i < 10; i++) {
      await new Promise((resolve) => setTimeout(resolve, 20));
      for (const observer of [...FakeResizeObserver.live]) observer.deliver();
      await tick();
    }

    expect(frames).not.toHaveBeenCalled();
  });

  it('a jump binds the rows in view and one more on either side in its first frame, then fills the overscan', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(10_000);
    const before = new Map(shown().map((cell) => [cell, cell.dataset.index]));

    scrollTo(40_000);
    await frame();

    // The viewport's top is 39 700 px into the grid: rows 99 to 101 are in view.
    const inSight = Array.from({ length: 12 }, (_, i) => 396 + i);
    expect(shownNumbers()).toEqual(expect.arrayContaining(inSight));
    const rebound = shown().filter((cell) => before.get(cell) !== cell.dataset.index);
    expect(rebound.length).toBeLessThanOrEqual(20);

    await settle();
    // Rows 97 to 103: the viewport and 800 px on either side.
    expect(shownNumbers().sort((a, b) => a - b)).toEqual(Array.from({ length: 28 }, (_, i) => 388 + i));
  });

  it('a fast flick keeps every row in view mounted, frame by frame', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(10_000);

    for (let step = 0; step < 15; step++) {
      scroller.dispatchEvent(new WheelEvent('wheel', { deltaY: 600 }));
      scrollTo(position + 600);
      await frame();
      const first = Math.floor((position - OFFSET) / CARD.height) * 4;
      const last = Math.floor((position - OFFSET + VIEW - 1) / CARD.height) * 4 + 3;
      for (let n = first; n <= last; n++) expect(placeOf(entryOf(n))?.top).toBe(OFFSET + Math.floor(n / 4) * CARD.height);
    }
  });
});

describe('Catalog: the windowed list', () => {
  beforeEach(() => catalogView.set('list'));

  it('mounts a bounded number of rows and follows the scroll', { timeout: 60_000 }, async () => {
    await open(games(0, 600));

    // Rows of 60 to 80 px, 800 px of viewport and 800 px of overscan on either side: at most 41 rows.
    expect(shown().length).toBeLessThanOrEqual(41);
    expect(shownNumbers()).toContain(0);

    await scrollAndSettle(30_000);

    expect(shown().length).toBeLessThanOrEqual(41);
    expect(shownNumbers()).not.toContain(0);
    expect(shownNumbers()).toContain(gameAtViewTop());
  });

  it('holds the game at the viewport top still while rows above it are measured taller than their estimate', { timeout: 60_000 }, async () => {
    taller = 40;
    await open(games(0, 600));
    // A jump: the rows passed over were never measured and take the estimate, 70 px.
    await scrollAndSettle(30_000);

    for (let step = 0; step < 12; step++) {
      const top = gameAtViewTop();
      const before = onScreen(top);
      const from = position;

      await scrollAndSettle(from - 150);

      // Scrolled up by 150 px: the game moved down by 150 on screen, not by what the rows mounted above
      // it measured past their estimate. The scroll position took that up instead.
      expect(onScreen(top)).toBe(before + 150);
    }
  });

  it('a game put away after the list was scrolled from it hands focus to the game in its place, brought into view', { timeout: 60_000 }, async () => {
    let saved!: () => void;
    vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>((resolve) => (saved = resolve)));
    const keys = await open(games(0, 600));
    const first = within(entryOf(0) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') });
    first.focus();
    await keys.keyboard('{Enter}');
    await vi.waitFor(() => expect(first.getAttribute('aria-busy')).toBe('true'));
    await scrollAndSettle(30_000);
    vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-0'] });

    saved();

    await vi.waitFor(() => expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(1));
    expect(inView(listTops().get(1) ?? NaN, rowHeight(1))).toBe(true);
  });

  it('a focused game that leaves the list hands focus to the game in its place, in list order, whatever slots show them', { timeout: 60_000 }, async () => {
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    await open(games(0, 600));
    // Down and back: the rows stand in the page in another order than the list's.
    await scrollAndSettle(4_000);
    await scrollAndSettle(0);
    const control = within(entryOf(5) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') });
    control.focus();
    // The server hides game 5 with game 0: game 5 goes without a hand-off of its own.
    vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-0', 'c-5'] });

    within(entryOf(0) as HTMLElement).getByRole('button', { name: msg('games.recommendationNotInterested') }).click();
    await vi.waitFor(() => expect(shownNumbers()).not.toContain(5));
    await settle();

    expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(6);
  });

  it('Tab from the last mounted row goes on to the next game, Shift+Tab from the first to the one before', { timeout: 60_000 }, async () => {
    const keys = await open(games(0, 600));
    const last = Math.max(...shownNumbers());
    focusableIn(entryOf(last) as HTMLElement).at(-1)?.focus();

    await keys.tab();

    expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(last + 1);
    expect(focusableIn(entryOf(last + 1) as HTMLElement)[0]).toBe(document.activeElement);

    await scrollAndSettle(30_000);
    await settle();
    const firstShown = Math.min(...shownNumbers().filter((n) => n !== last + 1));
    focusableIn(entryOf(firstShown) as HTMLElement)[0].focus();
    await settle();

    await keys.tab({ shift: true });

    expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(firstShown - 1);
    expect(focusableIn(entryOf(firstShown - 1) as HTMLElement).at(-1)).toBe(document.activeElement);
  });

  it('Tab from the control before the list enters it at the first game, Shift+Tab from after it at the last, wherever it is scrolled', { timeout: 60_000 }, async () => {
    const keys = await open(games(0, 600), 1200);
    await scrollAndSettle(30_000);
    const stops = focusableIn(document.body);
    const list = results() as HTMLElement;
    const before = stops.filter((stop) => list.compareDocumentPosition(stop) & Node.DOCUMENT_POSITION_PRECEDING).at(-1) as HTMLElement;
    before.focus();

    // From the last control above the list, through whatever else takes Tab there (a disclosure).
    for (let step = 0; step < 5 && !list.contains(document.activeElement); step++) await keys.tab();

    expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(0);

    screen.getByRole('button', { name: msg('games.catalogShowMore') }).focus();
    await keys.tab({ shift: true });

    expect(numberOf(document.activeElement?.closest('.list-entry'))).toBe(599);
  });

  it('measures the rows of a new query anew: heights of the games it replaced are not kept', { timeout: 60_000 }, async () => {
    taller = 50;
    vi.mocked(queryCatalogGames).mockImplementation(async (query) => (query.search ? page(games(1000, 1600)) : page(games(0, 600))));
    render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    await settle();
    for (let top = 0; top <= 30_000; top += 800) await scrollAndSettle(top);
    await scrollAndSettle(0);
    const keys = user();

    // Games 1000 to 1599: 60, 70 or 80 px tall plus `taller`, the same throughout.
    await keys.type(screen.getByRole('textbox', { name: msg('games.catalogSearchPlaceholder') }), 'x');
    await screen.findAllByText('Game 1000', {}, { timeout: 3000 });
    await settle();

    const list = results() as HTMLElement;
    const total = listHeight(list);
    // Measured anew: about 600 rows of 120 px. Kept: the earlier games' heights (70 on average for rows
    // 0 to 99) would make it thousands of px shorter.
    expect(Math.abs(total - 600 * 120)).toBeLessThan(1000);
  });

  it('the way back lands on the game it left at the top of the viewport', { timeout: 60_000 }, async () => {
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games(0, 600)));
    const { unmount } = render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    await settle();
    // Scrolled down through the list: every row passed is measured.
    for (let top = 0; top <= 30_000; top += 800) await scrollAndSettle(top);
    const left = gameAtViewTop();
    const at = position;
    expect(left).toBeGreaterThan(300);
    unmount();
    position = 0;

    render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    await settle();
    // As scrollmemory puts the page back where it was.
    await scrollAndSettle(at);

    expect(gameAtViewTop()).toBe(left);
  });
});

// A drag of the scrollbar's thumb: the scroll position moves by more than a viewport a frame, frame
// after frame (a jump is one such step).
const DRAG = 2_000;

const gridRows = () => [...document.querySelectorAll<HTMLElement>('.grid > .row')];
const blankRows = () => gridRows().filter((row) => row.classList.contains('blank'));
// The cards the player sees: those of the rows not drawn as placeholders.
const liveCells = () => [...document.querySelectorAll<HTMLElement>('.grid > .row:not(.blank) > .row-body > .cell')];
const crossesView = (row: HTMLElement) => offset + rowTop(row) < position + VIEW && offset + rowTop(row) + parseFloat(row.style.height) > position;
// Every card element of the grid, hidden or not, and the game it is bound to.
const bindings = () => new Map(shown().map((cell) => [cell, numberOf(cell)]));

// Bindings of a card element to another game, or a card element made, since `before`.
function rebound(before: Map<HTMLElement, number>): number {
  let count = 0;
  for (const [cell, n] of bindings()) if (before.get(cell) !== n) count++;
  return count;
}

async function drag(steps: number, by = DRAG, each?: () => void) {
  for (let i = 0; i < steps; i++) {
    scrollTo(position + by);
    await frame();
    each?.();
  }
}

// The drag has stopped: frames until no row in view is a placeholder, then until the page is still.
async function rest() {
  await vi.waitFor(() => expect(blankRows().filter(crossesView)).toEqual([]), { timeout: 3000 });
  await settle();
}

describe('Catalog: a drag of the scrollbar thumb', () => {
  it('does not mistake smooth keyboard scrolling for a drag', async () => {
    await open(games(0, 600));
    await fireEvent.keyDown(scroller, { key: 'End' });
    await drag(3, DRAG, () => expect(blankRows()).toHaveLength(0));
    scroller.dispatchEvent(new Event('scrollend'));
    await drag(3);
    expect(blankRows().length).toBeGreaterThan(0);
  });

  it.each([60, 144, 240])('recognises a fast drag from rest on the second step at %i Hz', { timeout: 60_000 }, async (rate) => {
    hz = rate;
    await open(games(0, 600));
    frameTime += 2_000;
    const step = (90 * VIEW) / hz;

    await drag(1, step);
    expect(blankRows()).toHaveLength(0);
    await drag(1, step);
    expect(blankRows().length).toBeGreaterThan(0);
  });

  it.each([30, 60, 144, 240])('defers new cards on a one-second sweep through 600 games at %i Hz', async (rate) => {
    hz = rate;
    await open(games(0, 600));
    // Travel the same distance beyond the initial overscan at every refresh rate.
    await drag(Math.ceil(hz / 6), (39 * VIEW) / hz);
    expect(blankRows().some(crossesView)).toBe(true);
  });

  it.each([30, 60, 144, 240])('keeps showing games during wheel scrolling at 50 viewports per second at %i Hz', { timeout: 60_000 }, async (rate) => {
    hz = rate;
    await open(games(0, 600));
    scroller.dispatchEvent(new WheelEvent('wheel', { deltaY: 500 }));
    await drag(6, (50 * VIEW) / hz, () => expect(blankRows()).toHaveLength(0));
  });

  it.each([30, 60, 144, 240])('keeps cards visible on a slow thumb drag at %i Hz', async (rate) => {
    hz = rate;
    await open(games(0, 600));
    await drag(6, (18 * VIEW) / hz, () => expect(blankRows()).toHaveLength(0));
  });

  it('Tab during a drag reveals the next game across a row boundary', { timeout: 60_000 }, async () => {
    const keys = await open(games(0, 600));
    focusableIn(entryOf(3) as HTMLElement).at(-1)?.focus();
    await drag(5);
    expect(blankRows().length).toBeGreaterThan(0);

    await keys.tab();

    const cell = document.activeElement?.closest<HTMLElement>('.cell');
    expect(numberOf(cell)).toBe(4);
    expect(cell?.dataset.index).toBe('4');
    expect(cell?.closest('.row')?.classList.contains('blank')).toBe(false);
    expect(document.activeElement).toBe(focusableIn(cell as HTMLElement)[0]);
    expect(placeInView(4)).toBe(true);
  });

  it('only bound cards advertise their game indices during and after a drag', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await drag(6);
    expect(document.querySelector('.row.blank .cell')).not.toBeNull();
    expect(document.querySelectorAll('.row.blank [data-index]')).toHaveLength(0);

    await rest();

    const indices = [...document.querySelectorAll<HTMLElement>('.grid [data-index]')].map((cell) => cell.dataset.index);
    expect(new Set(indices).size).toBe(indices.length);
    expectBound();
  });

  it('binds the whole viewport but only one row beyond each edge on the first frame at rest', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    await drag(6);
    await frame();
    expect(blankRows().filter(crossesView)).toHaveLength(3);
    const before = bindings();

    vi.advanceTimersByTime(100);
    await frame();

    // At 12,000 px the viewport crosses rows 29 to 31. Rows 28 and 32 flank them.
    const live = liveCells().map(numberOf);
    expect(live).toEqual(expect.arrayContaining(Array.from({ length: 12 }, (_, i) => 116 + i)));
    expect(blankRows().filter(crossesView)).toHaveLength(0);
    expect(rebound(before)).toBeLessThanOrEqual(20);
    await frame();
    expectBound();
  });

  it('keeps cards visible when resizing repeatedly across a column boundary', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    // Game 360 begins a row at both four and five columns.
    await scrollAndSettle(36_423);
    const first = gameAtViewTop();
    for (const next of [1260, 1000, 1260, 1000]) {
      width = next;
      await frame();
      expect(blankRows()).toHaveLength(0);
      expect(atViewTop(first)).toBe(true);
    }
    await frame();
    expect(blankRows()).toHaveLength(0);
    expect(atViewTop(first)).toBe(true);
  });

  it('keeps cards visible as content above the grid grows and shrinks', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await scrollAndSettle(36_123);
    const first = gameAtViewTop();
    for (const next of [OFFSET + 1200, OFFSET]) {
      offset = next;
      await frame();
      await frame();
      expect(blankRows()).toHaveLength(0);
      expect(gameAtViewTop()).toBe(first);
    }
    await drag(1);
    expect(blankRows()).toHaveLength(0);
  });

  it('draws the rows it brings in as placeholders and binds no card to another game', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    // The first step is a jump: bound as it is today.
    await drag(1);
    const before = bindings();

    await drag(10, DRAG, () => {
      const inView = gridRows().filter(crossesView);
      expect(inView.length).toBeGreaterThan(0);
      for (const row of inView) {
        expect(row.classList.contains('blank')).toBe(true);
        const tiles = row.querySelector<HTMLElement>('.tiles');
        expect(tiles?.getAttribute('aria-hidden')).toBe('true');
        expect(tiles?.textContent?.trim()).toBe('');
        expect(tiles?.querySelectorAll('.tile').length).toBe(4);
      }
    });

    expect(rebound(before)).toBe(0);
    expect(liveCells().filter((cell) => crossesView(cell.closest('.row') as HTMLElement))).toEqual([]);
  });

  it('once it rests, every row in view shows the cards of the games at the scroll position', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await drag(12);
    expect(blankRows().length).toBeGreaterThan(0);

    await rest();

    // 24 300 px into the grid: rows 60 to 62 cross the viewport.
    for (const row of gridRows().filter(crossesView)) expect(row.classList.contains('blank')).toBe(false);
    const live = liveCells().map(numberOf);
    expect(live).toEqual(expect.arrayContaining(Array.from({ length: 12 }, (_, i) => 240 + i)));
    for (const cell of liveCells()) {
      expect(cell.dataset.index).toBe(String(numberOf(cell)));
      expect(placeOf(cell)?.top).toBe(OFFSET + Math.floor(numberOf(cell) / 4) * CARD.height);
    }
  });

  it.each([
    ['a wheel', 120],
    ['a fast wheel', 600],
    ['a page key', 700],
  ])('%s never draws a placeholder', { timeout: 60_000 }, async (_, by) => {
    await open(games(0, 600));

    if (by === 700) await fireEvent.keyDown(scroller, { key: 'PageDown' });
    else scroller.dispatchEvent(new WheelEvent('wheel', { deltaY: by }));
    await drag(30, by, () => expect(blankRows()).toEqual([]));
    await settle();

    expect(blankRows()).toEqual([]);
  });

  it('stops observing hidden card bodies while dragging and measures them again at rest', async () => {
    await open(games(0, 600));
    await drag(5);
    const observed = (row: Element) => [...FakeResizeObserver.live].some((item) => item.observes(row.querySelector('.row-body')!));
    expect(blankRows().length).toBeGreaterThan(0);
    expect(blankRows().some(observed)).toBe(false);
    await rest();
    expect(gridRows().filter(crossesView).every(observed)).toBe(true);
  });

  it('a jump to the end and back draws no placeholder', { timeout: 60_000 }, async () => {
    await open(games(0, 600));

    for (const top of [59_000, 0, 30_000]) {
      scrollTo(top);
      for (let i = 0; i < 6; i++) {
        await frame();
        expect(blankRows()).toEqual([]);
      }
    }
  });

  it('keeps a focused card mounted and focused through the drag and after it', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    const control = focusableIn(entryOf(5) as HTMLElement)[0];
    control.focus();

    await drag(10, DRAG, () => {
      expect(document.activeElement).toBe(control);
      expect(control.closest('.row')?.classList.contains('blank')).toBe(false);
    });
    expect(blankRows().length).toBeGreaterThan(0);
    await rest();

    expect(control.isConnected).toBe(true);
    expect(document.activeElement).toBe(control);
    expect(numberOf(control.closest('.cell'))).toBe(5);
    expect(control.closest<HTMLElement>('.cell')?.dataset.index).toBe('5');
  });

  it('keeps the card of an open game menu bound through the drag', { timeout: 60_000 }, async () => {
    libraryGames.set([owned(0)]);
    const keys = await open(games(0, 600));
    const more = screen.getByRole('button', { name: msg('games.installedMenuFor', { title: 'Game 0' }) });
    await keys.click(more);
    expect(get(gameMenu)?.gameId).toBe('c-0');
    (document.activeElement as HTMLElement | null)?.blur();

    await drag(10, DRAG, () => {
      expect(more.isConnected).toBe(true);
      expect(more.closest('.row')?.classList.contains('blank')).toBe(false);
    });
    expect(blankRows().length).toBeGreaterThan(0);
    await rest();

    expect(more.closest<HTMLElement>('.cell')?.dataset.index).toBe('0');
  });

  it('keeps the focused card bound when the columns change mid-drag and its row takes other games', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    const control = focusableIn(entryOf(5) as HTMLElement)[0];
    control.focus();
    await drag(4);
    expect(blankRows().length).toBeGreaterThan(0);

    // Five across: game 5 opens row 1 now.
    cardWidth = 200;
    await drag(3);

    const cell = document.activeElement?.closest<HTMLElement>('.cell');
    expect(numberOf(cell)).toBe(5);
    expect(cell?.dataset.index).toBe('5');
    expect(cell?.closest('.row')?.classList.contains('blank')).toBe(false);
  });

  it('keeps the rows and the columns of the grid: a placeholder row is not measured by what it hides', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    const height = listHeight(results() as HTMLElement);
    // The hidden cards of a placeholder row still show the games they showed: in a browser they lay
    // out at another height than the row's own games would.
    hiddenHeight = CARD.height + 120;
    await drag(1);

    await drag(10, DRAG, () => {
      expect(blankRows().length).toBeGreaterThan(0);
      for (const row of gridRows()) expect(row.style.height).toBe(`${CARD.height}px`);
      expect(results()?.style.getPropertyValue('--columns')).toBe('4');
      expect(listHeight(results() as HTMLElement)).toBe(height);
    });
    hiddenHeight = undefined;
    await rest();

    for (const row of gridRows()) expect(row.style.height).toBe(`${CARD.height}px`);
    expect(listHeight(results() as HTMLElement)).toBe(height);
  });

  it('asks for no frame once it has rested', { timeout: 60_000 }, async () => {
    await open(games(0, 600));
    await drag(10);
    expect(blankRows().length).toBeGreaterThan(0);
    await rest();
    const frames = vi.spyOn(window, 'requestAnimationFrame');

    for (let i = 0; i < 10; i++) {
      await new Promise((resolve) => setTimeout(resolve, 20));
      for (const observer of [...FakeResizeObserver.live]) observer.deliver();
      await tick();
    }

    expect(frames).not.toHaveBeenCalled();
  });

  it('leaves no timer behind when the page goes mid-drag', { timeout: 60_000 }, async () => {
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games(0, 600)));
    const { unmount } = render(Catalog, { target: scroller });
    await screen.findAllByText('Game 0');
    await settle();
    const pending = new Set<unknown>();
    const set = globalThis.setTimeout;
    const clear = globalThis.clearTimeout;
    vi.spyOn(globalThis, 'setTimeout').mockImplementation(((run: () => void, ms?: number) => {
      const id: unknown = set(() => {
        pending.delete(id);
        run();
      }, ms);
      if ((ms ?? 0) > 0) pending.add(id);
      return id;
    }) as typeof setTimeout);
    vi.spyOn(globalThis, 'clearTimeout').mockImplementation(((id: unknown) => {
      pending.delete(id);
      clear(id as Parameters<typeof clearTimeout>[0]);
    }) as typeof clearTimeout);

    await drag(6);
    expect(blankRows().length).toBeGreaterThan(0);
    expect(pending.size).toBeGreaterThan(0);
    unmount();

    expect(pending.size).toBe(0);
  });
});

// The window's rows cover the viewport: every px of it down to the list's end lies in a row the
// window bound and placed.
function viewportCovered(): boolean {
  const list = results() as HTMLElement;
  const spans = [...list.querySelectorAll<HTMLElement>(':scope > .row')]
    .map((row) => [OFFSET + rowTop(row), OFFSET + rowTop(row) + parseFloat(row.style.height)] as const)
    .sort((a, b) => a[0] - b[0]);
  const bottom = Math.min(position + VIEW, OFFSET + listHeight(list));
  let reached = Math.max(position, OFFSET);
  for (const [top, end] of spans) if (top <= reached) reached = Math.max(reached, end);
  return reached >= bottom;
}

// Game n's row crosses the viewport's top.
const atViewTop = (n: number) => {
  const place = placeOf(entryOf(n));
  return place !== undefined && place.top <= position && position < place.top + place.height;
};

const placeInView = (n: number) => {
  const place = placeOf(entryOf(n));
  return place !== undefined && inView(place.top, place.height);
};

describe('Catalog: switching the view while scrolled', () => {
  beforeEach(() => {
    bounded = true;
  });

  it('grid to list binds the rows across the viewport at once, around the game that was first in view', { timeout: 60_000 }, async () => {
    await open(games(0, 700));
    await scrollAndSettle(36_000);
    const first = gameAtViewTopOf('.grid');
    expect(first).toBeGreaterThan(300);

    catalogView.set('list');
    // No frame and no scroll event from the player: the view's first render.
    await tick();

    expect(results()?.matches('.list')).toBe(true);
    expect(shownNumbers()).toContain(first);
    expect(placeInView(first)).toBe(true);
    expect(viewportCovered()).toBe(true);
    for (const entry of shown()) expect(entry.dataset.index).toBe(String(numberOf(entry)));

    await settle();
    expect(placeInView(first)).toBe(true);
    expect(viewportCovered()).toBe(true);
  });

  it('list to grid binds the rows across the viewport at once, around the game that was first in view', { timeout: 60_000 }, async () => {
    catalogView.set('list');
    await open(games(0, 700));
    for (let top = 0; top <= 30_000; top += 4_000) await scrollAndSettle(top);
    const first = gameAtViewTopOf('.list');
    expect(first).toBeGreaterThan(300);

    catalogView.set('grid');
    await tick();

    expect(results()?.matches('.grid')).toBe(true);
    expect(shownNumbers()).toContain(first);
    expect(placeInView(first)).toBe(true);
    expect(viewportCovered()).toBe(true);
    for (const cell of shown()) expect(cell.dataset.index).toBe(String(numberOf(cell)));

    await settle();
    expect(placeInView(first)).toBe(true);
  });

  it('there and back keeps the game that was first in view', { timeout: 60_000 }, async () => {
    await open(games(0, 700));
    await scrollAndSettle(20_150);
    const first = gameAtViewTopOf('.grid');

    catalogView.set('list');
    await tick();
    await settle();
    catalogView.set('grid');
    await tick();

    expect(placeInView(first)).toBe(true);
    expect(viewportCovered()).toBe(true);
    await settle();
    expect(placeInView(first)).toBe(true);
  });

  it('at the very top nothing moves', { timeout: 60_000 }, async () => {
    await open(games(0, 700));

    catalogView.set('list');
    await tick();
    await settle();

    expect(position).toBe(0);
    expect(shownNumbers()).toContain(0);
    expect(viewportCovered()).toBe(true);
  });

  it.each([
    ['the cover size', () => (cardWidth = 200)],
    ['the width of the page', () => (width = 1260)],
  ])('a change of %s that changes the columns while scrolled deep keeps the viewport bound and the same first game', { timeout: 60_000 }, async (_, change) => {
    await open(games(0, 700));
    await scrollAndSettle(36_123);
    const first = gameAtViewTopOf('.grid');

    change();
    // The new sizes heard after the browser's layout, before its next frame: the rows bound stay.
    for (const observer of [...FakeResizeObserver.live]) observer.deliver();
    await tick();
    expect(viewportCovered()).toBe(true);

    await frame();
    // Five across now, in the frame after the sizes were heard: the same game is at the viewport's top.
    expect(shown().length % 5).toBe(0);
    expect(atViewTop(first)).toBe(true);
    expect(viewportCovered()).toBe(true);
    await settle();
    expect(atViewTop(first)).toBe(true);
  });
});
