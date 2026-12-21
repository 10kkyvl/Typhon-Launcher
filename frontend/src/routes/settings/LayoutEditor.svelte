<script lang="ts">
  import { ArrowLeft, ArrowRight, ChevronDown, ChevronUp, Eye, EyeOff, GripVertical, Plus, X } from '@lucide/svelte';
  import { tick } from 'svelte';
  import Button from '../../lib/components/Button.svelte';
  import IconButton from '../../lib/components/IconButton.svelte';
  import SegmentedControl from '../../lib/components/SegmentedControl.svelte';
  import { msg } from '../../lib/i18n';
  import { MAX_SEPARATORS, SEPARATOR, type ThemeLayout } from '../../lib/theme/layout';
  import {
    addSeparator,
    canAddSeparator,
    dropOn,
    fromState,
    isHidden,
    moveToColumn,
    removeSeparator,
    step,
    toggleHidden,
    toState,
    type EditState,
    type ListKey,
  } from './layoutEdit';

  let { layout = $bindable() }: { layout?: ThemeLayout } = $props();

  let st = $state<EditState>(toState(layout));
  // The layout last handed out, by value: the bound value comes back wrapped in a proxy, so identity
  // never matches it. A layout from outside (another theme) replaces the editor's state.
  const valueOf = (value: ThemeLayout | undefined) => JSON.stringify(value ?? null);
  let emitted = valueOf(layout);
  let dragging = $state<{ key: ListKey; index: number } | null>(null);
  let over = $state<string | null>(null);

  $effect(() => {
    const value = valueOf(layout);
    if (value === emitted) return;
    emitted = value;
    st = toState(layout);
  });

  // An edit is shown as the sidebar will draw it: the state goes through the layout and back, which
  // drops a separator that ends the list or follows another.
  function apply(next: EditState) {
    const out = fromState(next);
    st = toState(out);
    emitted = valueOf(out);
    layout = out;
  }

  // A row's identity across moves: its id, and for a separator, which separator of the list it is (they
  // share one id, and a move never changes their order among themselves).
  function rowKey(list: string[], index: number): string {
    const id = list[index];
    return id === SEPARATOR ? `${SEPARATOR}#${list.slice(0, index).filter((x) => x === SEPARATOR).length}` : id;
  }

  let editor = $state<HTMLElement>();

  // A move at the end of its list is held: still focusable, but not where focus should go next.
  const canAct = (button: HTMLButtonElement) => !button.disabled && button.getAttribute('aria-disabled') !== 'true';

  // The moved row's node is moved or remade, and focus with it would fall to the page: it goes back to
  // the same action of that row, or to the opposite move where the row reached the end of its list. A
  // separator the move dropped (it ended the list or followed another) leaves no row: focus goes to
  // the row now at the place it was moved to, clamped to the list.
  async function focusRow(key: ListKey, row: string, action: 'up' | 'down' | 'column', at?: number) {
    await tick();
    const rows = [...(editor?.querySelectorAll<HTMLElement>(`[data-list="${key}"] > [data-row]`) ?? [])];
    const item = rows.find((el) => el.dataset.row === row) ?? (at === undefined ? undefined : rows[Math.min(at, rows.length - 1)]);
    const button = (name: string) => item?.querySelector<HTMLButtonElement>(`[data-action="${name}"]`);
    const wanted = button(action);
    const target = wanted && canAct(wanted) ? wanted : button(action === 'up' ? 'down' : 'up');
    target?.focus();
  }

  function stepRow(key: ListKey, index: number, delta: -1 | 1) {
    const row = rowKey(st[key], index);
    apply(step(st, key, index, delta));
    void focusRow(key, row, delta < 0 ? 'up' : 'down', index + delta);
  }

  function toColumn(key: 'main' | 'side', index: number, other: 'main' | 'side') {
    const row = rowKey(st[key], index);
    apply(moveToColumn(st, key, index, other));
    void focusRow(other, row, 'column');
  }

  // The removed row took its focused button with it: focus goes to the row now in its place, else the
  // row before it, else the button that adds a separator.
  async function removeRow(index: number) {
    apply(removeSeparator(st, index));
    await tick();
    const rows = [...(editor?.querySelectorAll<HTMLElement>('[data-list="sidebar"] > [data-row]') ?? [])];
    const row = rows[index] ?? rows[index - 1];
    const action = row ? [...row.querySelectorAll<HTMLButtonElement>('button')].find(canAct) : undefined;
    (action ?? editor?.querySelector<HTMLButtonElement>('[data-action="add-separator"]'))?.focus();
  }

  function resetLayout() {
    apply(toState(undefined));
  }

  const sidebarLabels: Record<string, string> = {
    library: 'ui.library',
    catalog: 'ui.allGames',
    installed: 'ui.installed',
    diskusage: 'diskusage.nav',
    downloads: 'ui.downloadsNav',
    sources: 'ui.sourcesNav',
    friends: 'ui.friends',
    activity: 'ui.activity',
    stats: 'stats.nav',
    history: 'ui.history',
    lan: 'ui.localNetwork',
  };
  const topbarLabels: Record<string, string> = {
    bigpicture: 'bp.enter',
    notifications: 'ui.notifications',
    friends: 'ui.friends',
  };

  function label(key: ListKey, id: string): string {
    if (id === SEPARATOR) return msg('settings.layoutSeparator');
    if (key === 'sidebar') return msg(sidebarLabels[id] as never);
    if (key === 'topbar') return msg(topbarLabels[id] as never);
    return msg(`settings.layoutSection.${id}` as never);
  }

  const scopeOf = (key: ListKey) => (key === 'sidebar' ? 'sidebar' : key === 'topbar' ? 'topbar' : 'game');

  const sideOptions = $derived([
    { id: 'left', label: msg('settings.layoutSidebarLeft') },
    { id: 'right', label: msg('settings.layoutSidebarRight') },
  ]);
  const searchOptions = $derived([
    { id: 'left', label: msg('settings.layoutSearchLeft') },
    { id: 'center', label: msg('settings.layoutSearchCenter') },
  ]);

  function onDragStart(e: DragEvent, key: ListKey, index: number) {
    dragging = { key, index };
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', `${key}:${index}`);
    }
  }

  function onDragOver(e: DragEvent, key: ListKey, index?: number) {
    if (!dragging) return;
    const game = (k: ListKey) => k === 'main' || k === 'side';
    if (dragging.key !== key && !(game(dragging.key) && game(key))) return;
    e.preventDefault();
    over = `${key}:${index ?? 'end'}`;
  }

  function onDrop(e: DragEvent, key: ListKey, index?: number) {
    e.preventDefault();
    e.stopPropagation();
    if (dragging) apply(dropOn(st, dragging, { key, index }));
    dragging = null;
    over = null;
  }

  function onDragEnd() {
    dragging = null;
    over = null;
  }
