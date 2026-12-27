<script lang="ts">
  import { untrack } from 'svelte';
  import { t } from '../i18n';
  import { focusQuietly } from '../layers/focus';
  import { bytesSize } from '../utils/format';
  import { nextIndex } from '../utils/roving';
  import { METER_WIDTH, meter, sizeWords, sumMeter, type MeterPart, type MeterSegment, type MeterSize } from './diskMeter';
  import Reading from './Reading.svelte';
  import TextLink from './TextLink.svelte';
  import Tooltip from './Tooltip.svelte';

  /**
   * How a disk or a folder is filled: one bar of named segments over a total, and a legend in words.
   * The numbers go in as data (`segments`, `total`, `free`); diskMeter.ts holds the truth rules (an
   * unknown total draws nothing, an overflow is drawn in proportion and says only a measured free
   * space, a size not measured is said, not drawn as 0).
   *
   * Pass an `other` segment only for space you measured; space that no segment and no measured free
   * space accounts for is added as "Other files" in the same tone.
   *
   * The bare track is free space and nothing else. When the free space was not measured (`free` null)
   * or cannot be derived (left out beside a size not fully measured), the space after the segments is
   * one part, "Other files and free space", outlined in a broken line as an unknown total is: neither a
   * fill nor the track. It is listed, and in the compact form said on its line; the free space is not
   * said apart from it.
   *
   * The bar is one image whose text alternative carries the legend's numbers. With `onpick` its
   * segments are buttons instead (one Tab stop, the arrows move, a hint names each); a segment under
   * one pixel still shows as a hairline. Neighbouring segments are kept apart by a gap of the track,
   * which every tone stands out from (theme-contrast.test.ts), so adjacency never rests on colour.
   * Segments too small to be drawn at their size at the narrowest width the form is laid out for
   * (diskMeter.ts::METER_WIDTH) are folded into one "N more" part, said with their count and size
   * (`foldLabel` words it, "12 more games"; the catalogue's "N more parts" by default); the fold never
   * takes every segment. On the bar the fold is a button only with `onpickfolded`, which gets the keys
   * folded into it. In the full form's legend, with `onpick`, the fold's entry is a disclosure that
   * lists the folded segments by name and size, each a pick; without `onpick` it is text. A segment the
   * bar does not draw (zero or unknown size) is picked from its name in the legend. The track clips as
   * a last guard for a place narrower than that.
   *
   * `compact`: the bar and one line (free of total), for a settings row. It has no legend, so it offers
   * only its drawn parts and, with `onpickfolded`, the fold: a folded or undrawn segment cannot be
   * picked from a compact meter.
   */
  let {
    segments,
    total,
    free,
    sum = false,
    label,
    compact = false,
    foldLabel,
    onpick,
    onpickfolded,
  }: {
    segments: MeterSegment[];
    /** Bytes in all; zero, missing or not a number reads as unknown. */
    total?: number | null;
    /** Free bytes as measured; null when they could not be. Left out, derived from the segments. */
    free?: number | null;
    /** The segments are an owner's own files, not a disk's: their sum is the total (`total` and `free`
     *  are not read), no free space is said, and the total is a lower bound when a size is one. */
    sum?: boolean;
    /** What is measured ("Disk C:", a folder): the start of the text alternative. */
    label: string;
    compact?: boolean;
    /** The fold's name for its count of segments, from the caller's catalogue ("12 more games"); an
     *  empty one falls back to the catalogue's "N more parts". */
    foldLabel?: (count: number) => string;
    /** Makes each drawn segment a button that reports its key. */
    onpick?: (key: string) => void;
    /** With `onpick`, makes the "N more" part a button too, reporting the keys folded into it. */
    onpickfolded?: (keys: string[]) => void;
  } = $props();

  const width = $derived(compact ? METER_WIDTH.compact : METER_WIDTH.full);
  const model = $derived(sum ? sumMeter(segments, width) : meter(segments, total, free, width));
  const uid = $props.id();
  const folding = $derived(model.parts.some((part) => part.kind === 'more'));
  // The fold's entry in the legend, opened to list the segments folded into it. Closed whenever the
  // fold leaves, so a fold that comes back starts closed.
  let open = $derived.by(() => {
    void folding;
    return false;
  });

  const words = $derived({
    atLeast: (size: string) => $t('common.meterAtLeast', { size }),
    atMost: (size: string) => $t('common.meterAtMost', { size }),
    unknown: $t('common.meterSizeUnknown'),
  });
  const said = (size: MeterSize) => sizeWords(size, bytesSize, words);
  const totalSaid = $derived(model.total === null ? '' : said({ kind: model.totalAtLeast ? 'atLeast' : 'exact', bytes: model.total }));
  function nameOf(part: MeterPart): string {
    if (part.kind === 'other') return $t('common.meterOther');
    if (part.kind === 'rest') return $t('common.meterRest');
    if (part.kind === 'more') {
      const count = part.folded?.length ?? 0;
      // An empty name would leave the fold's entry, its button and its hint with nothing to say.
      const own = foldLabel?.(count) ?? '';
      return own.trim() ? own : $t('common.meterMore', { count });
    }
    return part.label;
  }
  const partText = (part: MeterPart) => $t('common.meterPart', { name: nameOf(part), size: said(part.size) });

  const freePart = (size: MeterSize) => $t('common.meterPart', { name: $t('common.meterFree'), size: said(size) });
  // An overflow's words after the parts: that the sizes disagree, and the total.
  const overflowEnd = $derived(model.overflow && model.total !== null ? [$t('common.meterOverflow'), $t('common.meterTotal', { total: totalSaid })] : []);
  // The free space and the total in one clause where both are known; an overflow says a measured free
  // space on its own, then that the sizes disagree.
  const tail = $derived.by(() => {
    if (model.overflow && model.total !== null) return [...(model.free ? [freePart(model.free)] : []), ...overflowEnd];
    if (model.total === null) {
      return [...(model.free ? [freePart(model.free)] : []), $t('common.meterTotalUnknown')];
    }
    if (model.free) return [$t('common.meterFreeOf', { free: said(model.free), total: totalSaid })];
    return [$t('common.meterTotal', { total: totalSaid })];
  });

  // A list format joins Russian items with bare spaces, and a comma is the Russian decimal mark: the
  // parts are kept apart by the catalogue's own separator.
  const joined = (items: string[]) => items.join($t('common.meterSeparator'));
  const alt = $derived($t('common.meterAlt', { label, details: joined([...model.parts.map(partText), ...tail]) }));
  // The compact line: the free space and the total, after the rest when there is one, as the rest is
  // drawn and holds the free space the line would otherwise say.
  const line = $derived(joined([...model.parts.filter((part) => part.kind === 'rest').map(partText), ...tail]));

  // The drawn parts a press reports: the buttons, in the order the arrows move.
  const pickable = $derived(model.drawn.filter((part) => part.kind === 'segment' || (part.kind === 'more' && onpickfolded)));

  function pick(part: MeterPart) {
    if (part.kind === 'more') onpickfolded?.((part.folded ?? []).map((member) => member.key));
    else onpick?.(part.key);
  }

  // The one Tab stop, kept by the part's id; when that part leaves, the one now in its place.
  let stop = $state<{ id: string; index: number }>({ id: '', index: 0 });
  let bar = $state<HTMLElement>();
  const tabStop = $derived.by(() => {
    const at = pickable.findIndex((part) => part.id === stop.id);
    return at >= 0 ? at : Math.min(stop.index, Math.max(0, pickable.length - 1));
  });

  const buttons = () => [...(bar?.querySelectorAll<HTMLButtonElement>('button.part') ?? [])];

  function onkeydown(event: KeyboardEvent, index: number) {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const next = nextIndex(index, pickable.length, event.key, { orientation: 'horizontal', loop: false });
    if (next === null) return;
    event.preventDefault();
    stop = { id: pickable[next].id, index: next };
    buttons()[next]?.focus();
  }

  // Every pick the meter owns (a part on the bar, a name in the legend, the fold's disclosure and its
  // list) carries the id of its part. A focused pick that leaves hands focus to the pick of the same
  // part wherever it now is (a segment measured at last moves from the legend to the bar), else to the
  // pick now in its place among those it stood with (the bar's, or the legend's), else to the bar's Tab
  // stop, else to the group.
  let root = $state<HTMLElement>();
  const picks = (where: HTMLElement | null | undefined) => [...(where?.querySelectorAll<HTMLElement>('[data-pick]') ?? [])];
  const legendOf = () => root?.querySelector<HTMLElement>('.legend');

  // Read before the meter changes: which pick held focus, and where. Not state: nothing is drawn from it.
  let held: { id: string; onBar: boolean; index: number } | null = null;
  $effect.pre(() => {
    void model;
    void open;
    const active = document.activeElement;
    const id = active instanceof HTMLElement && root?.contains(active) ? active.dataset.pick : undefined;
    if (id === undefined) {
      held = null;
      return;
    }
    const onBar = !!bar?.contains(active);
    held = { id, onBar, index: untrack(() => picks(onBar ? bar : legendOf())).indexOf(active as HTMLElement) };
  });
  $effect(() => {
    void model;
    void open;
    const was = held;
    held = null;
    if (was === null || !bar) return;
    const active = document.activeElement;
    if (active && active !== document.body && active.isConnected) return;
    const near = picks(was.onBar ? bar : legendOf());
    const all = picks(root);
    const target =
      near.find((pick) => pick.dataset.pick === was.id) ??
      all.find((pick) => pick.dataset.pick === was.id) ??
      near[Math.min(was.index, near.length - 1)] ??
      buttons().find((button) => button.tabIndex === 0) ??
      bar;
    const at = buttons().indexOf(target as HTMLButtonElement);
    if (at >= 0) stop = { id: pickable[at].id, index: at };
    focusQuietly(target);
  });
