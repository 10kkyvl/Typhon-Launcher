<script lang="ts">
  import { tick, untrack, type Snippet } from 'svelte';
  import { ArrowDown, ArrowUp, GripVertical, Settings2, Trash2 } from '@lucide/svelte';
  import Tooltip from '../Tooltip.svelte';
  import Card from '../Card.svelte';
  import EmptyState from '../EmptyState.svelte';
  import IconButton from '../IconButton.svelte';
  import Notice from '../Notice.svelte';
  import SegmentedControl from '../SegmentedControl.svelte';
  import StatusBadge from '../StatusBadge.svelte';
  import { msg } from '../../i18n';
  import type { BlockWidth } from '../../services/account';
  import type { GridBlock } from '../../profile/layoutView';
  import AboutBlock from './AboutBlock.svelte';
  import CollectionBlock from './CollectionBlock.svelte';
  import CompletedBlock from './CompletedBlock.svelte';
  import FingerprintBlock from './FingerprintBlock.svelte';
  import GenresBlock from './GenresBlock.svelte';
  import PinnedBlock from './PinnedBlock.svelte';
  import TextBlock from './TextBlock.svelte';
  import { blockLabel } from './blockLabels';
  import { pickTarget, type Box } from './reorder';
  import { blockRows } from './rowFocus';

  let {
    blocks,
    empty,
    external,
    flag,
    masked,
    accent,
    editing = false,
    selectedId = '',
    held = '',
    onselect,
    onmove,
    onwidth,
    onremove,
  }: {
    blocks: GridBlock[];
    empty?: Snippet;
    external?: Snippet<[GridBlock]>;
    flag?: Snippet;
    masked?: Snippet;
    accent?: string;
    editing?: boolean;
    selectedId?: string;
    /**
     * Why the layout cannot change now (the page's save is on its way); '' while it can. Every control
     * that changes the layout stays focusable, says the reason and refuses: a control that turned
     * disabled under the focus it holds would drop it. The settings opener changes nothing and stays.
     */
    held?: string;
    onselect?: (id: string) => void;
    onmove?: (from: number, to: number) => void;
    onwidth?: (id: string, width: BlockWidth) => void;
    onremove?: (id: string) => void;
  } = $props();

  const WIDTHS = [
    { id: 'full', label: msg('profile.widthFull') },
    { id: 'half', label: msg('profile.widthHalf') },
    { id: 'third', label: msg('profile.widthThird') },
  ];
  const WIDTH_SHORT: Record<string, string> = { full: '1', half: '1/2', third: '1/3' };

  const holding = $derived(held !== '');
  let grid = $state<HTMLElement>();
  let dragFrom = $state<number | null>(null);
  let dragOver = $state<number | null>(null);
  // What the polite region says about the last move. It is emptied at a move and filled a while
  // later, in another task: a reader speaks a change of its text, and one emptied and filled in a
  // single task never changed for it, so the same words again would go unsaid. The latest move wins.
  const REFILL_MS = 100;
  let said = $state('');
  let refill: ReturnType<typeof setTimeout> | undefined;
  let alive = true;
  $effect(() => () => {
    alive = false;
    clearTimeout(refill);
  });

  function showable(block: GridBlock): boolean {
    const body = block.body;
    switch (body.kind) {
      case 'unknown':
        return false;
      case 'external':
        return !body.empty;
      case 'pinned':
        return body.game !== null;
      case 'collection':
        return body.games.length > 0;
      case 'text':
        return body.body.trim() !== '';
      default:
        return true;
    }
  }

  const shown = $derived(blocks.filter((block) => block.body.kind !== 'unknown' && (editing || showable(block))));

  function boxes(): Box[] {
    if (!grid) return [];
    return [...grid.querySelectorAll<HTMLElement>('[data-index]')].map((el) => {
      const rect = el.getBoundingClientRect();
      return { index: Number(el.dataset.index), left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom };
    });
  }

  // A block removed or moved while focus is on one of its controls: focus stays on that control, or
  // goes to the same control of the block now in its place, else of the one above, else to the
  // control after the grid (the editor's "add block").
  $effect.pre(() => {
    void shown;
    untrack(blockRows.catchLeaving);
  });

  // The handle is focused again after a drag and after its own keys: the moved cell is taken out of
  // the page and put back. A move button keeps its own focus by the rule above.
  async function commit(from: number, to: number, block: GridBlock, handle: boolean) {
    const before = shown.findIndex((item) => item.id === block.id);
    clearTimeout(refill);
    said = '';
    onmove?.(from, to);
    await tick();
    if (!alive) return;
    if (handle) grid?.querySelector<HTMLElement>(`[data-handle="${block.id}"]`)?.focus();
    const at = shown.findIndex((item) => item.id === block.id);
    if (at < 0 || at === before) return;
    const words = msg('profile.blockMoved', { name: blockLabel(block.type), position: at + 1, count: shown.length });
    refill = setTimeout(() => {
      said = words;
    }, REFILL_MS);
  }

  // A drag the hold starts under is let go of: what it would drop is refused.
  $effect(() => {
    if (holding) untrack(release);
  });

  function grab(event: PointerEvent, block: GridBlock) {
    if (event.button !== 0 || holding) return;
    event.preventDefault();
    dragFrom = block.index;
    dragOver = block.index;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
  }

  function track(event: PointerEvent) {
    if (dragFrom === null) return;
    dragOver = pickTarget(event.clientX, event.clientY, boxes());
  }

  function drop(block: GridBlock) {
    const from = dragFrom;
    const to = dragOver;
    dragFrom = null;
    dragOver = null;
    if (!holding && from !== null && to !== null && from !== to) void commit(from, to, block, true);
  }

  function release() {
    dragFrom = null;
    dragOver = null;
  }

  function shift(block: GridBlock, delta: number, handle: boolean) {
    if (holding) return;
    const position = shown.findIndex((item) => item.id === block.id);
    const other = shown[position + delta];
    if (other) void commit(block.index, other.index, block, handle);
  }

  function key(event: KeyboardEvent, block: GridBlock) {
    if (event.key === 'Escape') {
      release();
      return;
    }
    const delta = event.key === 'ArrowUp' || event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowDown' || event.key === 'ArrowRight' ? 1 : 0;
    if (delta === 0) return;
    event.preventDefault();
    shift(block, delta, true);
  }
