<script lang="ts">
  import ConsoleTag from '../../lib/components/ConsoleTag.svelte';
  import GameListRow, { type GameListRowAction } from '../../lib/components/GameListRow.svelte';
  import SourceBadge from '../../lib/components/SourceBadge.svelte';
  import type { GameArt } from '../../lib/services/metadata';
  import { msg } from '../../lib/i18n';
  import { gameMenu } from '../../lib/stores/gameMenu';
  import { navigate } from '../../lib/stores/router';
  import { bytesSize } from '../../lib/utils/format';
  import { entryCover, type LibraryEntry } from '../../lib/library/entries';
  import { rowDetails } from './entryText';
  import { createRoving } from './roving';
  import { createRecycledList, FULL_GAME_LIST_LIMIT } from '../../lib/utils/recycledList.svelte';
  import { itemMenuButton, noBrowserMenu, rowMenus } from './itemMenu';

  let {
    entries,
    art,
    running,
    busy,
    actions,
    onplay,
    labelledby,
    current = $bindable(),
    switched = $bindable(false),
    element = $bindable(),
  }: {
    entries: readonly LibraryEntry[];
    art: Readonly<Record<string, GameArt>>;
    running: ReadonlySet<string>;
    /** A launch or a stop of the game waits on Go. */
    busy: (id: string) => boolean;
    /** The page's own actions on a row (Unwatch on a watched game). */
    actions: (entry: LibraryEntry) => GameListRowAction[] | undefined;
    /** Plays the game, or stops it while it runs. */
    onplay: (id: string) => void;
    /** Id of the heading that names the list. */
    labelledby: string;
    /** The game that holds the list's Tab stop: the one the player was on last. */
    current?: string;
    /** The view has just changed to this one: it rises in once. */
    switched?: boolean;
    element?: HTMLElement;
  } = $props();

  const windowed = $derived(entries.length > FULL_GAME_LIST_LIMIT);
  const stop = $derived(Math.max(0, entries.findIndex((entry) => entry.id === current)));
  const view = createRecycledList({
    count: () => entries.length,
    keyOf: (index) => entries[index]?.id,
    indexOf: (id) => entries.findIndex((entry) => entry.id === id),
    estimate: 64,
    columns: 1,
    compactStart: true,
    memory: 'library-list',
    hold: () => $gameMenu?.source,
    rovingIndex: () => stop,
    releaseSpare: true,
  });
  const roving = createRoving({
    windowed: () => windowed ? { count: entries.length, columns: view.columns, reveal: view.reveal } : undefined,
    layout: 'list',
    idAt: (index) => entries[index]?.id,
    current: () => current,
    onmove: (id) => (current = id),
    // As the card's own key: a running game is not launched again (Play would stop it); a launch or a
    // stop in flight is the page's toggleRun to refuse.
    onlaunch: (id) => {
      const entry = entries.find((one) => one.id === id);
      if (entry?.playable && !running.has(id)) onplay(id);
    },
  });

  // The Tab order changes with the list's games and the current one, not with an update of a game
  // (a tick, new art); controls a game gains or loses are caught by the roving list itself.
  const ids = $derived(entries.map((entry) => entry.id).join('\n'));
  $effect(() => {
    void ids;
    void view.rows;
    void current;
    roving.refresh();
  });

  function endViewSwitch(event: AnimationEvent) {
    if (event.target === event.currentTarget) switched = false;
  }

  const open = (id: string) => navigate('game', { id });

  const uid = $props.id();
</script>

<ul
  class="list"
  data-results
  data-windowed={windowed ? '' : undefined}
  {@attach windowed ? view.attach : undefined}
  style:height={windowed ? `${view.total}px` : undefined}
  aria-labelledby={labelledby}
  class:switched
  onanimationend={endViewSwitch}
  bind:this={element}
  {@attach roving.attach}
  {@attach rowMenus((index) => entries[index]?.id)}
  {@attach noBrowserMenu}
>
  {#snippet item(entry: LibraryEntry, index: number)}
    <GameListRow
      position={windowed ? { index, count: entries.length } : undefined}
      id={entry.id}
      title={entry.title}
      cover={entryCover(entry, art)}
      coverFallback={entry.game?.cover}
      artSeed={entry.catalogId ?? entry.id}
      details={rowDetails(entry)}
      size={entry.sizeBytes > 0 ? bytesSize(entry.sizeBytes) : ''}
      running={running.has(entry.id)}
      launching={busy(entry.id)}
      favorite={entry.favorite}
      actions={actions(entry)}
      titleTone="plain"
      ambient
      lazy
      onopen={open}
      onplay={entry.playable ? onplay : undefined}
      onstop={entry.playable ? onplay : undefined}
      menu={entry.kind === 'game'
        ? { ...itemMenuButton(entry.id, `${uid}-more-${entry.id}`, $gameMenu), label: msg('games.installedMenuFor', { title: entry.title }) }
        : undefined}
    >
      {#snippet marks()}
        {#if entry.platform}
          <ConsoleTag platform={entry.platform} />
        {:else if entry.source}
          <SourceBadge source={entry.source} />
        {/if}
      {/snippet}
    </GameListRow>
  {/snippet}
  {#if windowed}
    {#each view.rows as row (row.slot)}
      <li class="slot" role="presentation" data-slot={row.slot} style:top="{row.top}px">
        <ul class="cells" role="presentation">
          {#each row.items as index}
            {@render item(entries[index], index)}
          {/each}
        </ul>
      </li>
    {/each}
  {:else}
    {#each entries as entry, index (entry.id)}
      {@render item(entry, index)}
    {/each}
  {/if}
</ul>

<style>
  [data-windowed] {
    position: relative;
    overflow-anchor: none;
  }

  .slot {
    position: absolute;
    inset-inline: 0;
    column-gap: inherit;
  }

  .cells {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .list.switched {
    animation: rise-in var(--dur-panel) var(--ease);
  }
</style>
