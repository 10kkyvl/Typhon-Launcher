import { focusQuietly } from '../layers/focus';
import { nextIndex } from '../utils/roving';

/** One row of an OptionList. */
export interface OptionItem {
  id: string;
  /** The row's name; the first line of a row drawn by the list. */
  title: string;
  /** A second line under the title (the folder of an executable, a warning). */
  note?: string;
  /** A short fact at the row's end (a size, a year, a score). */
  fact?: string;
  /** Why the row cannot be chosen now: shown on the row and read as its description. */
  disabledReason?: string;
  /** Holds just this row while its operation is in flight. */
  busy?: boolean;
  /** For an action in a toolbar: its description and visual emphasis. */
  describedby?: string;
  primary?: boolean;
}

/** Arrow keys and D-pad move within a horizontal action list without applying a choice. */
export function moveOptionAction(active: Element | null, key: string): boolean {
  const group = active?.closest('[data-option-actions]');
  if (!group || !(active instanceof HTMLElement)) return false;
  const items = [...group.querySelectorAll<HTMLButtonElement>('[data-option-action]')];
  const next = nextIndex(items.findIndex((item) => item === active), items.length, key, {
    orientation: 'horizontal',
    isDisabled: (index) => items[index].getAttribute('aria-disabled') === 'true',
  });
  if (next === null) return false;
  focusQuietly(items[next]);
  return true;
}
