import { rowFocus, type RowPlace } from '../utils/rowFocus';

/**
 * Where Big Picture focus goes when an action takes the focused item of a list away (a request
 * accepted, a download cancelled or moved): the same control of the item now in its place, else of
 * the item above, else nothing, and the shell falls back to the page's default. A page marks a list
 * with `data-bp-list="<name>"` and each item in it with `data-bp-item="<id>"`, where `<id>` is the text
 * the item's controls carry in their `data-bp-focus` keys as a whole part between `:` or `-`
 * (`social-accept-<id>`, `queue:<id>:cancel`): the key with the id taken out names the kind of
 * control, so the neighbour's control of the same kind is found.
 */
export type ItemPlace = RowPlace;

const ITEM = 'data-bp-item';
const LIST = 'data-bp-list';
const GAP = '\u0000';

const SEPARATOR = /^[:-]?$/;

// The key with the item's id taken out where it stands as a whole part (`queue:c:cancel` → `queue:␀:cancel`,
// not the `c` of `cancel`).
function kindOf(key: string, item: string): string {
  if (!item) return key;
  for (let at = key.indexOf(item); at >= 0; at = key.indexOf(item, at + 1)) {
    if (SEPARATOR.test(key.slice(at - 1, at)) && SEPARATOR.test(key.slice(at + item.length, at + item.length + 1))) {
      return key.slice(0, at) + GAP + key.slice(at + item.length);
    }
  }
  return key;
}

/**
 * `root` is the part of the screen focus is in (the active page or a dialog); `candidates` lists the
 * controls of an item, the item itself when it is one, that can take focus now or once enabled again.
 */
export function createItemFocus(root: () => ParentNode | undefined, candidates: (row: HTMLElement) => HTMLElement[]) {
  const rule = rowFocus({
    rowAttr: ITEM,
    controlAttr: 'data-bp-focus',
    scopeOf: (row) => row.closest(`[${LIST}]`)?.getAttribute(LIST) ?? null,
    scopeBy: (scope) => [...(root()?.querySelectorAll(`[${LIST}]`) ?? [])].find((list) => list.getAttribute(LIST) === scope) ?? null,
    controlIn(row, kind) {
      const item = row.getAttribute(ITEM) ?? '';
      const own = candidates(row);
      const same = kind === null ? undefined : own.find((node) => kindOf(node.dataset.bpFocus ?? '', item) === kind);
      return same ?? own.find((node) => !(node instanceof HTMLButtonElement && node.disabled)) ?? null;
    },
    fallback: () => null,
  });
  return {
    /** The item `element` is a control of, read before the list changes; null outside a list. */
    placeOf(element: Element | null): ItemPlace | null {
      const place = rule.placeOf(element);
      return place && { ...place, control: place.control === null ? null : kindOf(place.control, place.id) };
    },
    /** The control focus goes to for an item that stood at `place`; it may still be disabled. */
    target: (place: ItemPlace): HTMLElement | null => rule.leaveTarget(place),
  };
}
