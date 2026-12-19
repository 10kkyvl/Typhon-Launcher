<script lang="ts">
  import Artwork from '../../lib/components/Artwork.svelte';
  import type { GameCard } from '../../lib/services/social';
  import { openGameByIGDB } from '../../lib/social/openGame';

  let { game, meta, detail = '', tag = '' }: { game: GameCard; meta: string; detail?: string; tag?: string } = $props();
</script>

<button class="row" type="button" onclick={() => openGameByIGDB(game.igdbId, game.title)}>
  <span class="thumb" aria-hidden="true">
    <Artwork src={game.coverUrl} alt="" label={game.title} ratio="3 / 4" width={32} />
  </span>
  <span class="text">
    <span class="title">{game.title}</span>
    {#if detail}<span class="detail">{detail}</span>{/if}
    {#if tag}<span class="tag">{tag}</span>{/if}
  </span>
  <span class="meta">{meta}</span>
</button>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    width: 100%;
    padding: var(--space-2);
    border: 0;
    border-radius: var(--radius-md);
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    transition: background var(--dur) var(--ease);
  }

  .row:hover {
    background: var(--hover);
  }

  .thumb {
    display: block;
    width: 3.2rem;
    height: 4.2rem;
    flex-shrink: 0;
    border-radius: var(--radius-xs);
    overflow: hidden;
  }

  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .detail {
    font-size: var(--font-xs);
    color: var(--text-2);
  }

  .tag {
    font-size: var(--font-xs);
    color: var(--accent-text);
  }

  .title {
    font-size: var(--font-md);
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .meta {
    flex-shrink: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
  }
</style>
