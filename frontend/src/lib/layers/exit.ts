import { documentMotion, tokenMs } from '../motion/motion';

// Fade only the retired DOM. Keeping a Svelte outro alive would delay attachment cleanup,
// including focus return, and let a quick reopen resume a layer already dismissed by Escape.
export function fadeLayer(node: HTMLElement): void {
  if (typeof node.animate !== 'function' || !documentMotion() || document.hidden) return;
  const duration = tokenMs('--dur-fast', 150);
  if (duration <= 0) return;

  node.inert = true;
  node.setAttribute('aria-hidden', 'true');
  node.setAttribute('data-layer-exit', '');
  // A new instance may already be using the same label, field or form ids.
  node.removeAttribute('id');
  for (const el of node.querySelectorAll('[id], [autofocus], [name], [form]')) {
    el.removeAttribute('id');
    el.removeAttribute('autofocus');
    el.removeAttribute('name');
    el.removeAttribute('form');
  }
  for (const field of node.querySelectorAll<HTMLInputElement>('input[type=password]')) field.value = '';
  document.body.append(node);
  const remove = () => node.remove();
  node.animate([{ opacity: 1 }, { opacity: 0 }], { duration, fill: 'forwards' }).finished.then(remove, remove);
}
