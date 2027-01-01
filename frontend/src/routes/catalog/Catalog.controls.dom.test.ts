import { screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { playGame, setFavorite, stopGame, type LibraryGame } from '../../lib/services/library';
import { defaultPreferences, emptyProfile, getDiscovery, getRecommendationPreferences, getRecommendationProfile, saveRecommendationPreferences, setNotInterested } from '../../lib/services/recommendations';
import { queryCatalogGames, type CatalogGame } from '../../lib/services/sources';
import { libraryGames, runningGames } from '../../lib/stores/library';
import { resetHistory } from '../../lib/stores/router';
import { dismissToast, toasts } from '../../lib/stores/toasts';
import { catalogView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import Catalog from './Catalog.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/recommendations', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/recommendations')>()),
  setNotInterested: vi.fn(),
  getRecommendationPreferences: vi.fn(),
  saveRecommendationPreferences: vi.fn(),
  getRecommendationProfile: vi.fn(),
  getDiscovery: vi.fn(),
}));
vi.mock('../../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/library')>()),
  playGame: vi.fn(),
  stopGame: vi.fn(),
  setFavorite: vi.fn(),
}));
vi.mock('../../lib/services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/sources')>()),
  queryCatalogGames: vi.fn(),
}));

const page = (items: Partial<CatalogGame>[], total = items.length) => ({
  items: items as CatalogGame[],
  total,
  page: 1,
  pageSize: 60,
});

// The accessible name of the one button whose name holds `title`.
async function nameOf(title: string): Promise<string> {
  let found = '';
  await screen.findByRole('button', {
    name: (name) => {
      if (!name.includes(title)) return false;
      found = name;
      return true;
    },
  });
  return found;
}

const times = (text: string, word: string) => text.split(word).length - 1;

const games = [{ id: 'c-celeste', title: 'Celeste' }, { id: 'c-hades', title: 'Hades' }, { id: 'c-tunic', title: 'Tunic' }];

// What the saved preferences answer from now on: the games put away, and whether the catalog hides them.
function putAway(ids: string[], hideNotInterested = true) {
  vi.mocked(getRecommendationPreferences).mockResolvedValue({ ...defaultPreferences(), hideNotInterested, notInterested: ids });
}

const notInterestedButtons = () => screen.findAllByRole('button', { name: msg('games.recommendationNotInterested') });
const offers = () => get(toasts).filter((item) => item.action);
const rowTitles = () => [...document.querySelectorAll('.list-title')].map((node) => node.textContent);

// The host's part of a toast's action: the toast goes, then its action runs.
function take(offer: { id: number; action?: { run: () => void } }) {
  dismissToast(offer.id);
  offer.action?.run();
}

const pick = (id: string, title: string) => ({ game: { id, title } as CatalogGame, reason: 'popular' });
const shelfTitles = () => [...document.querySelectorAll('.recommendations .pick')].map((node) => node.textContent?.match(/Pick \w/)?.[0]);

beforeEach(() => {
  // The page keeps its state for the way back; each test starts on a fresh history.
  resetHistory();
  vi.mocked(queryCatalogGames).mockReset();
  vi.mocked(setNotInterested).mockReset();
  vi.mocked(getRecommendationProfile).mockResolvedValue(emptyProfile());
  vi.mocked(getDiscovery).mockReset();
  vi.mocked(getDiscovery).mockResolvedValue({ items: [], fallback: false, profile: emptyProfile() });
  putAway([]);
});

