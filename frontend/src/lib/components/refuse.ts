import type { Attachment } from 'svelte/attachments';
import { on } from 'svelte/events';

// Only the keys that press a button are held back. Focus stays on a refused or busy button, so every
// other key (Tab, Escape, the arrows, the window's shortcuts) must pass.
const ACTIVATION_KEYS = new Set(['Enter', ' ']);
// A menu button also opens on these (WAI-ARIA menu button).
const POPUP_KEYS = new Set(['ArrowDown', 'ArrowUp']);
const ACTIVATIONS = ['click', 'pointerdown', 'pointerup', 'mousedown', 'mouseup', 'keydown', 'keyup'];

/**
 * While `blocked()` holds, the button ignores every activation: a press, Enter, Space, a form submit,
 * and on a menu button the arrows that open its menu. Capture on the button itself runs before any
 * handler on it or above it (Svelte's delegated ones included), so nothing spread onto it sees a
 * blocked activation; a capture or touch handler a caller adds is not covered. Every other key passes.
 */
export function refuseWhile(blocked: () => boolean): Attachment<HTMLButtonElement> {
  return (node) => {
    const stop = (event: Event) => {
      if (!blocked()) return;
      if (event instanceof KeyboardEvent && !ACTIVATION_KEYS.has(event.key)) {
        if (!POPUP_KEYS.has(event.key) || !node.hasAttribute('aria-haspopup')) return;
      }
      if (event.type !== 'pointerdown' && event.type !== 'mousedown') event.preventDefault();
      event.stopImmediatePropagation();
    };
    for (const type of ACTIVATIONS) node.addEventListener(type, stop, true);
    return () => {
      for (const type of ACTIVATIONS) node.removeEventListener(type, stop, true);
    };
  };
}

/**
 * For a button whose press hands focus to a neighbour of its own kind (a Remove that passes focus to
 * the next Remove): a held Enter repeats its keydown and a focused button takes each repeat as a press,
 * so one held key would run down the row. A repeated Enter or Space does nothing: its keydown is
 * cancelled, and a click made of a key (detail 0) is refused until the key is let go, pressed again or
 * focus leaves. A pointer click is untouched.
 */
export const refuseRepeat: Attachment<HTMLButtonElement> = (node) => {
  let repeating = false;
  const letGo = () => {
    repeating = false;
  };
  const offs = [
    on(
      node,
      'keydown',
      (event) => {
        if (!ACTIVATION_KEYS.has(event.key)) return;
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
