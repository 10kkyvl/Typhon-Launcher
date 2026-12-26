// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames, libraryLoaded, runningGames } from '../../lib/stores/library';
import { fireEvent, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { focusableIn } from '../../lib/layers/focus';
import { playGame, stopGame } from '../../lib/services/library';
import { closeGameMenu, gameMenu } from '../../lib/stores/gameMenu';
import { DEFAULT_CHOICES, libraryChoices } from '../../lib/stores/libraryPrefs';
import { libraryView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import Library from './Library.svelte';
import { game, results } from './libraryTesting';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/library')>()),
  getGames: vi.fn(async () => []),
  getCollections: vi.fn(async () => []),
  playGame: vi.fn(async () => {}),
  stopGame: vi.fn(async () => {}),
}));

// Never played: no carousel and no "Recent" row, so the toolbar leads straight into the list.
const titles = ['Alpha', 'Bravo', 'Charlie', 'Delta', 'Echo', 'Foxtrot'];
const COLUMNS = 3;

/** Lays the items out as the grid would on screen: three to a row. */
function layOut() {
  [...(results() as HTMLElement).children].forEach((item, index) => {
    const left = (index % COLUMNS) * 200;
    const top = Math.floor(index / COLUMNS) * 300;
    item.getBoundingClientRect = () => new DOMRect(left, top, 180, 280);
  });
}

/** The game whose item holds focus. */
function focusedTitle(): string | undefined {
  const list = results() as HTMLElement;
  const item = [...list.children].find((child) => child.contains(document.activeElement));
  return item?.querySelector('[id$="-title"]')?.textContent?.trim();
}

/** The control just before the list in the Tab order: the collections row's "+ Collection". */
const beforeList = () => screen.getByRole('button', { name: msg('games.collectionAdd') });

beforeEach(() => {
  libraryChoices.set({ ...DEFAULT_CHOICES });
  libraryLoaded.set(true);
  libraryGames.set(titles.map((title) => game(`g-${title.toLowerCase()}`, title)));
  vi.mocked(playGame).mockClear();
});

afterEach(() => {
  closeGameMenu();
  runningGames.set(new Set());
  vi.mocked(stopGame).mockClear();
  libraryGames.set([]);
  document.body.replaceChildren();
});

describe('Library: the grid by keyboard', () => {
  beforeEach(() => libraryView.set('grid'));

  it('is one Tab stop: Tab enters on the first game\'s title, goes through its own controls, then out', async () => {
    const { user } = renderDom(Library);
    const list = results() as HTMLElement;
    const stops = focusableIn(list);
    expect(stops.every((stop) => list.children[0].contains(stop))).toBe(true);
    beforeList().focus();

    await user.tab();
    expect(focusedTitle()).toBe('Alpha');
    expect(document.activeElement?.textContent).toContain('Alpha');

    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('ui.play'));
    expect(focusedTitle()).toBe('Alpha');

    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Alpha' }));
    expect(document.activeElement?.getAttribute('aria-haspopup')).toBe('menu');
    expect(focusedTitle()).toBe('Alpha');

    await user.tab();
    expect(list.contains(document.activeElement)).toBe(false);
  });

  it('moves on from a card\'s "…" with the arrows, as from its other controls', async () => {
    const { user } = renderDom(Library);
    layOut();
    beforeList().focus();
    await user.tab();
    await user.tab();
    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Alpha' }));

    await user.keyboard('{ArrowDown}');
    expect(focusedTitle()).toBe('Delta');
    expect(document.activeElement?.textContent).toContain('Delta');
    expect(get(gameMenu)).toBeNull();
  });

  it('moves by the rows on screen with the arrows, to the ends with Home and End', async () => {
    const { user } = renderDom(Library);
    layOut();
    beforeList().focus();
    await user.tab();

    const steps: [string, string][] = [
      ['{ArrowRight}', 'Bravo'],
      ['{ArrowDown}', 'Echo'],
      ['{ArrowLeft}', 'Delta'],
      ['{ArrowUp}', 'Alpha'],
      ['{End}', 'Foxtrot'],
      ['{Home}', 'Alpha'],
      ['{ArrowLeft}', 'Alpha'],
    ];
    for (const [key, title] of steps) {
      await user.keyboard(key);
      expect(focusedTitle(), key).toBe(title);
      expect(document.activeElement?.textContent, key).toContain(title);
    }
  });

  it('enters again on the game the player was on last', async () => {
    const { user } = renderDom(Library);
    layOut();
    beforeList().focus();
    await user.tab();
    await user.keyboard('{ArrowDown}{ArrowRight}');
    expect(focusedTitle()).toBe('Echo');

    beforeList().focus();
    await user.tab();

    expect(focusedTitle()).toBe('Echo');
    expect(focusableIn(results() as HTMLElement).every((stop) => (results() as HTMLElement).children[4].contains(stop))).toBe(true);
  });

  it('plays the focused game with Ctrl+Enter', async () => {
    const { user } = renderDom(Library);
    layOut();
    beforeList().focus();
    await user.tab();
    await user.keyboard('{ArrowRight}');

    await user.keyboard('{Control>}{Enter}{/Control}');

    expect(playGame).toHaveBeenCalledWith('g-bravo');
  });
});

