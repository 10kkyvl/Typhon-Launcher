<script lang="ts">
  import { untrack } from 'svelte';
  import Artwork from '../../lib/components/Artwork.svelte';
  import Button from '../../lib/components/Button.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import GameLink from '../../lib/components/GameLink.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import SectionHeader from '../../lib/components/SectionHeader.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import { coverOf } from '../../lib/profile/view';
  import { getSessions, type SessionList, type StatsPeriod } from '../../lib/services/playlog';
  import { SESSIONS_PAGE, sessionDays } from '../../lib/stats/sessions';
  import { gameTitle } from '../../lib/stats/summary';
  import { libraryGames } from '../../lib/stores/library';
  import { gameArt, loadArt } from '../../lib/stores/metadata';
  import { focusableIn } from '../../lib/layers/focus';
  import { focusHandOff } from '../../lib/utils/focusHandOff';
  import { clockTime, playtime } from '../../lib/utils/format';
  import { actionErrorText } from '../../lib/library/errors';
  import { locale, msg } from '../../lib/i18n';

  /**
   * The sessions of the page's period, newest first, grouped by day, a portion at a time. `recorded`
   * changes when a session has been recorded: the list is read again in place.
   */
  let { period, recorded = 0 }: { period: StatsPeriod; recorded?: number } = $props();

  const uid = $props.id();

  let data = $state<SessionList | null>(null);
  let loading = $state(true);
  let failure = $state('');
  let retrying = $state(false);
  let shown = $state(SESSIONS_PAGE);
  let list = $state<HTMLElement>();
  let requestId = 0;
  let loadedPeriod: StatsPeriod | null = null;

  const libraryById = $derived(new Map($libraryGames.map((game) => [game.id, game])));
  const days = $derived(data ? sessionDays(data.sessions, shown) : []);
  const more = $derived(data ? data.sessions.length > shown : false);
  const dayFormat = $derived(new Intl.DateTimeFormat($locale, { weekday: 'long', day: 'numeric', month: 'long' }));

  async function load(target: StatsPeriod) {
    const id = ++requestId;
    loading = true;
    try {
      const next = await getSessions(target);
      if (id !== requestId) return;
      data = next;
      failure = '';
    } catch (err) {
      if (id !== requestId) return;
      failure = actionErrorText(err, msg('stats.sessionsError'));
    } finally {
      if (id === requestId) loading = false;
    }
  }

  // A new period starts from its first portion with nothing of the old one on screen; a recorded
  // session reads the same period again and keeps what is shown until the answer.
  $effect(() => {
    const target = period;
    void recorded;
    untrack(() => {
      if (target !== loadedPeriod) {
        loadedPeriod = target;
        data = null;
        failure = '';
        shown = SESSIONS_PAGE;
      }
      void load(target);
    });
  });

  $effect(() => {
    const ids = days
      .flatMap((day) => day.rows)
      .map((row) => libraryById.get(row.session.gameId)?.canonicalGameId)
      .filter((id): id is string => Boolean(id));
    if (ids.length > 0) void loadArt([...new Set(ids)]);
  });

  async function retry(): Promise<boolean> {
    await load(period);
    return failure === '';
  }

  // "Show more" stays while rows remain, and keeps the focus; the last portion takes it away, and the
  // focus it held goes to the first link that portion brought. A game gone from the library has no
  // link: with none in the new rows the section's heading takes the focus, keeping it in the section.
  function showMore() {
    const from = shown;
    const hand = focusHandOff();
    shown += SESSIONS_PAGE;
    void hand(() => {
      const rows = [...(list?.querySelectorAll<HTMLElement>('[data-row]') ?? [])].filter((row) => Number(row.dataset.row) >= from);
      return rows.flatMap((row) => focusableIn(row))[0] ?? document.getElementById(`${uid}-sessions`);
    });
  }

  const titleOf = (gameId: string, title: string) => gameTitle(title, libraryById.get(gameId)?.title, msg('stats.deletedGame'));
</script>

