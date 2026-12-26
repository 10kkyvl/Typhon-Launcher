// Keep titles and hit targets in the roving list. The expensive artwork and
// extra controls are needed only near the scroller or by the current item.
const LARGE_LIST = 64;
const FIRST_PAINT = 24;

export function deferredRows(
  element: () => HTMLElement | undefined,
  ids: () => string,
  count: () => number,
) {
  const enabled = $derived(typeof IntersectionObserver !== 'undefined' && count() > LARGE_LIST);
  const nearby = $state<boolean[]>([]);

  $effect(() => {
    const list = element();
    if (!list || !enabled) return;
    void ids();
    const positions = new Map([...list.children].map((item, index) => [item, index]));
    nearby.length = positions.size;
    const observer = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        const at = positions.get(entry.target);
        if (at !== undefined) nearby[at] = entry.isIntersecting;
      }
    }, { root: list.closest('main'), rootMargin: '720px 0px' });
    for (const item of positions.keys()) observer.observe(item);
    return () => {
      positions.clear();
      observer.disconnect();
    };
  });

  // Roving focus falls back to the first item until a game has been
  // chosen, including when Shift+Tab enters the list from below.
  return (index: number) => index > 0 && enabled && !(nearby[index] ?? index < FIRST_PAINT);
}