afterEach(() => {
  catalogView.set('grid');
  toasts.set([]);
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

describe('Catalog: loading', () => {
  it('the first page shows the base spinner named by what is loading, over the skeleton', async () => {
    vi.mocked(queryCatalogGames).mockReturnValue(new Promise(() => {}));
    renderDom(Catalog);

    expect((await screen.findByText(msg('games.catalogLoadingLabel'))).closest('.spinner[role="status"]')).not.toBeNull();
  });
});

describe('Catalog: the toolbar while the catalog loads', () => {
  it('uses the larger controls only for filters and keeps the two visibility choices independent', async () => {
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(saveRecommendationPreferences).mockResolvedValueOnce(undefined).mockResolvedValueOnce(undefined);
    const { user } = renderDom(Catalog);
    const filters = within(document.querySelector('.chips') as HTMLElement);
    const all = filters.getByRole('button', { name: msg('games.filterAll') });
    const library = filters.getByRole('button', { name: msg('games.catalogHideLibrary') });
    const dismissed = filters.getByRole('button', { name: msg('games.catalogHideDismissed') });
    await vi.waitFor(() => expect(library.hasAttribute('aria-disabled')).toBe(false));
    for (const control of [all, library, dismissed]) {
      expect(control.matches('.chip.large.filled')).toBe(true);
    }
    expect(document.querySelector('.controls .chip.large')).toBeNull();
    const pressed = () => [library, dismissed].map(button => button.getAttribute('aria-pressed') === 'true');
    const [a, b] = pressed();
    await user.click(library);
    expect(pressed()).toEqual([!a, b]);
    dismissed.focus();
    await user.keyboard('{Enter}');
    expect(pressed()).toEqual([!a, !b]);
    expect(saveRecommendationPreferences).toHaveBeenLastCalledWith(expect.objectContaining({ hideLibrary: !a, hideNotInterested: !b }));
    expect(document.activeElement).toBe(dismissed);
  });

  it('holds every filter, the sorting and the view: each stays reachable, says why, and a press does nothing; then lets them go', async () => {
    let read!: (preferences: ReturnType<typeof defaultPreferences>) => void;
    vi.mocked(getRecommendationPreferences).mockReturnValue(new Promise((resolve) => (read = resolve)));
    vi.mocked(queryCatalogGames).mockReturnValue(new Promise(() => {}));
    const { user } = renderDom(Catalog);
    const why = msg('games.catalogLoadingLabel');
    const group = await screen.findByRole('radiogroup', { name: msg('games.viewLabel') });
    const held = [...document.querySelectorAll<HTMLButtonElement>('.controls button, .chips button')];
    const radios = within(group).getAllByRole('radio');
    const others = held.filter((button) => !radios.includes(button));
    expect(others.map((button) => button.textContent?.trim() || button.getAttribute('aria-label'))).toEqual(expect.arrayContaining([
      msg('games.filterAll'), msg('games.catalogHideLibrary'), msg('games.catalogHideDismissed'),
    ]));
    expect(others.length).toBeGreaterThanOrEqual(6);

    for (const button of held) {
      expect(button.matches(':disabled')).toBe(false);
      expect(button.getAttribute('aria-disabled')).toBe('true');
    }
    for (const button of others) {
      expect(tabbable(button)).toBe(true);
      expect(description(button)).toBe(why);
    }
    expect(description(group)).toBe(why);
    expect(tabbable(within(group).getByRole('radio', { checked: true }))).toBe(true);

    const pressed = (button: HTMLElement) => button.getAttribute('aria-pressed');
    const before = others.map(pressed);
    for (const button of [...others, ...radios]) {
      button.focus();
      await user.keyboard('{Enter}');
      await user.click(button);
      await user.keyboard('{Escape}');
    }
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(screen.queryByRole('menu')).toBeNull();
    expect(others.map(pressed)).toEqual(before);
    expect(get(catalogView)).toBe('grid');

    read(defaultPreferences());

    await vi.waitFor(() => expect(held.filter((button) => button.hasAttribute('aria-disabled'))).toEqual([]));
    expect(held.every((button) => button.isConnected && description(button) === '')).toBe(true);
  });
});

describe('Catalog: messages about the page', () => {
  it('general picks in place of personal ones are said on the base notice, as a status', async () => {
    vi.mocked(queryCatalogGames).mockResolvedValue({ ...page([{ id: 'c-celeste', title: 'Celeste' }]), personalizationFallback: true });
    renderDom(Catalog);

    const notice = (await screen.findByText(msg('games.recommendationFallback'))).closest('.notice');
    expect(notice?.getAttribute('data-tone')).toBe('info');
    expect(notice?.querySelector('[role="status"]')?.textContent).toContain(msg('games.recommendationFallback'));
  });

});

describe('Catalog: a game put away', () => {
  it('leaves the list in place: the game goes, the rest stay as they are, and no page is asked for again', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [first] = await notInterestedButtons();
    const hades = screen.getByText('Hades');
    const asked = vi.mocked(queryCatalogGames).mock.calls.length;
    putAway(['c-celeste']);

    await user.click(first);

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    expect(hades.isConnected).toBe(true);
    expect(vi.mocked(queryCatalogGames).mock.calls.length).toBe(asked);
    expect(screen.getByText(msg('games.catalogShownOf', { shown: 2, total: 2 }))).toBeTruthy();
    expect(screen.getByText(msg('games.catalogTotalCount', { count: 2 }))).toBeTruthy();
  });

  it('is said by a toast, whose Undo puts the game back where it was', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const buttons = await notInterestedButtons();
    const asked = vi.mocked(queryCatalogGames).mock.calls.length;
    putAway(['c-hades']);
    await user.click(buttons[1]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Celeste', 'Tunic']));

    const [offer] = offers();
    expect(offers()).toHaveLength(1);
    expect(offer.message).toBe(msg('games.recommendationDismissed', { title: 'Hades' }));
    expect(offer.kind).toBe('success');
    expect(offer.action?.label).toBe(msg('games.recommendationUndo'));
    expect(screen.queryByText(offer.message)).toBeNull();

    putAway([]);
    offer.action?.run();

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Celeste', 'Hades', 'Tunic']));
    expect(setNotInterested).toHaveBeenLastCalledWith('c-hades', false);
    expect(vi.mocked(queryCatalogGames).mock.calls.length).toBe(asked);
    expect(offers()).toHaveLength(0);
  });

  it('offers to undo the last one only', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    putAway(['c-celeste']);
    await user.click((await notInterestedButtons())[0]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    putAway(['c-celeste', 'c-hades']);
    await vi.waitFor(async () => expect((await notInterestedButtons())[0].hasAttribute('aria-disabled')).toBe(false));

    await user.click((await notInterestedButtons())[0]);

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Tunic']));
    expect(offers().map((item) => item.message)).toEqual([msg('games.recommendationDismissed', { title: 'Hades' })]);
  });

  it('stays on the list as put away when the catalog shows such games, and nothing is asked for again', async () => {
    catalogView.set('list');
    putAway([], false);
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [first] = await notInterestedButtons();
    const asked = vi.mocked(queryCatalogGames).mock.calls.length;
    putAway(['c-celeste'], false);

    await user.click(first);

    await screen.findByRole('button', { name: msg('games.recommendationRestore') });
    expect(rowTitles()).toEqual(['Celeste', 'Hades', 'Tunic']);
    expect(vi.mocked(queryCatalogGames).mock.calls.length).toBe(asked);
    expect(screen.getByText(msg('games.catalogShownOf', { shown: 3, total: 3 }))).toBeTruthy();
  });

  it('hands the focus of the pressed button to the game that took its place', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [first] = await notInterestedButtons();
    putAway(['c-celeste']);
    first.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    await vi.waitFor(() => expect(document.activeElement?.closest('.list-entry')?.textContent).toContain('Hades'));
  });

  it('hands the focus to the game before it when the last one on the list goes', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const last = (await notInterestedButtons())[2];
    putAway(['c-tunic']);
    last.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Celeste', 'Hades']));
    await vi.waitFor(() => expect(document.activeElement?.closest('.list-entry')?.textContent).toContain('Hades'));
  });

  // Celeste, then Hades while Celeste's choice is still saved; the saved choices answer one, then both.
  async function twoInARow() {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page([...games, { id: 'c-inside', title: 'Inside' }]));
    let answer!: () => void;
    vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>((resolve) => (answer = resolve))).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [celeste, hades] = await notInterestedButtons();
    celeste.focus();
    await user.keyboard('{Enter}');
    await vi.waitFor(() => expect(celeste.getAttribute('aria-busy')).toBe('true'));
    hades.focus();
    await user.keyboard('{Enter}');
    putAway(['c-celeste', 'c-hades']);
    vi.mocked(getRecommendationPreferences).mockResolvedValueOnce({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['c-celeste'] });
    return { answer };
  }

  it('hands the focus on from a game put away behind another by the list as it stands when its turn comes', async () => {
    const { answer } = await twoInARow();

    answer();

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Tunic', 'Inside']));
    await vi.waitFor(() => expect(document.activeElement?.closest('.list-entry')?.textContent).toBeTruthy());
    expect(document.activeElement?.closest('.list-entry')?.textContent).toContain('Tunic');
  });

  it('leaves the focus where the player moved it while the choice waited its turn', async () => {
    const { answer } = await twoInARow();
    const search = screen.getByRole('textbox', { name: msg('games.catalogSearchPlaceholder') });
    search.focus();

    answer();

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Tunic', 'Inside']));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(document.activeElement).toBe(search);
  });
});