describe('Library: the list by keyboard', () => {
  beforeEach(() => libraryView.set('list'));

  it('is one Tab stop and moves up and down, to the ends with Home and End', async () => {
    const { user } = renderDom(Library);
    beforeList().focus();

    await user.tab();
    expect(focusedTitle()).toBe('Alpha');
    expect(document.activeElement?.textContent).toBe('Alpha');

    const steps: [string, string][] = [
      ['{ArrowDown}', 'Bravo'],
      ['{ArrowRight}', 'Bravo'],
      ['{ArrowDown}', 'Charlie'],
      ['{ArrowUp}', 'Bravo'],
      ['{End}', 'Foxtrot'],
      ['{Home}', 'Alpha'],
    ];
    for (const [key, title] of steps) {
      await user.keyboard(key);
      expect(focusedTitle(), key).toBe(title);
      expect(document.activeElement?.textContent, key).toBe(title);
    }

    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('ui.play'));
    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Alpha' }));
    await user.tab();
    expect((results() as HTMLElement).contains(document.activeElement)).toBe(false);
  });

  it('moves on from a row\'s "…" with the arrows, as from its other controls', async () => {
    const { user } = renderDom(Library);
    beforeList().focus();
    await user.tab();
    await user.tab();
    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Alpha' }));

    await user.keyboard('{ArrowDown}');
    expect(focusedTitle()).toBe('Bravo');
    expect(document.activeElement?.textContent).toBe('Bravo');
    expect(get(gameMenu)).toBeNull();
  });

  it('plays the focused game with Ctrl+Enter, once, and not again while its launch is in flight', async () => {
    let release = () => {};
    vi.mocked(playGame).mockReturnValueOnce(new Promise<void>((resolve) => (release = resolve)));
    const { user } = renderDom(Library);
    beforeList().focus();
    await user.tab();
    await user.keyboard('{ArrowDown}');

    await user.keyboard('{Control>}{Enter}{/Control}');
    await user.keyboard('{Meta>}{Enter}{/Meta}');

    expect(playGame).toHaveBeenCalledTimes(1);
    expect(playGame).toHaveBeenCalledWith('g-bravo');
    expect(focusedTitle()).toBe('Bravo');
    release();
  });

  it('takes Ctrl+Enter from the focused control, and a held key launches nothing', async () => {
    const { user } = renderDom(Library);
    beforeList().focus();
    await user.tab();
    const title = document.activeElement as HTMLElement;

    // A held key repeats: only the first press launches, as on a card.
    expect(await fireEvent.keyDown(title, { key: 'Enter', ctrlKey: true, repeat: true })).toBe(false);
    expect(playGame).not.toHaveBeenCalled();

    // Not prevented, Enter would also press the title (open the game) or Play (a second launch).
    expect(await fireEvent.keyDown(title, { key: 'Enter', metaKey: true })).toBe(false);
    expect(playGame).toHaveBeenCalledTimes(1);
  });

  it('does not launch a running game again with Ctrl+Enter', async () => {
    runningGames.set(new Set(['g-alpha']));
    const { user } = renderDom(Library);
    beforeList().focus();
    await user.tab();

    await user.keyboard('{Control>}{Enter}{/Control}');

    expect(playGame).not.toHaveBeenCalled();
    expect(stopGame).not.toHaveBeenCalled();
  });

  it('keeps the remembered game when the view changes', async () => {
    const { user } = renderDom(Library);
    beforeList().focus();
    await user.tab();
    await user.keyboard('{ArrowDown}{ArrowDown}');

    libraryView.set('grid');
    await tick();
    beforeList().focus();
    await user.tab();

    expect(focusedTitle()).toBe('Charlie');
  });
});

describe('Library: the game focus moves to comes into view', () => {
  const into = vi.fn();
  beforeEach(() => {
    into.mockClear();
    HTMLElement.prototype.scrollIntoView = into;
  });
  afterEach(() => {
    delete (HTMLElement.prototype as Partial<HTMLElement>).scrollIntoView;
  });

  const revealed = () => into.mock.contexts.map((element) => (element as HTMLElement).querySelector('[id$="-title"]')?.textContent?.trim());

  it.each(['grid', 'list'] as const)('in the %s, by the least movement, on End and on an arrow', async (view) => {
    libraryView.set(view);
    const { user } = renderDom(Library);
    if (view === 'grid') layOut();
    beforeList().focus();
    await user.tab();

    await user.keyboard('{End}');
    expect(revealed().at(-1)).toBe('Foxtrot');
    await user.keyboard(view === 'grid' ? '{ArrowUp}' : '{ArrowUp}');
    expect(revealed().at(-1)).toBe(view === 'grid' ? 'Charlie' : 'Echo');
    for (const [options] of into.mock.calls) expect(options).toEqual({ block: 'nearest', inline: 'nearest' });
  });
});

