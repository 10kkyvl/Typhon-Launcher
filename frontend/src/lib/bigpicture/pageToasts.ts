import type { ToastEnd } from '../components/toastSpot';

// In the shell a tall, actionable notice can cover the D-pad selection. Keep the
// usual corner if it fits. For a card spanning both corners, clear as much of
// the card as possible. Shared dialogs have their own positioning rules.
export function watchPageToasts(shell: HTMLElement, region: HTMLElement | undefined, setEnd: (end: ToastEnd) => void) {
  setEnd('bottom');
  const stack = region?.firstElementChild;
  if (!region || !stack || !shell || typeof ResizeObserver === 'undefined') return;
  const place = () => {
    if (!stack.querySelector('[data-part="toast"]')) {
      setEnd('bottom');
      return;
    }
    const active = document.activeElement;
    if (!active || !shell.contains(active)) return;
    const focus = active.getBoundingClientRect();
    const notices = stack.getBoundingClientRect();
    const lane = region.getBoundingClientRect();
    const overlap = (top: number) => Math.max(0, Math.min(focus.bottom, top + notices.height) - Math.max(focus.top, top));
    const across = focus.right > notices.left && focus.left < notices.right;
    setEnd(across && overlap(lane.top) < overlap(lane.bottom - notices.height) ? 'top' : 'bottom');
  };

  // Leave the whole navigation strip clickable when the stack moves up.
  const header = shell.querySelector(':scope > .stage > header');
  const measure = () => {
    if (header) region.style.top = String(header.getBoundingClientRect().bottom) + 'px';
    place();
  };
  const observer = new ResizeObserver(measure);
  if (header) observer.observe(header);
  observer.observe(region);
  observer.observe(stack);
  shell.addEventListener('focusin', place);
  shell.addEventListener('scroll', place, true);
  measure();
  return () => {
    observer.disconnect();
    region.style.removeProperty('top');
    shell.removeEventListener('focusin', place);
    shell.removeEventListener('scroll', place, true);
  };
}
