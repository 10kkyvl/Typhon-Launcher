/**
 * The limits of the texts a player types into a block (a title, a caption, a text), counted as the
 * server counts them (typhon-backend internal/user: runes after NFC). The browser's own `maxlength`
 * counts UTF-16 units: an emoji is two there, a letter with a combining accent is two here before
 * NFC and one after, so it is not used.
 */

/** Characters as the server counts a profile text: code points of its NFC form. */
export function characters(value: string): number {
  return [...value.normalize('NFC')].length;
}

const isHigh = (unit: number) => unit >= 0xd800 && unit <= 0xdbff;
const isLow = (unit: number) => unit >= 0xdc00 && unit <= 0xdfff;

/** A text held to its limit, and where what was kept of the new part ends in it: null when nothing was cut. */
export interface Fitted {
  text: string;
  end: number | null;
}

/**
 * `next`, the field's text after a key or a paste over `previous`, held to `max` characters: what
 * came in is cut from its end until the whole fits, and the text around it stays. A text already past
 * the limit takes nothing new and gives up nothing a deletion did not take.
 */
export function fitText(previous: string, next: string, max: number): string {
  return fitAt(previous, next, max).text;
}

/**
 * `fitText`, with the place the caret belongs after the cut: past what was kept of the new part.
 *
 * `caret`, the field's caret after the input, is where the new part ends: the common tail is taken
 * first and never reaches before it, so a key or a paste whose letters repeat the text after the caret
 * is found where it went in. Without it the longest common head is taken first.
 */
export function fitAt(previous: string, next: string, max: number, caret?: number | null): Fitted {
  if (characters(next) <= max) return { text: next, end: null };
  const shorter = Math.min(previous.length, next.length);
  // The common parts end and start on whole code points: an emoji is not split in its halves.
  let head = 0;
  let tail = 0;
  const headUpTo = (limit: number) => {
    while (head < limit && previous.charCodeAt(head) === next.charCodeAt(head)) head++;
    if (head > 0 && isHigh(next.charCodeAt(head - 1))) head--;
  };
  const tailUpTo = (limit: number) => {
    while (tail < limit && previous.charCodeAt(previous.length - 1 - tail) === next.charCodeAt(next.length - 1 - tail)) tail++;
    if (tail > 0 && isLow(next.charCodeAt(next.length - tail))) tail--;
  };
  if (caret === undefined || caret === null) {
    headUpTo(shorter);
    tailUpTo(shorter - head);
  } else {
    tailUpTo(Math.min(shorter, Math.max(0, next.length - caret)));
    headUpTo(shorter - tail);
  }
  const before = next.slice(0, head);
  const after = next.slice(next.length - tail);
  const added = [...next.slice(head, next.length - tail)];
  const kept = (count: number) => before + added.slice(0, count).join('') + after;
  let low = 0;
  let high = added.length;
  while (low < high) {
    const mid = Math.ceil((low + high) / 2);
    if (characters(kept(mid)) <= max) low = mid;
    else high = mid - 1;
  }
  return { text: kept(low), end: before.length + added.slice(0, low).join('').length };
}