describe('Catalog: a game put away, at the edges', () => {
  it('hides the game itself and not an edition of it: the list hides what the server leaves out, no more', async () => {
    catalogView.set('list');
    const base = { id: 'c-witcher', title: 'Witcher 3' };
    const edition = { id: 'c-witcher-goty', title: 'Witcher 3 GOTY', aliasIds: ['c-witcher'] };
    vi.mocked(queryCatalogGames).mockResolvedValue(page([base, edition, { id: 'c-tunic', title: 'Tunic' }]));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [first] = await notInterestedButtons();
    putAway(['c-witcher']);

    await user.click(first);

    await vi.waitFor(() => expect(rowTitles()).not.toContain('Witcher 3'));
    expect(rowTitles()).toEqual(['Witcher 3 GOTY', 'Tunic']);
    expect(screen.getByText(msg('games.catalogShownOf', { shown: 2, total: 2 }))).toBeTruthy();
  });

  // The mark follows the hide: the game itself, by its id or its server id. An edition carries its base
  // game among its aliases, and a Return on it would restore nothing of its own.
  for (const view of ['list', 'grid'] as const) {
    it(`${view}: marks as put away the game itself, by its id or its server id, and not an edition of a game put away`, async () => {
      catalogView.set(view);
      putAway(['c-witcher', 's-hades'], false);
      vi.mocked(queryCatalogGames).mockResolvedValue(page([
        { id: 'c-witcher', title: 'Witcher 3' },
        { id: 'c-witcher-goty', title: 'Witcher 3 GOTY', aliasIds: ['c-witcher'] },
        { id: 'c-hades', serverId: 's-hades', title: 'Hades' },
      ]));
      renderDom(Catalog);

      const names = [msg('games.recommendationRestore'), msg('games.recommendationNotInterested')];
      const choices = await screen.findAllByRole('button', { name: (name) => names.includes(name) });
      // The name of the put-away choice on each game, in the order of the games.
      expect(choices.map((button) => button.getAttribute('aria-label'))).toEqual([
        msg('games.recommendationRestore'), msg('games.recommendationNotInterested'), msg('games.recommendationRestore'),
      ]);
    });
  }

  it('offers the undo again when it could not be saved', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValueOnce(undefined);
    const { user } = renderDom(Catalog);
    putAway(['c-hades']);
    await user.click((await notInterestedButtons())[1]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Celeste', 'Tunic']));
    vi.mocked(setNotInterested).mockRejectedValueOnce(new Error('typhon:catalog.recommendation_save_failed: disk'));

    take(offers()[0]);

    await vi.waitFor(() => expect(get(toasts).some((item) => item.kind === 'danger')).toBe(true));
    expect(rowTitles()).toEqual(['Celeste', 'Tunic']);
    expect(offers().map((item) => item.message)).toEqual([msg('games.recommendationDismissed', { title: 'Hades' })]);

    vi.mocked(setNotInterested).mockResolvedValueOnce(undefined);
    putAway([]);
    take(offers()[0]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Celeste', 'Hades', 'Tunic']));
  });

  it('keeps the offer of the last game when the undo of an earlier one is taken meanwhile', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValueOnce(undefined);
    const { user } = renderDom(Catalog);
    putAway(['c-celeste']);
    await user.click((await notInterestedButtons())[0]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    const [earlier] = offers();
    await vi.waitFor(async () => expect((await notInterestedButtons())[0].hasAttribute('aria-disabled')).toBe(false));
    let answer!: () => void;
    vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>((resolve) => (answer = resolve)));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    putAway(['c-celeste', 'c-hades']);
    await user.click((await notInterestedButtons())[0]);

    take(earlier);
    answer();

    await vi.waitFor(() => expect(setNotInterested).toHaveBeenLastCalledWith('c-celeste', false));
    await vi.waitFor(async () => expect((await notInterestedButtons())[0].hasAttribute('aria-disabled')).toBe(false));
    expect(offers().map((item) => item.message)).toEqual([msg('games.recommendationDismissed', { title: 'Hades' })]);
  });

  it('asks for the next page when every loaded game is put away, and does not say the catalog is empty', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockImplementation(async (query) => (query.page ?? 1) === 1
      ? page([games[0]], 2)
      : { ...page([{ id: 'c-ori', title: 'Ori' }], 2), page: 2 });
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const [only] = await notInterestedButtons();
    putAway(['c-celeste']);

    await user.click(only);

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Ori']));
    expect(screen.queryByText(msg('games.catalogEmptyTitle'))).toBeNull();
    expect(vi.mocked(queryCatalogGames).mock.calls.map(([query]) => query.page)).toEqual([1, 2]);
  });

  it('a pick put away leaves the shelf at once and another takes its place; the shelf is never emptied, the list not asked for again', async () => {
    const forYou = { ...emptyProfile(), defaultSort: 'for-you' as const, confidence: 1 };
    vi.mocked(getRecommendationProfile).mockResolvedValue(forYou);
    const first = ['A', 'B', 'C', 'D', 'E'].map((name) => pick(`p-${name}`, `Pick ${name}`));
    vi.mocked(getDiscovery).mockResolvedValue({ items: first, fallback: false, profile: forYou });
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick B', 'Pick C', 'Pick D', 'Pick E']));
    const asked = vi.mocked(queryCatalogGames).mock.calls.length;
    let answer!: (result: Awaited<ReturnType<typeof getDiscovery>>) => void;
    vi.mocked(getDiscovery).mockReturnValue(new Promise((resolve) => (answer = resolve)));
    putAway(['p-B']);
    const shelf = document.querySelector('.recommendations') as HTMLElement;

    await user.click(within(shelf).getAllByRole('button', { name: msg('games.recommendationNotInterested') })[1]);

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick C', 'Pick D', 'Pick E']));
    await vi.waitFor(() => expect(answer).toBeTypeOf('function'));
    expect(within(shelf).queryByText(msg('games.recommendationLoading'))).toBeNull();
    answer({ items: [...first.filter((item) => item.game.id !== 'p-B'), pick('p-F', 'Pick F')], fallback: false, profile: forYou });

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick C', 'Pick D', 'Pick E', 'Pick F']));
    expect(vi.mocked(queryCatalogGames).mock.calls.length).toBe(asked);
  });

  it('the way back to the catalog shows the loaded pages without the game, and asks for nothing', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user, unmount } = renderDom(Catalog);
    putAway(['c-celeste']);
    await user.click((await notInterestedButtons())[0]);
    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    await vi.waitFor(async () => expect((await notInterestedButtons())[0].hasAttribute('aria-disabled')).toBe(false));
    const asked = vi.mocked(queryCatalogGames).mock.calls.length;
    unmount();

    renderDom(Catalog);

    await vi.waitFor(() => expect(rowTitles()).toEqual(['Hades', 'Tunic']));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(vi.mocked(queryCatalogGames).mock.calls.length).toBe(asked);
  });
});

