import { focusableIn } from '../../layers/focus';
import { focusHandOff } from '../../utils/focusHandOff';
import { rowFocus, type RowPlace } from '../../utils/rowFocus';

/**
 * The profile blocks' rules for focus when a row leaves while focus is in it, or moves under it (a
 * reordered row is taken out of the page and put back, and Chromium drops the focus it held): the
 * shared row rule, the same control of the row now in its place, else of the row above.
 */

/** The attribute every row's controls carry with their kind. */
export const CONTROL_ATTR = 'data-row-control';

/** The attribute of each game of a collection's list in the block settings, with its catalog id. */
export const GAME_ATTR = 'data-collection-game';
/** The attribute of the place a game is added from, under the list. */
export const ADD_GAME_ATTR = 'data-collection-add';

function controlIn(row: HTMLElement, kind: string | null): HTMLElement | null {
  const marked = Array.from(row.querySelectorAll<HTMLElement>(`[${CONTROL_ATTR}]`));
  return marked.find((el) => el.getAttribute(CONTROL_ATTR) === kind) ?? row.querySelector<HTMLElement>('button, input');
}

/** The attribute of the words that stand where the place a game is added from stood, while the list is full. */
export const FULL_ATTR = 'data-collection-full';

/** A place no row of the list stood at: the rule answers its fallback for it. */
const NO_ROW: RowPlace = { id: '', scope: null, order: [], control: null };

const addGame = () => document.querySelector<HTMLElement>(`[${ADD_GAME_ATTR}] input`);

/** With no game left in the list, the search for a game to add. */
const games = rowFocus({
  rowAttr: GAME_ATTR,
  controlAttr: CONTROL_ATTR,
  controlIn,
  fallback: addGame,
});

/**
 * The games' rule, and for the words that say the list is full the same hand-off: a removal (a pointer
 * press in the macOS view moves no focus) takes them away under the focus they hold and brings the
 * search for a game back in their place, which takes the focus.
 */
export const gameRows = {
  ...games,
  catchLeaving(): void {
    if (!document.activeElement?.hasAttribute(FULL_ATTR)) {
      games.catchLeaving();
      return;
    }
    const handOff = focusHandOff();
    void handOff(() => games.returnTo(NO_ROW));
  },
};

/** The attribute of each block's cell in the grid, with the block's id. */
export const BLOCK_ATTR = 'data-block';
/** The attribute of the grid itself. */
export const GRID_ATTR = 'data-block-grid';

/** The first control after the grid: the editor's "add block". */
function afterGrid(): HTMLElement | null {
  const grid = document.querySelector(`[${GRID_ATTR}]`);
  if (!grid) return null;
  return focusableIn(document.body).find((el) => !grid.contains(el) && (grid.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0) ?? null;
}

/** With no block left, the control after the grid. */
export const blockRows = rowFocus({
  rowAttr: BLOCK_ATTR,
  controlAttr: CONTROL_ATTR,
  controlIn,
  fallback: afterGrid,
});

/** Where the block `id` stands in the grid now, for a control outside it that removes the block. */
export function blockPlace(id: string, control: string): RowPlace {
  const order = Array.from(document.querySelectorAll(`[${BLOCK_ATTR}]`), (el) => el.getAttribute(BLOCK_ATTR) ?? '');
  return { id, scope: null, order, control };
}
