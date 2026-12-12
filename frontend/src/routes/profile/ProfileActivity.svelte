<script lang="ts">
  import { Gamepad2 } from '@lucide/svelte';
  import Card from '../../lib/components/Card.svelte';
  import TextLink from '../../lib/components/TextLink.svelte';
  import type { ActivityDay } from '../../lib/services/profile';
  import { dayLabel } from '../../lib/profile/view';
  import { navigate } from '../../lib/stores/router';
  import { playtime } from '../../lib/utils/format';
  import { msg } from '../../lib/i18n';
  import HiddenBadge from './HiddenBadge.svelte';

  let { days, hidden }: { days: ActivityDay[]; hidden: boolean } = $props();

  const rows = $derived(
    days.flatMap((day) => day.entries.map((entry) => ({ date: day.date, entry }))),
  );
</script>

{#snippet content(row: (typeof rows)[number])}
  <span class="icon"><Gamepad2 size="1.7rem" strokeWidth={1.8} /></span>
  <span class="text">
    <span class="title">{row.entry.game.title}</span>
    <span class="sub">{msg('social.playedFor', { value: playtime(row.entry.seconds) })}</span>
    {#if row.entry.game.archived}<span class="sub">{msg('diskusage.leftLibrary')}</span>{/if}
  </span>
  <span class="when">{dayLabel(row.date)}</span>
{/snippet}

{#if rows.length > 0}
  <Card title={msg('social.recentActivityTitle')}>
    {#snippet action()}
      {#if hidden}<HiddenBadge />{/if}
    {/snippet}
    <ul class="list">
      {#each rows as row (`${row.date}:${row.entry.game.id}`)}
        <li>
          <!-- A game gone from the library has no page: its row is no control, and says so. -->
          {#if row.entry.game.archived}
            <div class="row">{@render content(row)}</div>
          {:else}
            <button class="row" type="button" onclick={() => navigate('game', { id: row.entry.game.id })}>{@render content(row)}</button>
          {/if}
        </li>
      {/each}
    </ul>
    <p class="all"><TextLink onclick={() => navigate('history')}>{msg('social.viewAllActivity')}</TextLink></p>
  </Card>
{/if}

<style>
  .list {
    list-style: none;
    display: flex;
    flex-direction: column;
  }

  .list li + li .row {
    border-top: 1px solid var(--border);
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    width: 100%;
    padding: var(--space-2);
    margin: 0 calc(-1 * var(--space-3));
    background: none;
    border: 0;
    border-radius: var(--radius-md);
    color: inherit;
    font: inherit;
    text-align: left;
  }

  button.row {
    cursor: pointer;
    transition: background var(--dur) var(--ease);
  }

  button.row:hover {
    background: var(--hover);
  }

  .icon {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 3.6rem;
    height: 3.6rem;
    flex-shrink: 0;
    border-radius: var(--radius-md);
    background: var(--surface-3);
    color: var(--text-2);
  }

  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .title {
    font-size: var(--font-sm);
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .sub {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .when {
    flex-shrink: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: nowrap;
  }

  .all {
    margin-top: var(--space-4);
    font-size: var(--font-sm);
    text-align: center;
  }
</style>
