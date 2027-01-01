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
  const games = Array.from({ length: 96 }, (_, index) => game('g' + index, 'Game ' + String(index).padStart(3, '0')));

  beforeEach(() => {
    libraryView.set(view);
    libraryGames.set(games);
  });

  it('windows a mid-sized list but keeps the native grid height for its scrollbar', () => {
    libraryGames.set(games.slice(0, 60));
    renderDom(Library);
    const titles = results()!.querySelectorAll('[id$="-title"]');
    if (view === 'grid') {
      expect(results()!.hasAttribute('data-windowed')).toBe(false);
      expect(titles).toHaveLength(60);
    } else {
      expect(titles.length).toBeGreaterThan(0);
      expect(titles.length).toBeLessThan(60);
    }
  });

  it('mounts a bounded number of games, moving the one Tab stop and menu to the last game', async () => {
    const { user } = renderDom(Library);
    const list = results()!;
    expect(list.querySelectorAll('[id$="-title"]').length).toBeLessThan(48);
    expect(focusableIn(list).at(-1)?.getAttribute('aria-label')).toBe(msg('games.installedMenuFor', { title: 'Game 000' }));
    focusableIn(list)[0].focus();
    await user.keyboard('{End}');
    expect(focusedTitle()).toBe('Game 095');
    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe(msg('ui.play'));
    await user.keyboard('{Shift>}{F10}{/Shift}');
    expect(get(gameMenu)?.gameId).toBe('g95');
    closeGameMenu();
    await user.keyboard('{Home}');
    expect(focusedTitle()).toBe('Game 000');
  });

  it('updates the Tab order only for a changed item when a new control appears', async () => {
    renderDom(Library);
    await tick();
    const list = results()!;
    const first = list.querySelector<HTMLElement>('[data-index="0"]')!;
    const next = list.querySelector<HTMLElement>('[data-index="1"]')!;
    const reads = vi.spyOn(first, 'querySelectorAll');
    try {
      const added = document.createElement('button');
      next.append(added);
      await tick();
      expect(added.tabIndex).toBe(-1);
      expect(reads).not.toHaveBeenCalled();
    } finally {
      reads.mockRestore();
    }
  });

  it('releases the extra cover rows after coming back to the top', async () => {
    renderDom(Library);
    const list = results()!;
    const covers = () => list.querySelectorAll('.artwork').length;
    const initial = covers();
    try {
      document.documentElement.scrollTop = view === 'grid' ? 14000 : 3600;
      window.dispatchEvent(new Event('scroll'));
      await vi.waitFor(() => expect(covers()).toBeGreaterThan(initial));
      document.documentElement.scrollTop = 0;
      window.dispatchEvent(new Event('scroll'));
      await vi.waitFor(() => expect(covers()).toBe(initial));
    } finally {
      document.documentElement.scrollTop = 0;
    }
  });

  it('keeps the focused action alive while recycling distant games and releases old rows on shrink', async () => {
    const { user } = renderDom(Library);
    const list = results()!;
    focusableIn(list)[0].focus();
    await user.tab();
    const play = document.activeElement;
    try {
      document.documentElement.scrollTop = view === 'grid' ? 14000 : 3600;
      window.dispatchEvent(new Event('scroll'));
      await vi.waitFor(() => expect(list.textContent).toContain('Game 048'));
      expect(document.activeElement).toBe(play);
      expect(play?.isConnected).toBe(true);
      expect(list.textContent).not.toContain('Game 021');
      expect(list.querySelectorAll('.artwork').length).toBeLessThan(games.length / 2);
      libraryGames.set(games.slice(0, 5));
      await tick();
      expect(list.querySelectorAll('.artwork')).toHaveLength(5);
      expect(list.textContent).not.toContain('Game 048');
    } finally {
      document.documentElement.scrollTop = 0;
    }
  });
});