describe('Catalog: a pick put away from the keyboard', () => {
  type Discovery = Awaited<ReturnType<typeof getDiscovery>>;

  // A shelf of `names` under a profile of its own (the shelf's answers stay cached by profile from one
  // test to the next); the refill after a pick leaves waits for `answer`.
  async function shelfOf(names: string[], confidence: number) {
    const forYou = { ...emptyProfile(), defaultSort: 'for-you' as const, confidence };
    vi.mocked(getRecommendationProfile).mockResolvedValue(forYou);
    const picks = names.map((name) => pick(`p-${name}`, `Pick ${name}`));
    vi.mocked(getDiscovery).mockResolvedValue({ items: picks, fallback: false, profile: forYou });
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    await vi.waitFor(() => expect(shelfTitles()).toEqual(names.map((name) => `Pick ${name}`)));
    const refill = { answer: undefined as ((result: Discovery) => void) | undefined };
    vi.mocked(getDiscovery).mockReturnValue(new Promise((resolve) => (refill.answer = resolve)));
    const shelf = document.querySelector('.recommendations') as HTMLElement;
    const press = async (index: number) => {
      within(shelf).getAllByRole('button', { name: msg('games.recommendationNotInterested') })[index].focus();
      await user.keyboard('{Enter}');
    };
    const answer = async (rest: string[]) => {
      await vi.waitFor(() => expect(refill.answer).toBeTypeOf('function'));
      refill.answer?.({ items: rest.map((name) => pick(`p-${name}`, `Pick ${name}`)), fallback: false, profile: forYou });
    };
    return { shelf, press, answer };
  }

  const focusedPick = () => document.activeElement?.closest('.recommendations .pick')?.textContent?.match(/Pick \w/)?.[0];

  it('hands the focus to the pick that takes its place, and keeps it there when the refill comes', async () => {
    const { press, answer } = await shelfOf(['A', 'B', 'C', 'D', 'E'], 0.8);
    putAway(['p-B']);

    await press(1);

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick C', 'Pick D', 'Pick E']));
    await vi.waitFor(() => expect(focusedPick()).toBe('Pick C'));
    await answer(['A', 'C', 'D', 'E', 'F']);
    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick C', 'Pick D', 'Pick E', 'Pick F']));
    expect(focusedPick()).toBe('Pick C');
  });

  it('moves the focus on to the pick in the same place when the refill drops the focused one', async () => {
    const { press, answer } = await shelfOf(['A', 'B', 'C', 'D', 'E'], 0.75);
    putAway(['p-B']);
    await press(1);
    await vi.waitFor(() => expect(focusedPick()).toBe('Pick C'));

    await answer(['A', 'D', 'E', 'F', 'G']);

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick D', 'Pick E', 'Pick F', 'Pick G']));
    await vi.waitFor(() => expect(focusedPick()).toBe('Pick D'));
  });

  it('hands the focus on from a pick put away behind another by the shelf as it stands when its turn comes', async () => {
    const { press } = await shelfOf(['A', 'B', 'C', 'D', 'E'], 0.6);
    let saved!: () => void;
    vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>((resolve) => (saved = resolve)));
    await press(1);
    await press(2);
    putAway(['p-B', 'p-C']);
    vi.mocked(getRecommendationPreferences).mockResolvedValueOnce({ ...defaultPreferences(), hideNotInterested: true, notInterested: ['p-B'] });

    saved();

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick D', 'Pick E']));
    await vi.waitFor(() => expect(focusedPick()).toBeTruthy());
    expect(focusedPick()).toBe('Pick D');
  });

  it('hands the focus to the pick before it when the last one goes', async () => {
    const { press } = await shelfOf(['A', 'B', 'C'], 0.7);
    putAway(['p-C']);

    await press(2);

    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick B']));
    await vi.waitFor(() => expect(focusedPick()).toBe('Pick B'));
  });

  it("hands the focus to the shelf's Refresh when no pick is left", async () => {
    const { shelf, press, answer } = await shelfOf(['A'], 0.65);
    putAway(['p-A']);

    await press(0);

    const refresh = within(shelf).getByRole('button', { name: msg('games.recommendationRefresh') });
    await vi.waitFor(() => expect(document.activeElement).toBe(refresh));
    await answer(['B', 'C']);
    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick B', 'Pick C']));
    expect(document.activeElement).toBe(refresh);
  });
});

