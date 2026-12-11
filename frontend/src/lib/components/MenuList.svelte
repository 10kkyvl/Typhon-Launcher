<script lang="ts" module>
  interface OpenMenu {
    root: HTMLElement;
    owner: () => HTMLElement | null | undefined;
    dismiss: () => void;
  }

  // One menu at a time, as with native menus: a menu opening closes every other open menu but the
  // ones it was opened from (a submenu keeps its parent). Only menus take part: a tooltip or another
  // non-modal layer neither closes a menu by appearing nor has to close for a menu to open.
  const openMenus = new Set<OpenMenu>();

  function closeOthers(menu: OpenMenu) {
    const keep = new Set<OpenMenu>();
    for (let from = menu.owner(); from; ) {
      const inside = from;
      const parent = [...openMenus].find((other) => other.root.contains(inside));
      if (!parent || keep.has(parent)) break;
      keep.add(parent);
      from = parent.owner();
    }
    for (const other of [...openMenus]) {
      if (keep.has(other)) continue;
      openMenus.delete(other);
      other.dismiss();
    }
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import { Check } from '@lucide/svelte';
  import { cycleFocus, layer, topModalLayer } from '../layers';
  import { scrollToShow } from '../motion/plate';
  import { createTypeahead, isTypeaheadKey, nextIndex } from '../utils/roving';
  import { menuItemRole, type MenuFocus, type MenuItem } from './menu';

  /**
   * The body of a menu (WAI-ARIA menu): a non-modal layer owned by the element it was opened from,
   * with roving focus, typeahead and Enter/Space activation. DropdownMenu renders it under a trigger,
   * ContextMenu at a point or next to an element. The layer stack answers Escape, presses
   * outside and a dialog opening over it (`onclose('dismiss')`); Tab closes it (`onclose('tab')`) and
   * focus moves on from the owner, inside the dialog the owner sits in when there is one. Where it
   * appears is the parent's `place` attachment; which items close it on pick is the parent's call.
   */
  let {
    items,
    id,
    labelledby,
    label,
    initial = 'menu',
    owner,
    returnFocus = owner,
    place,
    onpick,
    onclose,
  }: {
    items: MenuItem[];
    id: string;
    /** Id of the element that names the menu (its trigger); `label` instead when there is none. */
    labelledby?: string;
    label?: string;
    /** Focus on open: the first or last enabled item (opened from the keyboard), or the menu itself (by pointer). */
    initial?: MenuFocus;
    /** The element the menu was opened from: a press on it is its own, and focus goes back to it. */
    owner: () => HTMLElement | null | undefined;
    /** Where focus goes on close when what had it before the menu opened is gone; default the owner. */
    returnFocus?: () => HTMLElement | null | undefined;
    /** Puts the menu on screen (`anchorTo`, a point). */
    place?: Attachment<HTMLElement>;
    onpick: (item: MenuItem) => void;
    /** Close now. On 'tab' focus must be back on the owner when this returns. */
    onclose: (reason: 'dismiss' | 'tab') => void;
  } = $props();

  const alone: Attachment<HTMLElement> = (node) => {
    const menu: OpenMenu = { root: node, owner: () => owner(), dismiss: () => onclose('dismiss') };
    untrack(() => closeOthers(menu));
    openMenus.add(menu);
    return () => {
      openMenus.delete(menu);
    };
  };

  // Who drives the highlight: while the keys do, the item under a resting pointer (the keys scrolled it
  // there) is not painted as hovered; a real pointer move hands it back. A scroll sends no move.
  let byKeys = $state(untrack(() => initial !== 'menu'));

  const typeahead = createTypeahead();
  const uid = $props.id();
  const reasonId = (index: number) => `${uid}-reason-${index}`;
  const held = (item: MenuItem) => Boolean(item.disabled && item.reason);
  // Passed by the arrows, the letters and the pointer: a disabled item, unless it is held with a reason.
  const isDisabled = (index: number) => {
    const item = items[index];
    return Boolean(item?.disabled) && !held(item);
  };

  function itemsIn(root: Element): HTMLElement[] {
    return [...root.querySelectorAll<HTMLElement>(':scope > [role^="menuitem"]')];
  }

  function entry(): HTMLElement | null {
    const root = document.getElementById(id);
    if (!root || initial === 'menu') return root;
    const index = nextIndex(-1, items.length, initial === 'first' ? 'Home' : 'End', { isDisabled });
    return (index === null ? null : itemsIn(root)[index]) ?? root;
  }

  function pick(item: MenuItem) {
    if (item.disabled) return;
    onpick(item);
  }

  // Where focus was in the menu, so that an item removed under it (a queue row's "Move down" when the
  // last download finishes) hands focus to the item now in its place instead of dropping it to <body>.
  let root = $state<HTMLElement>();
  let holding = false;
  let lastIndex = -1;

  function onFocusin(event: FocusEvent) {
    holding = true;
    lastIndex = itemsIn(event.currentTarget as HTMLElement).indexOf(event.target as HTMLElement);
  }

  function onFocusout(event: FocusEvent) {
    const to = event.relatedTarget;
    // No relatedTarget: the window lost focus or the focused item was removed; the menu still holds it.
    if (to instanceof Node && !(event.currentTarget as HTMLElement).contains(to)) holding = false;
  }

  function nearestReachable(at: number): number | null {
    for (let step = 0; step < items.length; step += 1) {
      if (at + step < items.length && !isDisabled(at + step)) return at + step;
      if (at - step >= 0 && !isDisabled(at - step)) return at - step;
    }
    return null;
  }

  // Focus is moved without scrolling (the menu may not be placed yet, and nothing behind it may move);
  // a menu the window cuts short scrolls, so the item the keys reach is brought into its view, the menu
  // alone scrolled. The pointer's item is under the pointer already and is left where it is. The first
  // and the last item take the menu to its ends, so its padding shows past them.
  function reveal(menu: HTMLElement, item: Element | null | undefined) {
    if (!(item instanceof HTMLElement) || item.parentElement !== menu) return;
    const all = itemsIn(menu);
    if (item === all[0]) menu.scrollTop = 0;
    else if (item === all.at(-1)) menu.scrollTop = Math.max(0, menu.scrollHeight - menu.clientHeight);
    else menu.scrollTop = scrollToShow(item.offsetTop, item.offsetHeight, menu.scrollTop, menu.clientHeight);
  }

  // After `place`, which caps a long menu to the room it has: the item focused on opening shows.
  const shown: Attachment<HTMLElement> = (node) => {
    untrack(() => reveal(node, document.activeElement));
  };

  function refocus(menu: HTMLElement) {
    const active = document.activeElement;
    if (!holding || (active && active !== document.body && active.isConnected)) return;
    const index = lastIndex < 0 ? null : nearestReachable(Math.min(lastIndex, items.length - 1));
    const target = index === null ? menu : (itemsIn(menu)[index] ?? menu);
    target.focus({ preventScroll: true });
    reveal(menu, target);
  }

  $effect(() => {
    void items;
    const menu = root;
    if (menu) untrack(() => refocus(menu));
  });

  function tab(event: KeyboardEvent) {
    onclose('tab');
    // On the page the browser moves on from the owner; a dialog keeps Tab inside itself.
    const dialog = topModalLayer();
    if (!dialog) return;
    event.preventDefault();
    cycleFocus(dialog, event.shiftKey);
  }

  // Capture: the menu's keys are its own before the layer's handler sees Tab.
  function onKeydown(event: KeyboardEvent) {
    if (event.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
    const root = event.currentTarget as HTMLElement;
    const elements = itemsIn(root);
    const current = elements.indexOf(document.activeElement as HTMLElement);
    if (event.key === 'Tab') {
      tab(event);
      return;
    }
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      // A held key repeats keydown: one press runs one item.
      if (!event.repeat && current >= 0) pick(items[current]);
      return;
    }
    const next = nextIndex(current, items.length, event.key, { isDisabled });
    const found =
      next ?? (isTypeaheadKey(event) ? typeahead(event.key, items.map((item) => item.label), current, isDisabled) : null);
    if (found === null) return;
    event.preventDefault();
    byKeys = true;
    elements[found]?.focus({ preventScroll: true });
    reveal(root, elements[found]);
  }
</script>

<div
  bind:this={root}
  class="menu"
  class:keys={byKeys}
  role="menu"
  tabindex="-1"
  data-part="menu"
  {id}
  aria-labelledby={label ? undefined : labelledby}
  aria-label={label}
  onkeydowncapture={onKeydown}
  onfocusin={onFocusin}
  onfocusout={onFocusout}
  onkeyupcapture={(event) => {
    // Items run on keydown; the browser's Space-keyup click on an item would run it again.
    if (event.key === ' ') event.preventDefault();
  }}
  oncontextmenu={(event) => {
    // A right-click on the menu, or the browser answering the ContextMenu key that opened it, shows no browser menu over it.
    event.preventDefault();
  }}
  {@attach alone}
  {@attach layer({ modal: false, owner: () => owner(), returnFocus: () => returnFocus(), initialFocus: entry, dismiss: () => onclose('dismiss') })}
  {@attach place}
  {@attach shown}
>
  {#each items as item, index (item.id)}
    {#if item.separator && index > 0}
      <div class="separator" role="separator"></div>
    {/if}
    <button
      type="button"
      class="item"
      class:danger={item.danger}
      role={menuItemRole(item)}
      aria-checked={item.checked}
      aria-disabled={item.disabled || undefined}
      aria-describedby={held(item) ? reasonId(index) : undefined}
      tabindex="-1"
      data-id={item.id}
      onclick={() => pick(item)}
      onpointermove={(event) => {
        byKeys = false;
        if (!isDisabled(index) && document.activeElement !== event.currentTarget) event.currentTarget.focus({ preventScroll: true });
      }}
    >
      {#if item.dot}<span class="dot {item.dot}" aria-hidden="true"></span>{/if}
      {#if held(item)}
        <span class="text">
          <span class="label">{item.label}</span>
          <!-- Read as the item's description, not as part of its name. -->
          <span class="reason" id={reasonId(index)} aria-hidden="true">{item.reason}</span>
        </span>
      {:else}
        <span class="label">{item.label}</span>
      {/if}
      {#if item.checked}<Check size="1.5rem" strokeWidth={2.2} aria-hidden="true" />{/if}
    </button>
  {/each}
</div>

<style>
  .menu {
    position: fixed;
    z-index: var(--z-layer);
    min-width: 19rem;
    padding: 0.4rem;
    overflow-y: auto;
    overscroll-behavior: contain;
    background: var(--surface-3);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-pop);
    animation: popup-in var(--dur-fast) var(--ease);
  }

  /* Opened by pointer, the menu itself holds focus for the arrows; the items show where focus is. */
  .menu:focus-visible {
    outline: none;
  }

  .item {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    width: 100%;
    padding: 0.7rem 1rem;
    border-radius: var(--radius-sm);
    font-size: var(--font-sm);
    color: var(--text-2);
    text-align: left;
    white-space: nowrap;
    transition:
      background var(--dur-fast) var(--ease),
      color var(--dur-fast) var(--ease);
  }

  /* :where keeps the hover rule as weak as before: a disabled item's own rule still clears it. */
  :where(.menu:not(.keys)) .item:hover,
  .item:focus {
    background: var(--hover-strong);
    color: var(--text);
  }

  .item:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: -2px;
  }

  .item[aria-disabled='true'] {
    color: var(--text-3);
    background: none;
    cursor: default;
  }

  .label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .text {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  /* Wraps inside the width the labels give the menu: its own length never widens it. */
  .reason {
    contain: inline-size;
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .item :global(svg) {
    flex-shrink: 0;
    color: var(--text-3);
  }

  .dot {
    width: 0.8rem;
    height: 0.8rem;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .dot.online {
    background: var(--success);
  }

  .dot.away {
    background: var(--warning);
  }

  .dot.busy {
    background: var(--danger);
  }

  .dot.offline {
    background: var(--text-3);
  }

  .item.danger:not([aria-disabled='true']) {
    color: var(--danger);
  }

  :where(.menu:not(.keys)) .item.danger:not([aria-disabled='true']):hover,
  .item.danger:not([aria-disabled='true']):focus {
    background: var(--danger-subtle);
  }

  .separator {
    height: 1px;
    margin: 0.4rem;
    background: var(--border);
  }
</style>
