<script lang="ts">
  import { Trophy } from '@lucide/svelte';
  import { untrack } from 'svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import GameLink from '../../lib/components/GameLink.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import SectionHeader from '../../lib/components/SectionHeader.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import { recentUnlocks, type RecentUnlock } from '../../lib/services/achievements';
  import { gameTitle } from '../../lib/stats/summary';
  import { achievementsStamp } from '../../lib/stores/achievements';
  import { libraryGames } from '../../lib/stores/library';
  import { relativeDate } from '../../lib/utils/format';
  import { actionErrorText } from '../../lib/library/errors';
  import { errorCode, msg } from '../../lib/i18n';

  let { compact = false }: { compact?: boolean } = $props();
  const limit = $derived(compact ? 3 : 8);

  const uid = $props.id();

  let items = $state<RecentUnlock[] | null>(null);
  let loading = $state(true);
  let failure = $state('');
  let retrying = $state(false);
  let list = $state<HTMLElement>();
  let requestId = 0;

  const libraryById = $derived(new Map($libraryGames.map((game) => [game.id, game])));
  // Any unlock of any game: the stamps only grow.
  const unlocked = $derived(Object.values($achievementsStamp).reduce((sum, count) => sum + count, 0));

  async function load() {
    const id = ++requestId;
    loading = true;
    try {
      const next = await recentUnlocks(limit);
      if (id !== requestId) return;
      items = next;
      failure = '';
    } catch (err) {
      if (id !== requestId) return;
      failure = errorCode(err) === 'achievements.store_broken'
        ? msg('stats.unlocksUnreadable')
        : actionErrorText(err, msg('stats.unlocksError'));
    } finally {
      if (id === requestId) loading = false;
    }
  }

  $effect(() => {
    void unlocked;
    untrack(() => void load());
  });

  async function retry(): Promise<boolean> {
    await load();
    return failure === '';
  }

  const titleOf = (item: RecentUnlock) => gameTitle(item.title, libraryById.get(item.gameId)?.title, msg('stats.deletedGame'));
</script>

{#if !compact || items?.length || failure || retrying}
<section aria-labelledby="{uid}-unlocks" data-testid="stats-unlocks">
  <SectionHeader level={compact ? 3 : 2} id="{uid}-unlocks" title={msg('stats.unlocksTitle')} />
  {#if (failure || retrying) && !items}
    <Notice tone="danger" bind:retrying retry={{ label: msg('stats.retry'), run: retry, within: () => list }}>
      {failure || msg('stats.unlocksError')}
    </Notice>
  {:else if !items}
    <Spinner label={msg('stats.unlocksLoading')} />
  {:else}
    {#if failure}
      <div class="note"><Notice tone="danger">{failure}</Notice></div>
    {/if}
    {#if items.length === 0}
      <EmptyState size="inline" title={msg('stats.unlocksEmpty')} />
    {:else}
      <ul class="unlocks" class:stale={loading} bind:this={list}>
        {#each items as item (`${item.gameId}/${item.key}`)}
          {@const game = libraryById.get(item.gameId)}
          <li class="unlock">
            <span class="badge" aria-hidden="true">
              {#if item.icon}
                <img src={item.icon} alt="" loading="lazy" decoding="async" draggable="false" />
              {:else}
                <Trophy size="2rem" strokeWidth={1.8} />
              {/if}
            </span>
            <span class="text">
              <span class="name" class:unnamed={!item.name}>{item.name || msg('stats.unlockUnnamed')}</span>
              <span class="meta">
                <span class="game"><GameLink id={game ? game.id : null} name={titleOf(item)} truncate /></span>
                <span class="when">· {relativeDate(item.unlockedAt)}</span>
              </span>
            </span>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>
{/if}

<style>
  .note {
    margin-bottom: var(--space-3);
  }

  .unlocks {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
    transition: opacity var(--dur) var(--ease);
  }

  .unlocks.stale {
    opacity: 0.6;
  }

  .unlock {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
    padding: var(--space-1) var(--space-3);
  }

  .badge {
    display: grid;
    flex: none;
    place-items: center;
    width: 4rem;
    height: 4rem;
    overflow: hidden;
    border-radius: var(--radius-sm);
    background: var(--surface-3);
    color: var(--text-2);
  }

  .badge img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .text {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .name {
    overflow: hidden;
    font-size: var(--font-sm);
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name.unnamed {
    color: var(--text-3);
    font-weight: 400;
  }

  .meta {
    display: flex;
    align-items: baseline;
    gap: var(--space-1);
    min-width: 0;
    color: var(--text-2);
    font-size: var(--font-xs);
    white-space: nowrap;
  }

  .game {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .when {
    flex: none;
  }
</style>