describe.each(['grid', 'list'] as const)('Library (%s): a pointer press', (view) => {
  beforeEach(() => libraryView.set(view));

  it('on an item\'s own box (its padding, not a control) takes neither focus nor the Tab stop', async () => {
    const { user } = renderDom(Library);
    const search = screen.getByLabelText(msg('games.librarySearchPlaceholder'));
    search.focus();
    const bravo = (results() as HTMLElement).children[1] as HTMLElement;

    await user.pointer({ keys: '[MouseLeft]', target: bravo });

    expect(document.activeElement).toBe(search);
    beforeList().focus();
    await user.tab();
    expect(focusedTitle()).toBe('Alpha');
  });

  it('on a control of an item still makes that item the Tab stop', async () => {
    const { user } = renderDom(Library);
    const bravo = (results() as HTMLElement).children[1] as HTMLElement;

    await user.click(within(bravo).getByRole('button', { name: msg('ui.play') }));

    expect(playGame).toHaveBeenCalledWith('g-bravo');
    beforeList().focus();
    await user.tab();
    expect(focusedTitle()).toBe('Bravo');
  });
});

describe.each(['grid', 'list'] as const)('Library: long %s', (view) => {
  let seen: Map<Element, (near: boolean) => void>;
  const games = Array.from({ length: 96 }, (_, index) => game('g' + index, 'Game ' + String(index).padStart(3, '0')));

  beforeEach(() => {
    libraryView.set(view);
    libraryGames.set(games);
    seen = new Map();
    vi.stubGlobal('IntersectionObserver', class {
      private nodes = new Set<Element>();
      constructor(private notify: (entries: Partial<IntersectionObserverEntry>[]) => void) {}
      observe(target: Element) {
        this.nodes.add(target);
        seen.set(target, (isIntersecting) => this.notify([{ target, isIntersecting }]));
      }
      unobserve(target: Element) {
        this.nodes.delete(target);
        seen.delete(target);
      }
      disconnect() {
        for (const target of this.nodes) this.unobserve(target);
      }
    });
  });

  afterEach(() => vi.unstubAllGlobals());

  it('does not subscribe distant items to pointer hover until they approach the viewport', async () => {
    const listeners = vi.spyOn(HTMLElement.prototype, 'addEventListener');
    try {
      renderDom(Library);
      const middle = (results() as HTMLElement).children[48];
      const card = view === 'grid' ? middle.querySelector('.card') : middle;
      expect(card).not.toBeNull();
      const enters = () => listeners.mock.calls.filter(([type], i) =>
        type === 'pointerenter' && listeners.mock.contexts[i] === card,
      ).length;
      expect(enters()).toBe(0);
      seen.get(middle)!(true);
      await tick();
      expect(enters()).toBeGreaterThan(0);
    } finally {
      listeners.mockRestore();
    }
  });

  it('keeps the titles reachable while artwork follows the scroller and the keyboard', async () => {
    const { user, unmount } = renderDom(Library);
    const list = results() as HTMLElement;
    const first = list.children[0];
    const middle = list.children[48];
    const last = list.children[games.length - 1];
    expect(list.querySelectorAll('[id$="-title"]')).toHaveLength(games.length);
    expect(list.querySelectorAll('.artwork').length).toBeLessThan(games.length / 2);
    expect(first.querySelector('.artwork')).not.toBeNull();
    // Scrolling with the wheel before any focus enters the list must still
    // leave the menu as the last Tab stop for a backwards entry.
    seen.get(first)!(false);
    await tick();
    const stops = focusableIn(list);
    expect(stops.at(-1)?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Game 000' }));
    expect(middle.querySelector('.artwork')).toBeNull();
    seen.get(middle)!(true);
    await tick();
    expect(middle.querySelector('.artwork')).not.toBeNull();
    seen.get(middle)!(false);
    await tick();
    expect(middle.querySelector('.artwork')).toBeNull();

    focusableIn(list)[0].focus();
    await user.keyboard('{End}');
    expect(focusedTitle()).toBe('Game 095');
    expect(last.querySelector('.artwork')).not.toBeNull();
    await user.tab();
    const play = document.activeElement;
    expect(play?.getAttribute('aria-label')).toBe(msg('ui.play'));
    seen.get(last)!(false);
    await tick();
    expect(document.activeElement).toBe(play);
    expect(play?.isConnected).toBe(true);
    await user.keyboard('{Home}');
    expect(focusedTitle()).toBe('Game 000');
    expect(last.querySelector('.artwork')).toBeNull();

    const late = seen.get(middle)!;
    libraryGames.set(games.slice(0, 5));
    await tick();
    late(true);
    await tick();
    expect(list.querySelectorAll('.artwork')).toHaveLength(5);
    expect(seen.has(middle)).toBe(false);
    await unmount();
    expect(seen.size).toBe(0);
  });
});