describe('Catalog: while a choice about a game is saved', () => {
  const idle = (button: HTMLElement) => !button.hasAttribute('aria-busy') && !button.hasAttribute('aria-disabled') && tabbable(button);

  for (const view of ['list', 'grid'] as const) {
    it(`${view}: only that game's control is busy; another game's press waits its turn and is saved after it`, async () => {
      catalogView.set(view);
      vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
      let answer!: () => void;
      vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>((resolve) => (answer = resolve))).mockResolvedValue(undefined);
      const { user } = renderDom(Catalog);
      const [celeste, hades, tunic] = await notInterestedButtons();

      await user.click(celeste);

      await vi.waitFor(() => expect(celeste.getAttribute('aria-busy')).toBe('true'));
      expect(idle(hades)).toBe(true);
      expect(idle(tunic)).toBe(true);
      celeste.focus();
      await user.keyboard('{Enter}');
      await user.click(hades);
      await vi.waitFor(() => expect(hades.getAttribute('aria-busy')).toBe('true'));
      expect(idle(tunic)).toBe(true);
      expect(setNotInterested).toHaveBeenCalledTimes(1);

      putAway(['c-celeste', 'c-hades']);
      answer();

      await vi.waitFor(() => expect(vi.mocked(setNotInterested).mock.calls).toEqual([['c-celeste', true], ['c-hades', true]]));
      await vi.waitFor(() => expect(screen.queryAllByText('Hades')).toHaveLength(0));
      expect(screen.queryAllByText('Celeste')).toHaveLength(0);
      expect(screen.queryAllByText('Tunic').length).toBeGreaterThan(0);
      await vi.waitFor(async () => expect(idle((await notInterestedButtons())[0])).toBe(true));
    });
  }

  it("on the shelf: only that pick's control is busy, the other picks and the list stay usable", async () => {
    // A profile of its own: the shelf's answers stay cached by profile from one test to the next.
    const forYou = { ...emptyProfile(), defaultSort: 'for-you' as const, confidence: 0.9 };
    vi.mocked(getRecommendationProfile).mockResolvedValue(forYou);
    const picks = ['A', 'B', 'C'].map((name) => pick(`p-${name}`, `Pick ${name}`));
    vi.mocked(getDiscovery).mockResolvedValue({ items: picks, fallback: false, profile: forYou });
    vi.mocked(queryCatalogGames).mockResolvedValue(page(games));
    vi.mocked(setNotInterested).mockReturnValueOnce(new Promise<void>(() => {}));
    const { user } = renderDom(Catalog);
    await vi.waitFor(() => expect(shelfTitles()).toEqual(['Pick A', 'Pick B', 'Pick C']));
    const shelf = document.querySelector('.recommendations') as HTMLElement;
    const onShelf = () => within(shelf).getAllByRole('button', { name: msg('games.recommendationNotInterested') });
    await vi.waitFor(() => expect(onShelf().every(idle)).toBe(true));

    await user.click(onShelf()[1]);

    await vi.waitFor(() => expect(onShelf()[1].getAttribute('aria-busy')).toBe('true'));
    expect(idle(onShelf()[0])).toBe(true);
    expect(idle(onShelf()[2])).toBe(true);
    const inList = (await notInterestedButtons()).filter((button) => !shelf.contains(button));
    expect(inList).toHaveLength(3);
    expect(inList.every(idle)).toBe(true);
  });
});

