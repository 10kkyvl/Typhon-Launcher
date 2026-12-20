<script lang="ts">
  import SectionHeader from '../../lib/components/SectionHeader.svelte';
  import { msg } from '../../lib/i18n';
  import type { GenreShare } from '../../lib/services/social';

  let { genres }: { genres: GenreShare[] } = $props();
  const uid = $props.id();
  const peak = $derived(Math.max(...genres.map((genre) => genre.share)));

  // Scale the shape to the leading genre. The legend gives absolute shares of playtime.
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
  {#if genres.length >= 3 && peak > 0}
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
  <p>{msg('profile.tasteHint')}</p>
  <dl>
    {#each genres as genre}
      <dt>{genre.name}</dt>
      <dd>{Math.round(genre.share * 100)}%</dd>
    {/each}
  </dl>
</section>

<style>
  svg { display: block; margin: 0 auto; width: min(100%, 21rem); stroke: var(--border-strong); fill: none; }
  .taste { stroke: var(--accent-bright); stroke-width: 1.5; fill: var(--accent-bright); fill-opacity: 0.28; }
  circle { stroke: var(--surface); fill: var(--text); }
  p { margin: 0 0 var(--space-3); color: var(--text-3); font-size: var(--font-sm); }
  dl { margin: 0; display: grid; grid-template-columns: 1fr auto; gap: var(--space-2); }
  dt { overflow-wrap: anywhere; color: var(--text-2); }
  dd { margin: 0; font-variant-numeric: tabular-nums; }
</style>
