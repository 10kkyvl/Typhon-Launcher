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
  import { deferredRows } from '../../lib/utils/visibleRows.svelte';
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

  const roving = createRoving({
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
  const deferred = deferredRows(() => element, () => ids, () => entries.length);
  $effect(() => {
    void ids;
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
  aria-labelledby={labelledby}
  class:switched
  onanimationend={endViewSwitch}
  bind:this={element}
  {@attach roving.attach}
  {@attach rowMenus((index) => entries[index]?.id)}
  {@attach noBrowserMenu}
>
  {#each entries as entry, index (entry.id)}
    <GameListRow
      id={entry.id}
      offscreen={deferred(index) && entry.id !== current && entry.id !== $gameMenu?.gameId}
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
  {/each}
</ul>

<style>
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