type Answer = Awaited<ReturnType<typeof queryCatalogGames>>;

function deferred() {
  let resolve!: (value: Answer) => void;
  const promise = new Promise<Answer>((res) => (resolve = res));
  return { promise, resolve };
}

// Presses the Retry inside `notice` from the keyboard and checks it holds the notice and the focus.
async function retryHolds(notice: HTMLElement, keys: ReturnType<typeof renderDom>['user']) {
  const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
  retry.focus();
  await keys.keyboard('{Enter}');
  expect(retry.getAttribute('aria-busy')).toBe('true');
  expect(notice.isConnected).toBe(true);
  expect(document.activeElement).toBe(retry);
}

describe('Catalog: retrying', () => {
  it('a failed first page: the danger notice keeps its busy Retry and the focus, then focus goes to the first game', async () => {
    const again = deferred();
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(again.promise);
    const { user } = renderDom(Catalog);
    const notice = (await screen.findByText(msg('games.catalogUnavailableTitle'))).closest('.notice') as HTMLElement;
    expect(notice.getAttribute('data-tone')).toBe('danger');

    await retryHolds(notice, user);
    expect(screen.queryByText(msg('games.catalogLoadingLabel'))).toBeNull();

    again.resolve(page([{ id: 'c-celeste', title: 'Celeste' }]));
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement?.closest('.list-entry')?.textContent).toContain('Celeste'));
  });

  it('an offline page: the warning notice keeps its busy Retry and the focus until the answer', async () => {
    const again = deferred();
    vi.mocked(queryCatalogGames).mockResolvedValueOnce({ ...page([{ id: 'c-celeste', title: 'Celeste' }]), offline: true }).mockReturnValueOnce(again.promise);
    const { user } = renderDom(Catalog);
    const notice = (await screen.findByText(msg('games.catalogOffline'))).closest('.notice') as HTMLElement;
    expect(notice.getAttribute('data-tone')).toBe('warning');

    await retryHolds(notice, user);

    again.resolve(page([{ id: 'c-celeste', title: 'Celeste' }]));
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
  });

  it('an offline page whose Retry fails: the same notice says the catalog is unavailable and keeps the focus', async () => {
    let fail!: (err: unknown) => void;
    vi.mocked(queryCatalogGames)
      .mockResolvedValueOnce({ ...page([{ id: 'c-celeste', title: 'Celeste' }]), offline: true })
      .mockReturnValueOnce(new Promise<Answer>((_resolve, reject) => (fail = reject)));
    const { user } = renderDom(Catalog);
    const notice = (await screen.findByText(msg('games.catalogOffline'))).closest('.notice') as HTMLElement;
    const region = notice.querySelector('[role="alert"], [role="status"]') as HTMLElement;
    await retryHolds(notice, user);
    const retry = document.activeElement;

    fail(new Error('offline'));

    await vi.waitFor(() => expect(notice.getAttribute('data-tone')).toBe('danger'));
    expect(notice.isConnected).toBe(true);
    expect(notice.textContent).toContain(msg('games.catalogUnavailableTitle'));
    expect(document.activeElement).toBe(retry);
    await vi.waitFor(() => expect(retry?.hasAttribute('aria-busy')).toBe(false));
    // New words are said by their change inside the live region itself; the same words would come back
    // as a new node instead (the next test).
    expect(region.isConnected).toBe(true);
    expect(region.textContent).toContain(msg('games.catalogUnavailableTitle'));
    expect(region.textContent).not.toContain(msg('games.catalogOffline'));
  });

  it('a failed first page whose Retry fails again: the notice stays, says it again and keeps the focus', async () => {
    vi.mocked(queryCatalogGames).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(Catalog);
    const notice = (await screen.findByText(msg('games.catalogUnavailableTitle'))).closest('.notice') as HTMLElement;
    const region = notice.querySelector('[role="alert"], [role="status"]') as HTMLElement;
    const before = region.firstElementChild;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(retry.hasAttribute('aria-busy')).toBe(false));
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    await vi.waitFor(() => expect(region.firstElementChild).not.toBe(before));
    expect(region.textContent).toContain(msg('games.catalogUnavailableTitle'));
  });
});