<section aria-labelledby="{uid}-sessions" data-testid="stats-sessions">
  <SectionHeader id="{uid}-sessions" title={msg('stats.sessionsTitle')} count={data?.count} />
  {#if (failure || retrying) && !data}
    <Notice tone="danger" bind:retrying retry={{ label: msg('stats.retry'), run: retry, within: () => list }}>
      {failure || msg('stats.sessionsError')}
    </Notice>
  {:else if !data}
    <Spinner label={msg('stats.sessionsLoading')} />
  {:else}
    {#if failure}
      <div class="note"><Notice tone="danger">{failure}</Notice></div>
    {/if}
    {#if data.olderNotKept}
      <p class="kept">{msg('stats.sessionsOlderNotKept')}</p>
    {/if}
    {#if data.sessions.length === 0 && data.count === 0}
      <EmptyState size="inline" title={msg('stats.sessionsEmpty')} />
    {:else}
      <div class="days" class:stale={loading} bind:this={list}>
        {#each days as day (day.date)}
          {@const label = day.at ? dayFormat.format(day.at) : day.date}
          <div class="day">
            <h3 id="{uid}-{day.date}" class="day-head">
              <span class="sr-only">{msg('stats.sessionsDayLabel', { day: label, time: playtime(day.seconds) })}</span>
              <span class="day-name" aria-hidden="true">{label}</span>
              <span class="day-total" aria-hidden="true">{playtime(day.seconds)}</span>
            </h3>
            <ul aria-labelledby="{uid}-{day.date}">
              {#each day.rows as { index, session } (index)}
                {@const game = libraryById.get(session.gameId)}
                {@const title = titleOf(session.gameId, session.title)}
                <li class="session" data-row={index}>
                  <span class="cover">
                    {#if game}
                      <GameLink id={game.id} name={title} repeat>
                        <Artwork src={coverOf({ ...game, status: game.status ?? '' }, $gameArt)} alt="" label={game.title} ratio="3 / 4" radius="var(--radius-sm)" width={40} />
                      </GameLink>
                    {/if}
                  </span>
                  <span class="title"><GameLink id={game ? game.id : null} name={title} truncate /></span>
                  <span class="time">
                    {msg('stats.sessionTime', { start: clockTime(new Date(session.startedAt)), end: clockTime(new Date(session.endedAt)) })}
                  </span>
                  <span class="length">{playtime(session.seconds)}</span>
                </li>
              {/each}
            </ul>
          </div>
        {/each}
      </div>
      {#if more}
        <div class="more"><Button onclick={showMore}>{msg('stats.sessionsMore')}</Button></div>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .note {
    margin-bottom: var(--space-3);
  }

  .kept {
    margin: 0 0 var(--space-3);
    color: var(--text-3);
    font-size: var(--font-xs);
  }

  .days {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
    transition: opacity var(--dur) var(--ease);
  }

  .days.stale {
    opacity: 0.6;
  }

  .day-head {
    display: flex;
    justify-content: space-between;
    gap: var(--space-3);
    margin-bottom: var(--space-1);
    padding: 0 var(--space-3) var(--space-2);
    color: var(--text-2);
    font-size: var(--font-sm);
    font-weight: 600;
  }

  .day-name::first-letter {
    text-transform: uppercase;
  }

  .day-total {
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }

  ul {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .session {
    display: grid;
    grid-template-columns: 4rem minmax(0, 1fr) auto auto;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-1) var(--space-3);
  }

  .cover {
    display: block;
    width: 4rem;
    min-height: 5.3rem;
    border-radius: var(--radius-sm);
    background: var(--surface-3);
    overflow: hidden;
  }

  .title {
    min-width: 0;
    overflow: hidden;
    font-size: var(--font-sm);
    font-weight: 500;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .time,
  .length {
    font-size: var(--font-sm);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .time {
    color: var(--text-2);
  }

  .length {
    min-width: 6rem;
    text-align: right;
  }

  .more {
    margin-top: var(--space-3);
  }
</style>
