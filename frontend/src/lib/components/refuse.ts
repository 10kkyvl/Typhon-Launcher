import type { Attachment } from 'svelte/attachments';
import { on } from 'svelte/events';

// Only the keys that press a button are held back. Focus stays on a refused or busy button, so every
// other key (Tab, Escape, the arrows, the window's shortcuts) must pass.
const ACTIVATION_KEYS = new Set(['Enter', ' ']);
// A menu button also opens on these (WAI-ARIA menu button).
const POPUP_KEYS = new Set(['ArrowDown', 'ArrowUp']);
const CLICK_ONLY = ['click'];
const ACTIVATIONS = ['click', 'pointerdown', 'pointerup', 'mousedown', 'mouseup', 'keydown', 'keyup'];

const heldKeys = new WeakMap<HTMLButtonElement, () => void>();

/**
 * While `blocked()` holds, the button ignores every activation: a press, Enter, Space, a form submit,
 * and on a menu button the arrows that open its menu. Capture on the button itself runs before any
 * handler on it or above it (Svelte's delegated ones included), so nothing spread onto it sees a
 * blocked activation; a capture or touch handler a caller adds is not covered. Every other key passes.
 */
export function refuseWhile(blocked: () => boolean): Attachment<HTMLButtonElement> {
  return (node) => {
    // A second click can arrive before Svelte flushes the busy state. Keep the capture
    // listener for it and add the pointer and keyboard guards only while blocked.
    const types = blocked() ? ACTIVATIONS : CLICK_ONLY;
    const stop = (event: Event) => {
      if (!blocked()) return;
      if (event instanceof KeyboardEvent && !ACTIVATION_KEYS.has(event.key)) {
        if (!POPUP_KEYS.has(event.key) || !node.hasAttribute('aria-haspopup')) return;
      }
      // A busy guard can run before the temporary keyup listener and stop it.
      if (event.type === 'keyup') heldKeys.get(node)?.();
      if (event.type !== 'pointerdown' && event.type !== 'mousedown') event.preventDefault();
      event.stopImmediatePropagation();
    };
    for (const type of types) node.addEventListener(type, stop, true);
    return () => {
      for (const type of types) node.removeEventListener(type, stop, true);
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
  // Most buttons never see a held key. Only the one receiving repeats needs the other listeners.
  const letGo = () => heldKeys.get(node)?.();
  const off = on(node, 'keydown', (event) => {
    if (!ACTIVATION_KEYS.has(event.key)) return;
    if (!event.repeat) return letGo();
    event.preventDefault();
    if (heldKeys.has(node)) return;
    const up = on(node, 'keyup', letGo, { capture: true });
    const blur = on(node, 'blur', letGo);
    const click = on(node, 'click', (press) => {
      if (press.detail !== 0) return;
      press.preventDefault();
      press.stopImmediatePropagation();
    }, { capture: true });
    heldKeys.set(node, () => {
      heldKeys.delete(node);
      up();
      blur();
      click();
    });
  }, { capture: true });
  return () => {
    off();
    letGo();
  };
};