describe('Catalog: a new search after a failed first page', () => {
  it('shows the new request loading, not the old failure with an idle Retry', async () => {
    vi.mocked(queryCatalogGames).mockRejectedValueOnce(new Error('offline')).mockReturnValue(new Promise(() => {}));
    const { user } = renderDom(Catalog);
    const failure = (await screen.findByText(msg('games.catalogUnavailableTitle'))).closest('.notice') as HTMLElement;

    await user.type(screen.getByRole('textbox', { name: msg('games.catalogSearchPlaceholder') }), 'hades');

    await vi.waitFor(() => expect(vi.mocked(queryCatalogGames).mock.calls.at(-1)?.[0]).toMatchObject({ search: 'hades' }), { timeout: 2000 });
    expect(screen.getByText(msg('games.catalogLoadingLabel')).closest('.spinner[role="status"]')).not.toBeNull();
    expect(failure.isConnected).toBe(false);
    expect(screen.queryByText(msg('games.catalogUnavailableTitle'))).toBeNull();
  });
});

describe('Catalog: the next page', () => {
  // The second page fails (its warm-up included) until `fails` turns false; then it waits for `answer`.
  function secondPage() {
    const state = { fails: true as boolean | Error, answer: deferred() };
    vi.mocked(queryCatalogGames).mockImplementation(async (query) => {
      if ((query.page ?? 1) === 1) return page([{ id: 'c-celeste', title: 'Celeste' }], 2);
      if (state.fails) throw state.fails instanceof Error ? state.fails : new Error('offline');
      return state.answer.promise;
    });
    return state;
  }

  it('"Show more" is busy while it loads, keeps its words and the focus', async () => {
    const state = secondPage();
    state.fails = false;
    const { user } = renderDom(Catalog);
    const more = await screen.findByRole('button', { name: msg('games.catalogShowMore') });
    more.focus();

    await user.keyboard('{Enter}');

    expect(more.getAttribute('aria-busy')).toBe('true');
    expect(more.hasAttribute('disabled')).toBe(false);
    expect(more.textContent?.trim()).toBe(msg('games.catalogShowMore'));
    expect(document.activeElement).toBe(more);
  });

  it('pressed from the keyboard and failed: focus goes to the Retry of the notice that took its place', async () => {
    secondPage();
    const { user } = renderDom(Catalog);
    const more = await screen.findByRole('button', { name: msg('games.catalogShowMore') });
    more.focus();

    await user.keyboard('{Enter}');

    const notice = (await screen.findByText(msg('games.catalogMoreFailed'))).closest('.notice') as HTMLElement;
    expect(more.isConnected).toBe(false);
    await vi.waitFor(() => expect(document.activeElement).toBe(within(notice).getByRole('button', { name: msg('games.catalogRetry') })));
  });

  it('its notice retries that page, busy and focused, then focus goes to the first game it brought', async () => {
    catalogView.set('list');
    const state = secondPage();
    const { user } = renderDom(Catalog);
    const more = await screen.findByRole('button', { name: msg('games.catalogShowMore') });
    more.focus();
    await user.keyboard('{Enter}');
    const notice = (await screen.findByText(msg('games.catalogMoreFailed'))).closest('.notice') as HTMLElement;
    state.fails = false;

    await retryHolds(notice, user);

    state.answer.resolve({ ...page([{ id: 'c-hades', title: 'Hades' }], 2), page: 2 });
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
    expect(vi.mocked(queryCatalogGames).mock.calls.at(-1)?.[0]).toMatchObject({ page: 2 });
    await vi.waitFor(() => expect(document.activeElement?.closest('.list-entry')?.textContent).toContain('Hades'));
  });

  it('its notice whose Retry fails again stays, says it again and keeps the focus', async () => {
    secondPage();
    const { user } = renderDom(Catalog);
    (await screen.findByRole('button', { name: msg('games.catalogShowMore') })).focus();
    await user.keyboard('{Enter}');
    const notice = (await screen.findByText(msg('games.catalogMoreFailed'))).closest('.notice') as HTMLElement;
    const region = notice.querySelector('[role="alert"], [role="status"]') as HTMLElement;
    const before = region.firstElementChild;
    const retry = within(notice).getByRole('button', { name: msg('games.catalogRetry') });
    await vi.waitFor(() => expect(document.activeElement).toBe(retry));

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(retry.hasAttribute('aria-busy')).toBe(false));
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    await vi.waitFor(() => expect(region.firstElementChild).not.toBe(before));
    expect(region.textContent).toContain(msg('games.catalogMoreFailed'));
  });

  it('refused because the server is too old: says why, and offers no Retry that cannot help', async () => {
    const state = secondPage();
    state.fails = new Error('typhon:catalog.backend_outdated: sort not supported');
    const { user } = renderDom(Catalog);
    await user.click(await screen.findByRole('button', { name: msg('games.catalogShowMore') }));

    const text = await screen.findByText(msg('games.catalogBackendOutdated'));
    const notice = text.closest('.notice') as HTMLElement;
    expect(notice.getAttribute('data-tone')).toBe('danger');
    expect(within(notice).queryByRole('button')).toBeNull();
    expect(screen.queryByText(msg('games.catalogMoreFailed'))).toBeNull();
  });

  it('refused when pressed from the keyboard: focus lands on the notice that says why, not on the page', async () => {
    const state = secondPage();
    state.fails = new Error('typhon:catalog.backend_outdated: sort not supported');
    const { user } = renderDom(Catalog);
    const more = await screen.findByRole('button', { name: msg('games.catalogShowMore') });
    more.focus();

    await user.keyboard('{Enter}');

    const notice = (await screen.findByText(msg('games.catalogBackendOutdated'))).closest('.notice') as HTMLElement;
    await vi.waitFor(() => expect(document.activeElement).toBe(notice));
    expect(notice.getAttribute('tabindex')).toBe('-1');
  });
});

