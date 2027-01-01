<script lang="ts">
  import { flushSync, untrack, type Snippet } from 'svelte';
  import { on } from 'svelte/events';
  import type { LibraryGame } from '../../services/library';
  import { requestArt } from '../../stores/metadata';
  import { registerRail } from '../navigation';

  let { games, rail = false, children }: {
    games: LibraryGame[];
    rail?: boolean;
    children: Snippet<[LibraryGame, number, number | undefined]>;
  } = $props();

  let track: HTMLDivElement;
  const windowed = $derived(games.length > 64);
  let columns = $state(1);
  let rowHeight = $state(0);
  let start = $state(0);
  let end = $state(24);
  let focused = $state('');
  let across = $state(-1);
  const anchor = $derived(focused ? games.findIndex((game) => game.id === focused) : -1);

  // Empty CSS tracks keep their size. The boundary cards let the toolbar,
  // shelf shortcuts and Tab enter from either end. Retain the last focus key
  // and its neighbours even when the player scrolls away with the mouse.
  const indices = $derived.by(() => {
    if (!windowed) return games.map((_, i) => i);
    const last = Math.floor((games.length - 1) / columns);
    const rows = new Set([0, last]);
    for (let row = start; row <= Math.min(end, last); row++) rows.add(row);
    for (const index of [anchor, across]) {
      if (index < 0) continue;
      const row = Math.floor(index / columns);
      rows.add(row - 1).add(row).add(row + 1);
    }
    const result: number[] = [];
    for (const row of [...rows].sort((a, b) => a - b)) {
      if (row < 0 || row > last) continue;
      for (let i = row * columns; i < Math.min(games.length, (row + 1) * columns); i++) result.push(i);
    }
    return result;
  });

  $effect(() => {
    const ids = indices.map((i) => games[i].canonicalGameId ?? '');
    untrack(() => requestArt(ids));
  });

  $effect(() => {
    if (!windowed) return;
    const node = track;
    const viewport = rail ? node : node.closest<HTMLElement>('[data-bp-page]') ?? node.parentElement;
    void games[0]?.id;
    const first = node.firstElementChild;
    if (!viewport || !first) return;
    let stride = 0;
    function scroll() {
      if (!viewport || !stride) return;
      const offset = rail ? node.scrollLeft : viewport.getBoundingClientRect().top - node.getBoundingClientRect().top;
      const size = rail ? viewport.clientWidth : viewport.clientHeight;
      start = Math.max(0, Math.floor(offset / stride) - 2);
      end = Math.ceil((offset + size) / stride) + 2;
    }
    function measure() {
      if (!first || !node.clientWidth) return;
      const style = getComputedStyle(node);
      const box = first.getBoundingClientRect();
      if (rail) {
        stride = box.width + parseFloat(style.columnGap);
      } else {
        // During a shrink the old rows can still add implicit columns.
        columns = style.gridTemplateColumns.split(' ').filter((width) => width !== '0px').length;
        rowHeight = box.height;
        stride = box.height + parseFloat(style.rowGap);
      }
      scroll();
    }
    untrack(measure);
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(first);
    observer.observe(viewport);
    const stop = on(viewport, 'scroll', scroll, { passive: true });
    // A vertical move can originate well outside the viewport mid-scroll.
    const unregister = rail ? registerRail(node, (x) => {
      if (!stride) return;
      const box = first.getBoundingClientRect();
      const index = Math.floor((x - box.left - box.width / 2) / stride);
      if (index < 0 || index >= games.length - 1 || (index >= start && index < end)) return;
      flushSync(() => { across = index; });
    }) : undefined;
    return () => { observer.disconnect(); stop(); unregister?.(); };
  });

  function remember(event: FocusEvent) {
    const button = event.target;
    if (!(button instanceof HTMLElement) || button.parentElement !== track) return;
    focused = games[Number(button.dataset.bpIndex)]?.id ?? '';
  }
</script>

<div
  class={rail ? 'rail' : 'library-grid'}
  data-bp-track={rail ? 'rail' : 'grid'}
  class:windowed
  style:grid-auto-rows={!rail && windowed && rowHeight ? `minmax(${rowHeight}px, auto)` : undefined}
  bind:this={track}
  onfocusin={remember}
>
  {#each indices as index (games[index].id)}
    {@render children(games[index], index, windowed && (rail || rowHeight) ? Math.floor(index / columns) + 1 : undefined)}
  {/each}
</div>

<style>
  .library-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(clamp(140px, 13vw, 230px), 1fr)); gap: 32px 24px; }
  .library-grid.windowed { grid-template-rows: auto; grid-auto-columns: 0; }
  .rail { display: grid; grid-auto-flow: column; grid-auto-columns: clamp(138px, 13vw, 290px); gap: clamp(18px, 1.7vw, 34px); overflow-x: auto; padding: 17px 4vw 18px; scroll-padding-inline: 4vw; scrollbar-width: none; scroll-behavior: smooth; }
  .rail::-webkit-scrollbar { display: none; }
  @media (max-height: 760px) { .rail { grid-auto-columns: clamp(122px, 12vw, 200px); } }
  @media (prefers-reduced-motion: reduce) { .rail { scroll-behavior: auto; } }
</style>
