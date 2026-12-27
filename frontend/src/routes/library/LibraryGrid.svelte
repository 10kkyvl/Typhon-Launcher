<script lang="ts">
  import GameCard, { type GameCardAction } from '../../lib/components/GameCard.svelte';
  import type { GameArt } from '../../lib/services/metadata';
  import { entryCover, type LibraryEntry } from '../../lib/library/entries';
  import { GRID_CARD_MAX } from '../../lib/library/artWidth';
  import { entryMeta, entrySubtitle } from './entryText';
  import { Ellipsis } from '@lucide/svelte';
  import { msg } from '../../lib/i18n';
  import { gameMenu } from '../../lib/stores/gameMenu';
  import { createRoving } from './roving';
  import { createRecycledList } from '../../lib/utils/recycledList.svelte';
  import { itemMenuButton, noBrowserMenu } from './itemMenu';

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
    actions: (entry: LibraryEntry) => GameCardAction[] | undefined;
    onplay: (id: string) => void;
    /** Id of the heading that names the list. */
    labelledby: string;
    /** The game that holds the list's Tab stop: the one the player was on last. */
    current?: string;
    /** The view has just changed to this one: it rises in once. */
    switched?: boolean;
    element?: HTMLElement;
  } = $props();

  // The native grid estimates distant covers with content-visibility. Switching it sooner
  // changes the scrollbar thumb before the first scroll.
  const windowed = $derived(entries.length > 64);
  const stop = $derived(Math.max(0, entries.findIndex((entry) => entry.id === current)));
  const view = createRecycledList({
    count: () => entries.length,
    keyOf: (index) => entries[index]?.id,
    indexOf: (id) => entries.findIndex((entry) => entry.id === id),
    estimate: 280,
    compactStart: true,
    memory: 'library-grid',
    hold: () => $gameMenu?.source,
    rovingIndex: () => stop,
    releaseSpare: true,
  });
  const roving = createRoving({
    windowed: () => windowed ? { count: entries.length, columns: view.columns, reveal: view.reveal } : undefined,
    layout: 'grid',
    idAt: (index) => entries[index]?.id,
    current: () => current,
    onmove: (id) => (current = id),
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

  const uid = $props.id();

  // A game's card ends on its menu's "…" after the page's own actions; a watched game has no menu.
  function cardActions(entry: LibraryEntry): GameCardAction[] | undefined {
    const own = actions(entry);
    if (entry.kind !== 'game') return own;
    const more: GameCardAction = {
      id: 'more',
      label: msg('games.installedMenuFor', { title: entry.title }),
      icon: Ellipsis,
      menu: itemMenuButton(entry.id, `${uid}-more-${entry.id}`, $gameMenu),
    };
    return [...(own ?? []), more];
  }
</script>

<ul
  class="grid"
  data-results
  data-windowed={windowed ? '' : undefined}
  {@attach windowed ? view.attach : undefined}
  style:height={windowed ? `${view.total}px` : undefined}
  style:--columns={view.columns}
  aria-labelledby={labelledby}
  class:switched
  onanimationend={endViewSwitch}
  bind:this={element}
  {@attach roving.attach}
  {@attach noBrowserMenu}
>
  {#snippet item(entry: LibraryEntry, index: number)}
    <li class="cell" data-index={windowed ? index : undefined} aria-posinset={windowed ? index + 1 : undefined}
      aria-setsize={windowed ? entries.length : undefined}>
      <GameCard
        id={entry.id}
        title={entry.title}
        cover={entryCover(entry, art)}
        coverFallback={entry.game?.cover}
        artWidth={GRID_CARD_MAX}
        artSeed={entry.catalogId ?? entry.id}
        favorite={entry.favorite}
        ambient
        titleFirst
        installed={entry.installed}
        running={running.has(entry.id)}
        launching={busy(entry.id)}
        source={entry.source}
        platform={entry.platform}
        meta={entry.kind === 'watched' ? entrySubtitle(entry) : entryMeta(entry)}
        actions={cardActions(entry)}
        onplay={entry.playable ? () => onplay(entry.id) : undefined}
      />
    </li>
  {/snippet}
  {#if windowed}
    <li data-probe aria-hidden="true"></li>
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
    display: grid;
    grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
    column-gap: inherit;
  }

  [data-probe] {
    position: absolute;
    width: var(--card-min);
    height: 0;
  }

  /* The narrowest a card gets: the columns and the space a card off screen keeps before it is drawn. The
     steps below change --card-step; the cover size (stores/ui.ts) scales it. */
  .grid {
    --card-step: 16rem;
    --card-min: calc(var(--card-step) * var(--cover-scale, 1));
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--card-min), 1fr));
    gap: var(--space-6) var(--space-5);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  /* A card far off screen is not laid out or painted (content-visibility); it keeps the height of a
     cover and two lines meanwhile. Containment clips a cell's paint at its padding box, so the cell
     reaches as far as the card draws on hover and focus: --shadow-lift (offset 1.2rem down, blur
     2.8rem, spread -0.8rem) reaches 2rem sideways, 3.2rem below and 0.8rem above, and the lift adds
     0.4rem above. The margins give that room back to the grid. */
  .cell {
    min-width: 0;
    padding: var(--space-3) var(--space-5) var(--space-8);
    margin: calc(-1 * var(--space-3)) calc(-1 * var(--space-5)) calc(-1 * var(--space-8));
    content-visibility: auto;
    contain-intrinsic-size: auto calc(var(--card-min) * 4 / 3 + 2 * var(--control-sm));
  }

  .grid.switched {
    animation: rise-in var(--dur-panel) var(--ease);
  }

  @media (min-width: 2200px) {
    .grid {
      --card-step: 18rem;
    }
  }

  /* On a page of 116rem and less (smaller cards): 1400 px and less at the default scale, by the page
     column (AppShell.svelte), so it follows the interface scale. */
  @container page (width <= 116rem) {
    .grid {
      --card-step: 14.5rem;
    }
  }
</style>