describe('Catalog: a game already installed', () => {
  afterEach(() => libraryGames.set([]));

  it('says so with the base status badge in its row', async () => {
    catalogView.set('list');
    libraryGames.set([
      { id: 'g-celeste', title: 'Celeste', canonicalGameId: 'c-celeste', installDir: 'C:\\Games\\c', executable: 'c.exe', sizeBytes: 0, uninstalled: false, tags: [] } as unknown as LibraryGame,
    ]);
    vi.mocked(queryCatalogGames).mockResolvedValue(page([{ id: 'c-celeste', title: 'Celeste' }]));
    renderDom(Catalog);

    const mark = await screen.findByText(msg('games.gameInstalledWord'));
    expect(mark.closest('.badge.success')).not.toBeNull();
  });
});

describe('Catalog: a row of the list view', () => {
  it('is named by its title once: the cover says nothing of its own', async () => {
    catalogView.set('list');
    vi.mocked(queryCatalogGames).mockResolvedValue(page([{ id: 'c-celeste', title: 'Celeste', releaseYear: 2018 }]));
    renderDom(Catalog);

    const name = await nameOf('Celeste');
    expect(name.startsWith('Celeste')).toBe(true);
    expect(times(name, 'Celeste')).toBe(1);
  });
});

describe("Catalog: a failed action on an installed game's card", () => {
  const celeste = {
    id: 'g-celeste', title: 'Celeste', canonicalGameId: 'c-celeste', installDir: 'C:\\Games\\c', executable: 'c.exe', sizeBytes: 0, uninstalled: false, tags: [],
  } as unknown as LibraryGame;
  const danger = () => get(toasts).filter((item) => item.kind === 'danger').map((item) => item.message);

  beforeEach(() => {
    libraryGames.set([celeste]);
    vi.mocked(queryCatalogGames).mockResolvedValue(page([{ id: 'c-celeste', title: 'Celeste' }]));
  });

  afterEach(() => {
    libraryGames.set([]);
    toasts.set([]);
    runningGames.set(new Set());
    vi.mocked(stopGame).mockReset();
    vi.mocked(playGame).mockReset();
    vi.mocked(setFavorite).mockReset();
  });

  it.each([
    ['ui.play', playGame],
    ['ui.stop', stopGame],
  ] as const)('%s waits for the first answer and allows a retry after a failure', async (label, call) => {
    if (label === 'ui.stop') runningGames.set(new Set([celeste.id]));
    const answer = Promise.withResolvers<void>();
    vi.mocked(call).mockReturnValueOnce(answer.promise).mockResolvedValue(undefined);
    const { user } = renderDom(Catalog);
    const button = await screen.findByRole('button', { name: msg(label) });

    await user.click(button);
    await user.keyboard('{Enter}');
    expect(call).toHaveBeenCalledTimes(1);
    expect(button.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(button);
    answer.reject(new Error('busy'));
    await vi.waitFor(() => expect(danger()).toHaveLength(1));
    expect(button.hasAttribute('aria-busy')).toBe(false);
    await user.click(button);
    expect(call).toHaveBeenCalledTimes(2);
  });

  it('Stop says which game could not be stopped and why', async () => {
    runningGames.set(new Set(['g-celeste']));
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('typhon:library.not_running: игра не запущена'));
    const { user } = renderDom(Catalog);

    await user.click(await screen.findByRole('button', { name: msg('ui.stop') }));

    await vi.waitFor(() =>
      expect(danger()).toEqual([
        msg('common.failedReason', { action: msg('games.errorStopFailedFor', { title: 'Celeste' }), reason: msg('library.not_running') }),
      ]),
    );
    runningGames.set(new Set());
  });

  // A launch can answer after the catalog was left: the toast names the game, then the code's reason.
  it('Play says which game could not be launched and why', async () => {
    vi.mocked(playGame).mockRejectedValueOnce(new Error('typhon:library.not_installed: игра не установлена'));
    const { user } = renderDom(Catalog);

    await user.click(await screen.findByRole('button', { name: msg('ui.play') }));

    await vi.waitFor(() =>
      expect(danger()).toEqual([
        msg('common.failedReason', { action: msg('games.errorPlayFailedFor', { title: 'Celeste' }), reason: msg('library.not_installed') }),
      ]),
    );
  });

  it('the heart says what failed, then the reason', async () => {
    vi.mocked(setFavorite).mockRejectedValueOnce(new Error('typhon:library.game_not_found: игра не найдена'));
    const { user } = renderDom(Catalog);

    await user.click(await screen.findByRole('button', { name: msg('games.actionFavoriteAdd') }));

    await vi.waitFor(() =>
      expect(danger()).toEqual([msg('common.failedReason', { action: msg('games.errorFavoriteFailed'), reason: msg('library.game_not_found') })]),
    );
  });
});