</script>

<div class="meter" class:compact bind:this={root}>
  {#if onpick}
    <div class="bar" role="group" aria-label={alt} tabindex="-1" data-state={model.total === null ? 'unknown' : undefined} bind:this={bar}>
      {#each model.drawn as part (part.id)}
        {@const index = pickable.indexOf(part)}
        {#if index >= 0}
          <Tooltip text={partText(part)} describe={false}>
            <button
              type="button"
              class="part"
              data-tone={part.tone}
              style:flex-basis="{part.share * 100}%"
              aria-label={partText(part)}
              data-pick={part.id}
              tabindex={index === tabStop ? 0 : -1}
              onfocus={() => (stop = { id: part.id, index })}
              onclick={() => pick(part)}
              onkeydown={(event) => onkeydown(event, index)}
            ></button>
          </Tooltip>
        {:else}
          <span class="part" class:rest={part.kind === 'rest'} data-tone={part.tone} style:flex-basis="{part.share * 100}%"></span>
        {/if}
      {/each}
    </div>
  {:else}
    <div class="bar" role="img" aria-label={alt} data-state={model.total === null ? 'unknown' : undefined}>
      {#each model.drawn as part (part.id)}
        <span class="part" class:rest={part.kind === 'rest'} data-tone={part.tone} style:flex-basis="{part.share * 100}%"></span>
      {/each}
    </div>
  {/if}

  {#if compact}
    <p class="line"><Reading text={line} /></p>
  {:else}
    <ul class="legend">
      {#each model.parts as part (part.id)}
        {@const expanded = !!onpick && part.kind === 'more' && open}
        <li class:expanded>
          <span class="swatch" data-tone={part.tone} class:hollow={part.size.kind === 'unknown'} class:rest={part.kind === 'rest'} aria-hidden="true"></span>
          {#if onpick && part.kind === 'segment' && part.share === 0}
            <span class="name"><TextLink tone="muted" data-pick={part.id} onclick={() => onpick(part.key)}>{nameOf(part)}</TextLink></span>
          {:else if onpick && part.kind === 'more'}
            <span class="name">
              <TextLink tone="muted" id="{uid}-fold" aria-expanded={open} aria-controls="{uid}-members" data-pick={part.id} onclick={() => (open = !open)}>
                {nameOf(part)}
              </TextLink>
            </span>
          {:else}
            <span class="name">{nameOf(part)}</span>
          {/if}
          <span class="size"><Reading text={said(part.size)} /></span>
          {#if expanded}
            <ul class="members" id="{uid}-members" aria-labelledby="{uid}-fold">
              {#each part.folded ?? [] as member (member.id)}
                <li>
                  <span class="name"><TextLink tone="muted" data-pick={member.id} onclick={() => onpick?.(member.key)}>{member.label}</TextLink></span>
                  <span class="size"><Reading text={said(member.size)} /></span>
                </li>
              {/each}
            </ul>
          {/if}
        </li>
      {/each}
      {#if model.free && model.total !== null}
        <li>
          <span class="swatch free" aria-hidden="true"></span>
          <span class="name">{$t('common.meterFree')}</span>
          <span class="size"><Reading text={said(model.free)} /></span>
        </li>
      {/if}
      <li class="total"><Reading text={model.total === null ? joined(tail) : model.overflow ? joined(overflowEnd) : $t('common.meterTotal', { total: totalSaid })} /></li>
    </ul>
  {/if}
</div>

<style>
  .meter {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-width: 0;
  }

  .meter.compact {
    gap: var(--space-1);
  }

  /* The track. Its colour shows in the gap between segments and in the free space after them. */
  /* The gap, the padding and the parts' min-width are diskMeter.ts::METER_GAP, METER_PAD and
     METER_HAIRLINE: the fold rule counts with them. */
  .bar {
    display: flex;
    gap: 0.2rem;
    height: 1.4rem;
    padding: 0.2rem;
    overflow: hidden;
    border-radius: var(--radius-xs);
    background: var(--hover-strong);
  }

  .compact .bar {
    height: 1rem;
  }

  /* An unknown total is not an empty drive, which is the filled track: nothing is filled, the place of
     the bar is a broken outline, as the hollow swatch of a size not measured. */
  .bar[data-state='unknown'] {
    background: none;
    outline: 1px dashed var(--text-3);
    outline-offset: -1px;
  }

  .part {
    flex-grow: 0;
    flex-shrink: 1;
    min-width: 0.2rem;
    height: 100%;
    padding: 0;
    border: 0;
    border-radius: var(--cut);
    transition: flex-basis var(--dur-slow) var(--ease);
  }

  button.part {
    cursor: pointer;
  }

  /* Hovered, a segment takes a share of the text colour: further from the track in every theme. */
  button.part:hover {
    background-image: linear-gradient(color-mix(in srgb, var(--text) 20%, transparent), color-mix(in srgb, var(--text) 20%, transparent));
  }

  /* The group takes focus only when the focused part left and none took its place. */
  .bar:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: 2px;
  }

  /* Right on the part: the track clips, and its padding holds the ring. */
  button.part:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: 0;
  }

  [data-tone='game'] {
    background: var(--accent-bright);
  }

  [data-tone='game-2'] {
    background: var(--accent-text);
  }

  [data-tone='game-3'] {
    background: color-mix(in srgb, var(--accent-bright) 50%, var(--text-3));
  }

  [data-tone='data'] {
    background: var(--success);
  }

  [data-tone='reclaim'] {
    background: var(--warning);
  }

  [data-tone='other'] {
    background: var(--text-3);
  }

  [data-tone='more'] {
    background: color-mix(in srgb, var(--accent-text) 45%, var(--text-3));
  }

  /* Space not known to be free: neither a fill nor the bare track, which means free. A broken outline,
     as an unknown total's. */
  .part.rest {
    background: none;
    outline: 1px dashed var(--text-3);
    outline-offset: -1px;
  }

  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-6);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--font-sm);
  }

  .legend li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
  }

  /* The fold's segments, opened under its entry on a line of their own, set in by the swatch. */
  .legend li.expanded {
    flex-wrap: wrap;
    flex-basis: 100%;
  }

  .members {
    display: flex;
    flex-basis: 100%;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-6);
    margin: 0;
    padding: 0 0 0 calc(1rem + var(--space-2));
    list-style: none;
  }

  .swatch {
    flex: none;
    width: 1rem;
    height: 1rem;
    border-radius: var(--cut);
  }

  .swatch.free {
    background: var(--hover-strong);
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }

  .swatch.hollow {
    background: none;
    box-shadow: inset 0 0 0 1px var(--text-3);
  }

  .swatch.rest {
    background: none;
    outline: 1px dashed var(--text-3);
    outline-offset: -1px;
  }

  .name {
    color: var(--text-2);
  }

  .size {
    color: var(--text);
  }

  .legend .total {
    color: var(--text-3);
  }

  .line {
    margin: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
  }
</style>
