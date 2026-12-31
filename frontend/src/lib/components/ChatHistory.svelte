<script lang="ts">
  import { flushSync, untrack, type Snippet } from 'svelte';
  import type { Message } from '../services/messaging';
  import { editingMessageId } from '../stores/messaging';

  let { messages, viewport, children }: {
    messages: Message[];
    viewport: HTMLElement | undefined;
    children: Snippet<[Message]>;
  } = $props();

  const overscan = 10;
  const estimate = 84;
  const virtual = $derived(messages.length > 48);
  let space = $state<HTMLElement>();
  let visibleHeight = $state(720);
  let top = $state(Infinity);
  let pendingEnd: number | undefined;
  let focused = $state<string>();
  const heights = new Map<string, number>();
  let generation = $state(0);

  const offsets = $derived.by(() => {
    void generation;
    const values = new Float64Array(virtual ? messages.length + 1 : 0);
    if (virtual) for (let i = 0; i < messages.length; i++) {
      values[i + 1] = values[i] + (heights.get(messages[i].id) ?? estimate);
    }
    return values;
  });

  function rowAt(y: number): number {
    let lo = 0, hi = messages.length - 1;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (offsets[mid + 1] <= y) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  }

  const rows = $derived.by(() => {
    const y = virtual ? Math.min(top, offsets[messages.length] - visibleHeight) : 0;
    const first = virtual ? Math.max(0, rowAt(y) - overscan) : 0;
    const end = virtual ? Math.min(messages.length, rowAt(y + visibleHeight) + 1 + overscan) : messages.length;
    const result = messages.slice(first, end).map((message, i) => ({ message, index: first + i }));
    // Keep local drafts and the keyboard focus alive when scrolling away.
    for (const id of new Set([focused, $editingMessageId])) {
      if (!id || result.some((row) => row.message.id === id)) continue;
      const index = messages.findIndex((m) => m.id === id);
      if (index >= 0) result.push({ message: messages[index], index });
    }
    return result.sort((a, b) => a.index - b.index);
  });

  export function showStart(): void {
    top = 0;
    if (viewport) viewport.scrollTop = 0;
  }

  export function atEnd(): boolean {
    return !virtual || top === Infinity;
  }

  export function follow(): void {
    top = Infinity;
  }

  function measured(entries: ResizeObserverEntry[]) {
    if (!viewport || !space || !virtual) return;
    const box = viewport;
    visibleHeight = box.clientHeight;
    const anchor = rowAt(top);
    const old = offsets[anchor];
    let changed = false;
    for (const entry of entries) {
      const id = (entry.target as HTMLElement).dataset.row;
      if (!id) continue;
      const height = entry.borderBoxSize?.[0]?.blockSize ?? entry.target.getBoundingClientRect().height;
      if (height && heights.get(id) !== height) {
        heights.set(id, height);
        changed = true;
      }
    }
    // Commit all measurements together before adjusting the scroll position.
    // Keep the same line visible when a message above it wraps or loads an image.
    if (changed) flushSync(() => { generation++; });
    if (atEnd()) {
      // The browser updates the scroll extent after the observer callback.
      pendingEnd = box.scrollTop;
      requestAnimationFrame(() => {
        pendingEnd = undefined;
        if (space?.isConnected && box === viewport && atEnd()) box.scrollTop = box.scrollHeight;
      });
    } else {
      const delta = offsets[anchor] - old;
      top += delta;
      box.scrollTop += delta;
    }
  }

  const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measured);

  function observe(node: HTMLElement) {
    $effect(() => {
      if (!virtual) return;
      observer?.observe(node);
      return () => observer?.unobserve(node);
    });
  }

  $effect(() => {
    const box = viewport;
    const list = space;
    if (!box || !list || !virtual) return;
    function scroll() {
      if (!box || !list) return;
      // Switching conversations can enqueue a scroll event for the old extent
      // before the next frame. Only a move away should cancel following.
      if (atEnd() && pendingEnd === box.scrollTop) return;
      top = box.clientHeight && box.scrollHeight - box.clientHeight - box.scrollTop < 2
        ? Infinity : Math.max(0, box.getBoundingClientRect().top - list.getBoundingClientRect().top);
    }
    function focus(event: FocusEvent) {
      focused = (event.target as HTMLElement).closest<HTMLElement>('[data-row]')?.dataset.row;
    }
    function blur() { focused = undefined; }
    observer?.observe(box);
    box.addEventListener('scroll', scroll, { passive: true });
    list.addEventListener('focusin', focus);
    list.addEventListener('focusout', blur);
    untrack(() => {
      if (box.clientHeight) visibleHeight = box.clientHeight;
      if (atEnd()) box.scrollTop = box.scrollHeight;
    });
    return () => {
      observer?.unobserve(box);
      box.removeEventListener('scroll', scroll);
      list.removeEventListener('focusin', focus);
      list.removeEventListener('focusout', blur);
    };
  });
</script>

<div class:virtual bind:this={space} style:height={virtual ? offsets[messages.length] + 'px' : undefined}>
  {#each rows as { message, index } (message.id)}
    <div class="slot" data-row={message.id} style:top={virtual ? offsets[index] + 'px' : undefined} use:observe>
      {@render children(message)}
    </div>
  {/each}
</div>

<style>
  .virtual { position: relative; overflow: clip; overflow-anchor: none; }
  .slot { display: contents; }
  .virtual .slot { position: absolute; inset-inline: 0; display: flow-root; padding-block: 0.4rem; }
  .virtual .slot :global(.message-row) { margin: 0; }
</style>
