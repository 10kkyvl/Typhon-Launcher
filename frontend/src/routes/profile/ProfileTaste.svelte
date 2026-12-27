<script lang="ts">
  import SectionHeader from '../../lib/components/SectionHeader.svelte';
  import { msg } from '../../lib/i18n';
  import type { GenreShare } from '../../lib/services/social';

  let { genres }: { genres: GenreShare[] } = $props();
  const uid = $props.id();
  const peak = $derived(Math.max(...genres.map((genre) => genre.share)));

  const radar = $derived(genres.length >= 3 && peak > 0);

  // Scale the polygon to the leader, but show absolute shares at the tips.
  function point(index: number, radius: number) {
    const angle = index * 2 * Math.PI / genres.length - Math.PI / 2;
    return { x: Math.cos(angle) * radius, y: Math.sin(angle) * radius };
  }

  function polygon(radius?: number) {
    return genres.map((genre, index) => {
      const { x, y } = point(index, radius ?? 90 * genre.share / peak);
      return `${x},${y}`;
    }).join(' ');
  }
</script>

<section aria-labelledby={uid}>
  <SectionHeader id={uid} level={3} title={msg('profile.tasteTitle')} />
  <p>{msg('profile.tasteHint')}</p>
  <div class:radar data-axes={genres.length}>
    {#if radar}
      <svg viewBox="-100 -100 200 200" aria-hidden="true">
        {#each [22.5, 45, 67.5, 90] as radius}
          <polygon points={polygon(radius)} />
        {/each}
        {#each genres as genre, i (genre.name)}
          {@const tip = point(i, 90)}
          <line x2={tip.x} y2={tip.y} />
        {/each}
        <polygon class="taste" points={polygon()} />
        {#each genres as genre, i (genre.name)}
          {@const tip = point(i, 90 * genre.share / peak)}
          <circle cx={tip.x} cy={tip.y} r="3.5" />
        {/each}
      </svg>
    {/if}
    <dl>
      {#each genres as genre}
        <div>
          <dt>{genre.name}</dt>
          <dd>{Math.round(genre.share * 100)}%</dd>
        </div>
      {/each}
    </dl>
  </div>
</section>

<style>
  p { margin: 0 0 var(--space-3); color: var(--text-2); font-size: var(--font-md); }
  dl { margin: 0; display: grid; gap: var(--space-2); }
  dl > div { display: flex; justify-content: space-between; gap: var(--space-2); }
  dt { overflow-wrap: anywhere; color: var(--text-2); font-size: var(--font-md); }
  dd { margin: 0; font-size: var(--font-lg); font-weight: 600; font-variant-numeric: tabular-nums; }

  .radar {
    display: grid;
    grid-template-columns: 1fr min(48%, 23rem) 1fr;
    grid-template-rows: auto 1fr 1fr auto;
    max-width: 52rem;
    margin: 0 auto;
    align-items: center;
  }

  .radar dl {
    grid-area: 1 / 1 / -1 / -1;
    grid-template: subgrid / subgrid;
    align-self: stretch;
    align-items: center;
    gap: 0;
  }
  .radar dl > div {
    min-width: 0;
    display: block;
    text-align: center;
    line-height: 1.3;
    grid-column: 3;
    grid-row: 2;
  }
  .radar dl > div:first-child { grid-area: 1 / 1 / 2 / -1; }
  .radar dl > div:last-child { grid-column: 1; }
  [data-axes="3"] dl > div:not(:first-child) { grid-row: 3; }
  [data-axes="4"] dl > div:nth-child(even) { grid-row: 2 / 4; }
  [data-axes="4"] dl > div:nth-child(3) { grid-area: 4 / 1 / 5 / -1; }
  [data-axes="5"] dl > div:nth-child(3) { grid-area: 3 / 3; align-self: end; }
  [data-axes="5"] dl > div:nth-child(4) { grid-area: 3 / 1; align-self: end; }
  svg { grid-area: 2 / 2 / 4 / 3; width: 100%; stroke: var(--border-strong); fill: none; }
  line, polygon { vector-effect: non-scaling-stroke; stroke-linejoin: round; stroke-width: 1.3; }
  .taste {
    stroke: color-mix(in srgb, var(--accent-bright) 55%, var(--text));
    stroke-width: 2.75;
    fill: var(--accent-bright);
    fill-opacity: 0.3;
  }
  circle { stroke: var(--surface); fill: var(--text); }
</style>
