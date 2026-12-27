<script lang="ts">
  import Artwork from '../../lib/components/Artwork.svelte';
  import Card from '../../lib/components/Card.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import Tooltip from '../../lib/components/Tooltip.svelte';
  import { openGameByIGDB } from '../../lib/social/openGame';
  import type { PopularGame } from '../../lib/social/popular';
  import { msg } from '../../lib/i18n';

  let { games }: { games: PopularGame[] } = $props();
</script>

<Card title={msg('transfers.activityPopularTitle')}>
  {#if games.length === 0}
    <EmptyState size="inline" title={msg('transfers.activityPopularEmpty')} />
  {:else}
    <div class="list">
      {#each games as item (item.game.igdbId)}
        <Tooltip text={item.names.join(', ')}>
        <button class="row" type="button" onclick={() => openGameByIGDB(item.game.igdbId, item.game.title)}>
          <span class="cover" aria-hidden="true">
            <Artwork src={item.game.coverUrl} alt="" label={item.game.title} ratio="3 / 4" radius="var(--radius-sm)" width={36} />
          </span>
          <span class="text">
            <span class="title">{item.game.title}</span>
            <span class="sub">
              {msg('transfers.activityPopularFriends', { count: item.count })}
              {#if item.playing > 0}
                <span class="now">· {msg('transfers.activityPopularPlayingNow', { count: item.playing })}</span>
              {/if}
            </span>
          </span>
        </button>
        </Tooltip>
      {/each}
    </div>
  {/if}
</Card>

<style>
  .list {
    display: flex;
    flex-direction: column;
    margin: 0 calc(var(--space-4) * -1);
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    width: 100%;
    padding: var(--space-2) var(--space-4);
    border-radius: var(--radius-md);
    text-align: left;
    transition: background var(--dur) var(--ease);
  }

  .row:hover {
    background: var(--hover);
  }

  .cover {
    display: block;
    flex-shrink: 0;
    width: 3.6rem;
    border-radius: var(--radius-sm);
    overflow: hidden;
  }

  .text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .title {
    font-size: var(--font-sm);
    font-weight: 600;
    line-height: 1.3;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sub {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .now {
    color: var(--accent-text);
  }
</style>