</script>

{#snippet rows(key: ListKey, title: string)}
  {@const list = st[key]}
  {@const scope = scopeOf(key)}
  <div class="list-block">
    {#if title}
      <span class="list-title">{title}</span>
    {/if}
    <ul
      class="list"
      data-list={key}
      class:drop-end={over === `${key}:end`}
      aria-label={title || undefined}
      ondragover={(e) => onDragOver(e, key)}
      ondrop={(e) => onDrop(e, key)}
    >
      {#each list as id, index (rowKey(list, index))}
        {@const separator = id === SEPARATOR}
        {@const hidden = !separator && isHidden(st, scope, id)}
        <li
          data-row={rowKey(list, index)}
          class="item"
          class:hidden
          class:separator
          class:dragging={dragging?.key === key && dragging.index === index}
          class:drop-target={over === `${key}:${index}`}
          draggable="true"
          ondragstart={(e) => onDragStart(e, key, index)}
          ondragover={(e) => onDragOver(e, key, index)}
          ondrop={(e) => onDrop(e, key, index)}
          ondragend={onDragEnd}
        >
          <span class="grip" aria-hidden="true"><GripVertical size={14} /></span>
          <span class="item-name">{label(key, id)}</span>
          <div class="item-actions">
            <IconButton
              size="sm"
              label={msg('settings.layoutMoveUp')}
              data-action="up"
              disabled={index === 0}
              reason={index === 0 ? msg('settings.layoutAlreadyTop') : ''}
              onclick={() => stepRow(key, index, -1)}
            >
              <ChevronUp size={14} />
            </IconButton>
            <IconButton
              size="sm"
              label={msg('settings.layoutMoveDown')}
              data-action="down"
              disabled={index === list.length - 1}
              reason={index === list.length - 1 ? msg('settings.layoutAlreadyBottom') : ''}
              onclick={() => stepRow(key, index, 1)}
            >
              <ChevronDown size={14} />
            </IconButton>
            {#if key === 'main' || key === 'side'}
              {@const other = key === 'main' ? 'side' : 'main'}
              <IconButton
                size="sm"
                label={key === 'main' ? msg('settings.layoutToSide') : msg('settings.layoutToMain')}
                data-action="column"
                onclick={() => toColumn(key, index, other)}
              >
                {#if key === 'main'}<ArrowRight size={14} />{:else}<ArrowLeft size={14} />{/if}
              </IconButton>
            {/if}
            {#if separator}
              <IconButton once size="sm" label={msg('settings.layoutRemoveSeparator')} onclick={() => removeRow(index)}>
                <X size={14} />
              </IconButton>
            {:else}
              <IconButton
                size="sm"
                label={hidden ? msg('settings.layoutShow') : msg('settings.layoutHide')}
                onclick={() => apply(toggleHidden(st, scope, id))}
              >
                {#if hidden}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
              </IconButton>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
  </div>
{/snippet}

<div class="layout-editor" bind:this={editor}>
  <div class="head">
    <span class="row-label">{msg('settings.layoutTitle')}</span>
    <Button once size="sm" variant="secondary" disabled={layout === undefined} reason={layout === undefined ? msg('settings.layoutResetNothing') : ''} onclick={resetLayout}>
      {msg('settings.layoutReset')}
    </Button>
  </div>
  <p class="hint">{msg('settings.layoutIntro')}</p>

  <details class="group" open>
    <summary>{msg('settings.layoutSidebarTitle')}</summary>
    <div class="group-body">
      <SegmentedControl
        options={sideOptions}
        label={msg('settings.layoutSidebarSideLabel')}
        bind:value={() => st.sidebarSide, (v) => apply({ ...st, sidebarSide: v === 'right' ? 'right' : 'left' })}
      />
      {@render rows('sidebar', '')}
      <div>
        <Button size="sm" variant="secondary" data-action="add-separator"
          disabled={!canAddSeparator(st)}
          reason={canAddSeparator(st) ? '' : msg('settings.layoutSeparatorLimit', { count: MAX_SEPARATORS })}
          onclick={() => apply(addSeparator(st))}>
          <Plus size={14} />{msg('settings.layoutAddSeparator')}
        </Button>
      </div>
      <div class="support-row">
        <span class="item-name">{msg('tickets.nav')}</span>
        <IconButton
          size="sm"
          label={isHidden(st, 'sidebar', 'support') ? msg('settings.layoutShow') : msg('settings.layoutHide')}
          onclick={() => apply(toggleHidden(st, 'sidebar', 'support'))}
        >
          {#if isHidden(st, 'sidebar', 'support')}<EyeOff size={14} />{:else}<Eye size={14} />{/if}
        </IconButton>
      </div>
    </div>
  </details>

  <details class="group" open>
    <summary>{msg('settings.layoutTopbarTitle')}</summary>
    <div class="group-body">
      <SegmentedControl
        options={searchOptions}
        label={msg('settings.layoutSearchPlaceLabel')}
        bind:value={() => st.search, (v) => apply({ ...st, search: v === 'center' ? 'center' : 'left' })}
      />
      {@render rows('topbar', '')}
    </div>
  </details>

  <details class="group" open>
    <summary>{msg('settings.layoutGameTitle')}</summary>
    <div class="group-body game-cols">
      {@render rows('main', msg('settings.layoutMainColumn'))}
      {@render rows('side', msg('settings.layoutSideColumn'))}
    </div>
  </details>
</div>

<style>
  .layout-editor {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .row-label {
    font-size: var(--font-md);
    font-weight: 500;
  }

  .hint {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .group {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
  }

  .group > summary {
    padding: var(--space-3) var(--space-4);
    font-size: var(--font-sm);
    font-weight: 600;
    cursor: pointer;
  }

  .group-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: 0 var(--space-4) var(--space-4);
  }

  .game-cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    align-items: start;
  }

  .list-block {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    min-width: 0;
  }

  .list-title {
    font-size: var(--font-xs);
    font-weight: 600;
    color: var(--text-2);
  }

  .list {
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-height: 2.4rem;
    padding: 0;
    border-radius: var(--radius-md);
  }

  .list.drop-end {
    outline: 2px dashed var(--accent-bright);
    outline-offset: 2px;
  }

  .item,
  .support-row {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-1) var(--space-2);
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }

  .item.dragging {
    opacity: 0.4;
  }

  .item.drop-target {
    border-color: var(--accent-bright);
  }

  .item.hidden .item-name {
    color: var(--text-3);
    text-decoration: line-through;
  }

  .item.separator .item-name {
    color: var(--text-3);
    font-style: italic;
  }

  .grip {
    display: inline-flex;
    color: var(--text-3);
    cursor: grab;
  }

  .item-name {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--font-sm);
  }

  .item-actions {
    display: flex;
    gap: 2px;
    flex-shrink: 0;
  }
</style>
