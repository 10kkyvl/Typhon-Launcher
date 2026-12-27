// Focus can be revealed before a game's metadata arrives, or in the previous
// window size. Watch just the focused control and its boxes up to the scroller.
// Scrolling by hand gives up tracking until the next focus change.
export function watchPageFocus(shell: HTMLElement): () => void {
  if (typeof ResizeObserver === 'undefined') return () => {};
  let control: HTMLElement | null = null;
  const observer = new ResizeObserver(() => {
    if (!control || document.activeElement !== control || control.closest('[hidden], [inert]')) return;
    const slot = control.closest('[data-bp-page]');
    if (!slot) return;
    const view = slot.getBoundingClientRect();
    const box = control.getBoundingClientRect();
    if (box.top >= view.top && box.bottom <= view.bottom && box.left >= view.left && box.right <= view.right) return;
    const reduced = document.documentElement.classList.contains('no-anim');
    control.scrollIntoView?.({ block: 'nearest', inline: 'nearest', behavior: reduced ? 'instant' : 'auto' });
  });
  const reset = () => {
    observer.disconnect();
    control = null;
  };
  const follow = (event: FocusEvent) => {
    reset();
    const target = event.target;
    if (!(target instanceof HTMLElement) || !target.dataset.bpFocus) return;
    const slot = target.closest('[data-bp-page]');
    if (!slot) return;
    control = target;
    for (let box: HTMLElement | null = target; box; box = box.parentElement) {
      observer.observe(box);
      if (box === slot) break;
    }
  };
  shell.addEventListener('focusin', follow);
  shell.addEventListener('focusout', reset);
  shell.addEventListener('wheel', reset, { passive: true });
  shell.addEventListener('touchmove', reset, { passive: true });
  return () => {
    reset();
    shell.removeEventListener('focusin', follow);
    shell.removeEventListener('focusout', reset);
    shell.removeEventListener('wheel', reset);
    shell.removeEventListener('touchmove', reset);
  };
}
