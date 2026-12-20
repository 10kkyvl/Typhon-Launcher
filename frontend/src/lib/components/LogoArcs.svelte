<script lang="ts">
  import { LOGO_ARCS, LOGO_VIEWBOX } from './logoArcs';

  /**
   * The logo in vector: its five arcs (`data-arc`), on its tile when `tile`. Drawn in the logo's own
   * colours, or in the accent when `tint` (the appearance setting that tints the logo). `only` draws
   * one arc (a flying copy in the update show); `away` hides the arcs that are flying.
   */
  let {
    tile = false,
    tint = false,
    only,
    away = null,
  }: { tile?: boolean; tint?: boolean; only?: number; away?: readonly boolean[] | null } = $props();

  // A cold WebView can spend several frames compiling SVG gradient shaders. Only the animated mark uses flat fills.
  const arcs = $derived(only === undefined ? LOGO_ARCS : LOGO_ARCS.filter((arc) => arc.id === only));
  // Arc 1 carries the sheen of the picture's highlight.
  const sheen = $derived(arcs.some((arc) => arc.id === 1));
  const hidden = (arc: number) => (away?.[arc] ? 0 : undefined);
</script>

<svg class="logo-arcs" class:tint viewBox="0 0 {LOGO_VIEWBOX} {LOGO_VIEWBOX}" aria-hidden="true" focusable="false" data-logo-mark>
  {#if tile}
    <rect width={LOGO_VIEWBOX} height={LOGO_VIEWBOX} rx="50" fill="var(--logo-tile-top)" />
  {/if}
  {#each arcs as arc (arc.id)}
    <path data-arc={arc.id} d={arc.d} fill="var(--blade)" fill-opacity={arc.opacity} style:opacity={hidden(arc.id)} />
  {/each}
  {#if sheen}
    <path d={LOGO_ARCS[1].d} fill="var(--light)" fill-opacity="0.6" style:opacity={hidden(1)} />
  {/if}
</svg>

<style>
  .logo-arcs {
    --light: var(--logo-arc-light);
    --blade: color-mix(in srgb, var(--logo-arc-mid) 60%, var(--light));
    display: block;
    width: 100%;
    height: 100%;
    overflow: visible;
  }

  .logo-arcs.tint {
    --light: var(--accent-text);
    --blade: var(--accent);
  }
</style>
