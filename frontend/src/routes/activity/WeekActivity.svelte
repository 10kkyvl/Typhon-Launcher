<script lang="ts">
  import Artwork from '../../lib/components/Artwork.svelte';
  import BarChart from '../../lib/components/BarChart.svelte';
  import type { ChartBucket } from '../../lib/components/barChart';
  import Button from '../../lib/components/Button.svelte';
  import Card from '../../lib/components/Card.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import GameLink from '../../lib/components/GameLink.svelte';
  import StatTile from '../../lib/components/StatTile.svelte';
  import { coverOf } from '../../lib/profile/view';
  import type { WeekSummary } from '../../lib/profile/week';
  import { gameArt } from '../../lib/stores/metadata';
  import { navigate } from '../../lib/stores/router';
  import { playtime, shortDate, weekday } from '../../lib/utils/format';
  import { msg } from '../../lib/i18n';

  let { week }: { week: WeekSummary } = $props();

  const bars = $derived<ChartBucket[]>(
    week.days.map((day) => ({ key: day.date, label: shortDate(day.at), tick: weekday(day.at), value: day.seconds, current: day.today })),
  );

  const playedWords = (seconds: number) => (seconds > 0 ? playtime(seconds) : msg('transfers.activityWeekIdle'));

  let chosenDay = $state<string | null>(null);
</script>

<Card title={msg('transfers.activityWeekTitle')}>
  {#if week.totalSeconds === 0}
    <EmptyState size="inline" title={msg('transfers.activityWeekEmpty')} />
  {:else}
    <StatTile value={playtime(week.totalSeconds)} label={msg('transfers.activityWeekWindow')} />

    <!-- A narrow card: no axis, and a value over the chosen day's bar only; each bar names its day and
         time, in a hint on hover and focus too. -->
    <div class="chart">
      <BarChart
        label={msg('transfers.activityWeekTitle')}
        buckets={bars}
        format={playedWords}
        selectable
        bind:selected={chosenDay}
        values="selected"
        height="6.4rem"
      />
    </div>

    {#if week.games.length > 0}
      <!-- An archived game has no page: its title is plain text and its cover a picture only. -->
      <ul class="games">
        {#each week.games as item (item.game.id)}
          {@const id = item.game.archived ? null : item.game.id}
          <li class="row">
            <span class="cover">
              <GameLink {id} name={item.game.title} repeat>
                <Artwork src={coverOf(item.game, $gameArt)} alt="" label={item.game.title} ratio="3 / 4" radius="var(--radius-sm)" width={32} />
              </GameLink>
            </span>
            <span class="text">
              <span class="title"><GameLink {id} name={item.game.title} truncate /></span>
              <span class="sub">{playtime(item.seconds)}</span>
            </span>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}

  <div class="all">
    <Button block onclick={() => navigate('profile')}>{msg('social.viewAllActivity')}</Button>
  </div>
</Card>

<style>
  .chart {
    margin-top: var(--space-5);
  }

  .games {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: var(--space-4) 0 0;
    padding: var(--space-4) 0 0;
    border-top: 1px solid var(--border);
    list-style: none;
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-1) 0;
  }

  .cover {
    display: block;
    flex-shrink: 0;
    width: 3.2rem;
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
    font-weight: 500;
    line-height: 1.3;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sub {
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  .all {
    margin-top: var(--space-4);
  }
</style>
