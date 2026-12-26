import { on } from 'svelte/events';
import { anchorTo, scrolledUnder, type Placement } from '../utils/position';
import type { HoverIntent } from './hoverIntent';

/**
 * The DOM side of a hint (Tooltip, the hover card of a friend row): which events of its control feed
 * the hover intent, and what the shown hint does until it goes. The timing rules are hoverIntent.ts.
 */

export interface HintSource {
  intent: HoverIntent;
  /** The control the hint belongs to; read on every event, since the page may create it again. */
  control: () => HTMLElement | null;
}

/**
 * A hint shows for a control on the page that is not disabled and has no popup of its own open: over
 * its own menu or panel the hint only covers what the user asked for.
 */
export function usable(control: HTMLElement | null): boolean {
  return control !== null && control.isConnected && !control.matches(':disabled') && control.getAttribute('aria-expanded') !== 'true';
}

/**
 * Feeds `intent` from the control's events as they reach `node` (the control, or an element around
 * it): the pointer resting on it (touch aside), keyboard focus (`:focus-visible`), blur, and a press,
 * which hides the hint until the pointer and focus have left. A popup that closes gives focus back
 * while its control still says it is expanded, so keyboard focus is read again once it no longer does.
 * Returns a cleanup function.
 */
export function hintTrigger(node: HTMLElement, { intent, control }: HintSource, first?: PointerEvent | FocusEvent): () => void {
  const inControl = (target: EventTarget | null): boolean => target instanceof Node && Boolean(control()?.contains(target));

  const onPointerover = (event: PointerEvent) => {
    if (event.pointerType === 'touch' || !inControl(event.target) || !usable(control())) return;
    intent.hover();
  };
  const onPointerout = (event: PointerEvent) => {
    if (!inControl(event.target) || inControl(event.relatedTarget)) return;
    intent.unhover();
  };
  const onFocusin = (event: FocusEvent) => {
    const target = event.target;
    if (target instanceof HTMLElement && inControl(target) && target.matches(':focus-visible') && usable(control())) intent.focus();
  };
  const onFocusout = (event: FocusEvent) => {
    if (inControl(event.relatedTarget)) return;
    intent.blur();
  };
  const onPointerdown = (event: PointerEvent) => {
    if (inControl(event.target)) intent.escape();
  };

  const collapsed = new MutationObserver((records) => {
    const target = control();
    if (!target || !records.some((record) => record.target === target && record.oldValue === 'true')) return;
    if (usable(target) && target.matches(':focus-visible')) intent.focus();
  });
  collapsed.observe(node, { subtree: true, attributes: true, attributeFilter: ['aria-expanded'], attributeOldValue: true });

  // `on`, not addEventListener: a browser tells a focused control it lost focus while the page update
  // that removes it is still running, and a plain listener changing state there is an error in Svelte.
  const off = [
    on(node, 'pointerover', onPointerover),
    on(node, 'pointerout', onPointerout),
    on(node, 'focusin', onFocusin),
    on(node, 'focusout', onFocusout),
    on(node, 'pointerdown', onPointerdown),
  ];
  // A lazy host installed these listeners during the event's bubbling phase.
  // The first event has already passed the host, so feed it once here.
  if (first?.type === 'pointerover') onPointerover(first as PointerEvent);
  if (first?.type === 'pointerdown') onPointerdown(first as PointerEvent);
  if (first?.type === 'focusin') onFocusin(first);
  return () => {
    collapsed.disconnect();
    for (const stop of off) stop();
  };
}

export interface HintBubbleOptions extends HintSource {
  placement: Placement;
  /** Used when the hint fits on neither side of `placement`'s axis. */
  fallback?: Placement;
  offset?: number;
  /** Where the control lives: the control removed from it, turning disabled or opening its popup hides the hint. */
  watch: HTMLElement | null;
}

/**
 * While a hint is shown (`node`, a layer on the stack): it stays next to the control (anchorTo), stays
 * while the pointer is over it, keeps focus on the control when pressed, and goes away on a scroll of
 * the page under the control, the window losing focus, the control scrolled out of sight, removed,
 * disabled or opening its own popup. Returns a cleanup function.
 */
export function hintBubble(node: HTMLElement, options: HintBubbleOptions): () => void {
  const { intent, control, watch } = options;
  const stopAnchor = anchorTo(node, () => control(), {
    placement: options.placement,
    fallback: options.fallback,
    offset: options.offset ?? 6,
    onhide: () => intent.dismiss(),
  });
  const enter = () => intent.hover();
  const leave = () => intent.unhover();
  // A press on the hint must not take focus off the control it describes.
  const keepFocus = (event: MouseEvent) => event.preventDefault();
  const onScroll = (event: Event) => {
    if (scrolledUnder(event.target, control())) intent.dismiss();
  };
  const onBlur = () => intent.dismiss();
  const watcher = new MutationObserver(() => {
    if (!usable(control())) intent.dismiss();
  });
  if (watch) watcher.observe(watch, { subtree: true, childList: true, attributes: true, attributeFilter: ['disabled', 'aria-expanded'] });
  const off = [
    on(node, 'pointerenter', enter),
    on(node, 'pointerleave', leave),
    on(node, 'mousedown', keepFocus),
    on(window, 'scroll', onScroll, { capture: true }),
    on(window, 'blur', onBlur),
  ];
  return () => {
    stopAnchor();
    watcher.disconnect();
    for (const stop of off) stop();
  };
}
