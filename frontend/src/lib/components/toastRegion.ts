import { TOAST_MIN_WIDTH_REM, toastGap, toastSpot, type ToastEnd } from './toastSpot';

const ROOM = '--toast-room';

// Under a dialog the stack never lies over the dialog's panel: it keeps its corner, moves to the
// top, narrows into the gutter beside the panel, or asks the dialog on top to end above it
// (toastSpot.ts). What is asked of the dialog is `--toast-room` on its layer root, which Modal
// reads; a layer without a panel (the lightbox) is asked nothing.
export function watchToastRegion(
  region: HTMLElement | undefined,
  root: HTMLElement | null,
  setEnd: (end: ToastEnd) => void,
): (() => void) | undefined {
  const panel = root?.querySelector('[data-part="dialog"]');
  const stack = region?.firstElementChild;
  if (!region || !stack || !root || !panel) {
    setEnd('bottom');
    return;
  }

  // `fresh`: the panel is measured as it rests, so room it is making is taken back first. That lets
  // a scrolled dialog body jump, so it is done only when the dialog on top or the window changed;
  // otherwise a dialog that makes room keeps making it until the last toast is gone.
  const place = (fresh: boolean) => {
    // The stack is measured as wide as it likes to be.
    region.style.maxWidth = '';
    if (fresh) root.style.removeProperty(ROOM);
    const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
    const spot = toastSpot(panel.getBoundingClientRect(), region.getBoundingClientRect(), stack.getBoundingClientRect(), {
      minWidth: TOAST_MIN_WIDTH_REM * rem,
      gap: toastGap(stack.querySelector(':scope > [role="status"]'), rem),
      floor: root.getBoundingClientRect().bottom,
      reserved: root.style.getPropertyValue(ROOM) !== '',
    });
    setEnd(spot.at);
    if (spot.width !== null) region.style.maxWidth = `${spot.width}px`;
    if (spot.room > 0) root.style.setProperty(ROOM, `${spot.room}px`);
    else root.style.removeProperty(ROOM);
  };

  // Placing changes sizes that are observed (the stack narrows, the panel shortens). Done inside the
  // observer's own callback that would be a resize loop, so a change of size is answered in the
  // next frame, once for all that changed.
  let frame: number | undefined;
  let wholly = false;
  const later = (fresh: boolean) => {
    wholly ||= fresh;
    frame ??= requestAnimationFrame(() => {
      frame = undefined;
      const all = wholly;
      wholly = false;
      place(all);
    });
  };
  // The document element stands for the window: no listener on `window` is needed.
  const viewport = new ResizeObserver(() => later(true));
  viewport.observe(document.documentElement);
  const sizes = new ResizeObserver(() => later(false));
  for (const element of [region, stack, panel]) sizes.observe(element);
  // The panel enters smaller and lower than it rests: once its own animation is over (not one of
  // something inside it) it is measured afresh.
  const settled = (event: Event) => {
    if (event.target === panel) place(true);
  };
  panel.addEventListener('animationend', settled);
  place(true);

  return () => {
    if (frame !== undefined) cancelAnimationFrame(frame);
    viewport.disconnect();
    sizes.disconnect();
    panel.removeEventListener('animationend', settled);
    region.style.maxWidth = '';
    root.style.removeProperty(ROOM);
  };
}