</script>

{#snippet placeholder(block: GridBlock, hint: string)}
  <div class="placeholder">
    <EmptyState size="inline" lead title={blockLabel(block.type)} description={hint} />
  </div>
{/snippet}

{#snippet content(block: GridBlock)}
  {@const body = block.body}
  {#if body.kind === 'error'}
    <Card title={blockLabel(block.type)}>
      <Notice tone="danger" compact>{msg('profile.blockLoadFailed')}</Notice>
    </Card>
  {:else if body.kind === 'pinned'}
    {#if body.game}
      <PinnedBlock game={body.game} caption={body.caption} third={block.width === 'third'} />
    {:else}
      {@render placeholder(block, msg('profile.blockChooseGame'))}
    {/if}
  {:else if body.kind === 'collection'}
    <CollectionBlock title={body.title} games={body.games} dated={body.dated} hearts={body.hearts} />
  {:else if body.kind === 'completed'}
    <CompletedBlock year={body.year} total={body.total} games={body.games} />
  {:else if body.kind === 'genres'}
    <GenresBlock breakdown={body.breakdown} />
  {:else if body.kind === 'fingerprint'}
    <FingerprintBlock genres={body.breakdown.genres} hours={body.hours} games={body.games} completed={body.completed} {accent} {masked} />
  {:else if body.kind === 'text'}
    {#if body.body.trim() === ''}
      {@render placeholder(block, msg('profile.blockEmptyText'))}
    {:else}
      <TextBlock title={body.title} body={body.body} />
    {/if}
  {:else if body.kind === 'external'}
    {#if body.empty}
      {@render placeholder(block, msg('profile.blockNoData'))}
    {:else if external}
      {@render external(block)}
    {/if}
  {/if}
{/snippet}

<div class="grid" class:editing data-block-grid bind:this={grid}>
  {#each shown as block (block.id)}
    <div
      data-block={block.id}
      class="cell w-{block.width}"
      class:dragging={dragFrom === block.index}
      class:over={dragFrom !== null && dragOver === block.index && dragFrom !== block.index}
      data-index={block.index}
    >
      {#if editing}
        {@const name = blockLabel(block.type)}
        <div class="frame" class:selected={selectedId === block.id} class:issue={block.issue}>
          <div class="bar">
            <Tooltip text={holding ? held : msg('profile.dragBlock', { name })} describe={holding}>
              <button
                class="handle"
                type="button"
                data-handle={block.id}
                data-row-control="handle"
                aria-label={msg('profile.dragBlock', { name })}
                aria-disabled={holding ? 'true' : undefined}
                onpointerdown={(event) => grab(event, block)}
                onpointermove={track}
                onpointerup={() => drop(block)}
                onpointercancel={release}
                onkeydown={(event) => key(event, block)}
              >
                <GripVertical size="1.6rem" strokeWidth={1.8} />
              </button>
            </Tooltip>
            <span class="name">{name}</span>
            {#if block.issue}<StatusBadge kind="warning" label={msg('profile.blockIncomplete')} />{/if}
            {#if block.hidden && flag}{@render flag()}{/if}
            <span class="spacer"></span>
            <SegmentedControl
              options={WIDTHS}
              label={msg('profile.blockWidthFor', { name })}
              disabled={holding}
              reason={held}
              bind:value={() => block.width, (value) => onwidth?.(block.id, value as BlockWidth)}
            >
              {#snippet item(option)}{WIDTH_SHORT[option.id]}{/snippet}
            </SegmentedControl>
            <IconButton size="sm" label={msg('social.moveUp', { title: name })} data-row-control="up" disabled={holding} reason={held} onclick={() => shift(block, -1, false)}>
              <ArrowUp size="1.5rem" strokeWidth={1.8} />
            </IconButton>
            <IconButton size="sm" label={msg('social.moveDown', { title: name })} data-row-control="down" disabled={holding} reason={held} onclick={() => shift(block, 1, false)}>
              <ArrowDown size="1.5rem" strokeWidth={1.8} />
            </IconButton>
            <IconButton
              size="sm"
              label={msg('profile.blockSettings', { name })}
              lit={selectedId === block.id}
              aria-current={selectedId === block.id ? 'true' : undefined}
              data-row-control="settings"
              onclick={() => onselect?.(block.id)}
            >
              <Settings2 size="1.5rem" strokeWidth={1.8} />
            </IconButton>
            <IconButton
              size="sm"
              label={msg('profile.removeBlock', { name })}
              data-row-control="remove"
              disabled={holding}
              reason={held}
              once
              onclick={() => onremove?.(block.id)}
            >
              <Trash2 size="1.5rem" strokeWidth={1.8} />
            </IconButton>
          </div>
          <div class="body" role="presentation" onclick={() => onselect?.(block.id)}>
            {@render content(block)}
          </div>
        </div>
      {:else}
        {@render content(block)}
        {#if block.hidden && flag && block.body.kind !== 'external'}
          <span class="flag">{@render flag()}</span>
        {/if}
      {/if}
    </div>
  {:else}
    {#if empty}<div class="cell w-full">{@render empty()}</div>{/if}
  {/each}
</div>
{#if editing}
  <span class="sr-only" role="status">{said}</span>
{/if}

<style>
  .grid {
    container-type: inline-size;
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: var(--space-6);
    align-items: stretch;
  }

  .grid.editing {
    gap: var(--space-4);
  }

  .cell {
    position: relative;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .cell > :global(*:not(.flag)) {
    flex: 1;
  }

  .w-full {
    grid-column: span 6;
  }

  .w-half {
    grid-column: span 3;
  }

  .w-third {
    grid-column: span 2;
  }

  /* In rem, so the blocks stand one per line at the same width of the grid at every interface scale. */
  @container (max-width: 64rem) {
    .cell {
      grid-column: span 6;
    }
  }

  .flag {
    position: absolute;
    top: var(--space-3);
    right: var(--space-3);
  }

  .placeholder {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: var(--space-1);
    min-height: 9rem;
    padding: var(--space-5) var(--space-6);
    border: 1px dashed var(--border-strong);
    border-radius: var(--radius-lg);
  }

  .frame {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    gap: var(--space-2);
    padding: var(--space-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--hover);
    transition: border-color var(--dur) var(--ease);
  }

  .frame.selected {
    border-color: var(--accent-bright);
  }

  .frame.issue:not(.selected) {
    border-color: var(--warning);
  }

  .cell.dragging {
    opacity: 0.45;
  }

  .cell.over .frame {
    outline: 2px dashed var(--accent-bright);
    outline-offset: 2px;
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }

  .handle {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: var(--control-sm);
    height: var(--control-sm);
    border-radius: var(--radius-sm);
    color: var(--text-3);
    cursor: grab;
    touch-action: none;
  }

  .handle:hover:not([aria-disabled='true']),
  .handle:focus-visible {
    background: var(--hover-strong);
    color: var(--text);
  }

  .handle:active:not([aria-disabled='true']) {
    cursor: grabbing;
  }

  /* Held with the move buttons and Remove beside it, in the dimming the kit gives a held icon button. */
  .handle[aria-disabled='true'] {
    opacity: 0.35;
    cursor: default;
  }

  .name {
    font-size: var(--font-xs);
    font-weight: 600;
    color: var(--text-2);
  }

  .spacer {
    flex: 1;
  }

  .body {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
    cursor: pointer;
  }

  .body > :global(*) {
    flex: 1;
  }

  .body :global(*) {
    pointer-events: none;
  }
</style>
