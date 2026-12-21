import { cycleFocus, dismissTopLayer, enterLayer, topActiveLayer, topModalLayer, withinLayer } from '../layers';
import { moveOptionAction } from '../components/optionList';
import { focusableIn } from '../layers/focus';
import type { BigPictureCommand } from './input';

// The layer the commands act on: the top dialog (with the menus it owns), else the top layer that is
// not a hint, when it has something to focus. A hint has nothing to answer: over the shell the shell
// keeps its commands, over a menu the menu does.
function commandRoot(): HTMLElement | null {
  const dialog = topModalLayer();
  if (dialog) return dialog;
  const top = topActiveLayer();
  return top && focusableIn(top).length > 0 ? top : null;
}

/** A layer takes Big Picture's input: the shell's commands, its Tab trap and its focus recovery stand aside. */
export function layerTakesInput(): boolean {
  return commandRoot() !== null;
}

/**
 * While a shared dialog (an emulator or BIOS prompt, a confirmation) is open over Big Picture, the
 * shell's commands act on it instead of on the inert shell behind: back closes the top layer as Escape
 * would, confirm presses the focused control, the directions move between the dialog's controls; the
 * shoulder buttons page a long dialog. False when no such layer is open and the shell handles the
 * command itself.
 */
export function layerCommand(command: BigPictureCommand): boolean {
  const root = commandRoot();
  if (!root) return false;
  if (command === 'left' || command === 'right') {
    const active = document.activeElement;
    if (active instanceof HTMLElement && withinLayer(root, active) && moveOptionAction(active, command === 'left' ? 'ArrowLeft' : 'ArrowRight')) return true;
  }
  switch (command) {
    case 'back':
      dismissTopLayer();
      break;
    case 'confirm': {
      const active = document.activeElement;
      if (active instanceof HTMLElement && active !== root && withinLayer(root, active)) active.click();
      else enterLayer(root);
      break;
    }
    case 'up':
    case 'left':
    case 'down':
    case 'right': {
      cycleFocus(root, command === 'up' || command === 'left');
      // Layer focus normally avoids moving the window. A dialog body can scroll independently.
      const active = document.activeElement;
      if (active?.closest('[data-dialog-body]') && root.contains(active)) {
        active.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
      }
      break;
    }
    case 'previous':
    case 'next': {
      const body = root.querySelector<HTMLElement>('[data-dialog-body]');
      // Paging from a fixed button must never scroll a focused choice out of view.
      if (body && !body.contains(document.activeElement) && body.scrollHeight > body.clientHeight && topActiveLayer() === root) {
        body.scrollTop += body.clientHeight * (command === 'next' ? 0.8 : -0.8);
      }
      break;
    }
  }
  return true;
}
