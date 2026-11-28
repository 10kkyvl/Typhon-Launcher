import type { Attachment } from 'svelte/attachments';
import { on } from 'svelte/events';

const PRESS_KEYS = new Set(['Enter', ' ']);

/**
 * For every Remove of the profile blocks, whose removal hands focus to the next block's or game's
 * Remove: a held Enter repeats its keydown and a focused button takes each repeat as a press, so one
 * held key would remove one after another. A repeated Enter or Space does nothing: its keydown is
 * cancelled, and a click made of a key (detail 0) is refused until the key is let go or pressed
 * again. A pointer click is untouched.
 */
export const pressOnce: Attachment<HTMLElement> = (node) => {
  let repeating = false;
  const letGo = () => {
    repeating = false;
  };
  const offs = [
    on(
      node,
      'keydown',
      (event) => {
        if (!PRESS_KEYS.has(event.key)) return;
        repeating = event.repeat;
        if (event.repeat) event.preventDefault();
      },
      { capture: true },
    ),
    on(node, 'keyup', letGo, { capture: true }),
    on(node, 'blur', letGo),
    on(
      node,
      'click',
      (event) => {
        if (!repeating || event.detail !== 0) return;
        event.preventDefault();
        event.stopImmediatePropagation();
      },
      { capture: true },
    ),
  ];
  return () => {
    for (const off of offs) off();
  };
};
