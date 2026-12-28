<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity';
  import { Ellipsis, Heart, ThumbsDown, Undo2 } from '@lucide/svelte';
  import { mergeCatalogDisplay } from '../../lib/catalog/display';
  import Artwork from '../../lib/components/Artwork.svelte';
  import { GRID_CARD_MAX } from '../../lib/library/artWidth';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import GameCard, { type GameCardAction } from '../../lib/components/GameCard.svelte';
  import SaveConflictBadge from '../../lib/components/SaveConflictBadge.svelte';
  import IconButton from '../../lib/components/IconButton.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import { launchesInFlight, playGame, stopGame } from '../../lib/services/library';
  import { canPlay } from '../../lib/library/launch';
  import type { CatalogGame } from '../../lib/services/sources';
  import { gameMenu, gameMenuButton } from '../../lib/stores/gameMenu';
  import { focusableIn } from '../../lib/layers/focus';
  import { createRecycledList, type SharedPlace } from '../../lib/utils/recycledList.svelte';
  import { installedGames, libraryGames, runningGames } from '../../lib/stores/library';
  import { gameArt, gameInfo } from '../../lib/stores/metadata';
  import { navigate } from '../../lib/stores/router';
  import { toast } from '../../lib/stores/toasts';
  import { catalogView } from '../../lib/stores/ui';
  import { msg } from '../../lib/i18n';
  import { lateErrorText } from '../../lib/library/errors';
  import type { CatalogPageData } from './catalogPageData.svelte';
  import { ownersByCatalogGame } from '../../lib/catalog/catalogOwners';

  // The games of the loaded pages, as a grid of cards or a list of rows; while the first page loads, its
  // skeleton; with none, why. The view switch's animation is the page's. Only the rows near the
  // viewport are drawn, by a pool of row elements that show other games as the page scrolls
  // (lib/utils/recycledList.svelte.ts): the loaded pages stay in memory, the cards stay on the page.
  let { data, viewSwitched, endViewSwitch }: {
    data: CatalogPageData;
    viewSwitched: boolean;
    endViewSwitch: (event: AnimationEvent) => void;
  } = $props();

  // A card whose game menu is open stays bound to its game: the menu is placed beside it until it
  // scrolls away. The estimates (a card at its narrowest step with two lines under it, a row of the
  // list) only size the first render, before a row was measured.
  const menuSource = () => $gameMenu?.source;
  const keyOf = (index: number) => data.displayedItems[index]?.id;
  const indexOfGame = (id: string) => data.displayedItems.findIndex((game) => game.id === id);
  const count = () => data.displayedItems.length;
  // A switch of the view keeps the game at the viewport's top there.
  const place: SharedPlace = {};
  // A card costs its binding: a drag of the scrollbar's thumb draws grey cards in the rows it brings in
  // and binds them when it rests. A row of the list costs a tenth of that and keeps its games.
  const shared = { count, keyOf, indexOf: indexOfGame, hold: menuSource, place, initialBatchSize: 6 };
  const grid = createRecycledList({ ...shared, estimate: 380, memory: 'catalog-grid', placeholders: true });
  const list = createRecycledList({ ...shared, estimate: 60, columns: 1, memory: 'catalog-list' });

  /** Brings the game into view, mounting it first; the control focus goes to on it. */
  export function revealGame(id: string): HTMLElement | undefined {
    const index = indexOfGame(id);
    const cell = ($catalogView === 'grid' ? grid : list).reveal(index);
    return cell ? focusableIn(cell)[0] : undefined;
  }

  const installedByGame = $derived(ownersByCatalogGame($installedGames, data.pages.items));

  const playableIds = $derived(new Set($installedGames.filter(canPlay).map((game) => game.id)));

  const libraryByGame = $derived(ownersByCatalogGame($libraryGames, data.pages.items));

  const favoriteByLibraryId = $derived.by(() => {
    const map = new Map<string, boolean>();
    for (const game of $libraryGames) map.set(game.id, Boolean(game.favorite));
    return map;
  });

  function catalogMeta(game: CatalogGame) {
    const rating = game.rating != null && game.ratingCount != null && game.ratingCount > 0
      ? msg('games.catalogRating', { rating: Math.round(game.rating), count: game.ratingCount }) : '';
    return [game.developer, rating].filter(Boolean).join(' · ');
  }

  function listMeta(game: CatalogGame) { return [game.releaseYear, game.developer].filter(Boolean).join(" · "); }

  function cardActions(game: CatalogGame, title: string, libId: string | undefined, favorite: boolean): GameCardAction[] {
    const dismissed = data.isDismissed(game);
    const dismissAction: GameCardAction = {
      id: 'dismiss',
      label: dismissed ? msg('games.recommendationRestore') : msg('games.recommendationNotInterested'),
      icon: dismissed ? Undo2 : ThumbsDown,
      active: dismissed,
      pinned: dismissed,
      busy: data.saving(game.id),
      onclick: () => void data.dismiss(game, !dismissed),
    };
    if (!libId) return [dismissAction];
    const moreAction: GameCardAction = {
      id: 'more',
      label: msg('games.installedMenuFor', { title }),
      icon: Ellipsis,
      menu: gameMenuButton(libId, `catalog-more-${game.id}`, $gameMenu),
    };
    const favoriteAction: GameCardAction = {
      id: 'favorite',
      label: favorite ? msg('games.actionFavoriteRemove') : msg('games.actionFavoriteAdd'),
      icon: Heart,
      active: favorite,
      filled: favorite,
      pinned: favorite,
      quiet: true,
      onclick: (event) => {
        event.stopPropagation();
        data.toggleFavorite(libId, favorite);
      },
    };
    return [moreAction, dismissAction, favoriteAction];
  }

  const pressed = new SvelteSet<string>();
  const busy = (id: string) => pressed.has(id) || $launchesInFlight.has(id);

  async function toggleRun(libraryId: string, title: string) {
    if (busy(libraryId)) return;
    pressed.add(libraryId);
    const stopping = $runningGames.has(libraryId);
    try {
      if (stopping) await stopGame(libraryId);
      else await playGame(libraryId);
    } catch (err) {
      toast(lateErrorText(err, msg(stopping ? 'games.errorStopFailedFor' : 'games.errorPlayFailedFor', { title })), 'danger');
    } finally {
      pressed.delete(libraryId);
    }
  }
</script>

{#snippet installedStatus()}
  <StatusBadge kind="success" label={msg('games.gameInstalledWord')} plain />
{/snippet}

{#if data.pageFailed}
  <!-- Said by the notice above the list. -->
{:else if data.displayedItems.length === 0}
  {#if data.pages.loading || (data.hasMore && !data.pages.failed)}
    <Spinner label={msg('games.catalogLoadingLabel')} />
    <div class="catalog-skeleton" class:grid={$catalogView === 'grid'} class:loading-list={$catalogView !== 'grid'} aria-hidden="true">
      {#each Array(12) as _}
        <div class="loading-item">
          <div class="loading-skeleton loading-cover"></div>
          <div class="loading-copy">
            <div class="loading-skeleton loading-title"></div>
            <div class="loading-skeleton loading-meta"></div>
          </div>
        </div>
      {/each}
    </div>
  {:else if data.hasMore}
    <!-- The next page failed: said by the notice under the list. -->
  {:else if data.discoveryVisible && data.discovery.length > 0}
    <p class="muted" role="status">{msg('games.catalogAllInDiscovery')}</p>
  {:else if data.search.trim() || data.genre || data.platform || data.kind || data.compatOnly}
    <EmptyState level={2} title={msg('games.nothingFoundTitle')} description={msg('games.catalogNothingFoundDescription')} />
  {:else}
    <EmptyState level={2}
      title={msg('games.catalogEmptyTitle')}
      description={msg('games.catalogEmptyDescription')}
    />
  {/if}
{:else if $catalogView === 'grid'}
  <div class="grid windowed" class:switched={viewSwitched} onanimationend={endViewSwitch} {@attach grid.attach}
    style:height="{grid.total}px" style:--columns={grid.columns}>
    <div class="probe" data-probe aria-hidden="true"></div>
    {#each grid.rows as row (row.slot)}
      <div class="row" class:blank={row.placeholder} data-slot={row.slot} style:transform="translateY({row.top}px)" style:height="{row.height}px"><div class="row-body">
        {#each row.cards as index}
          {@const game = data.displayedItems[index]}
          {@const shown = mergeCatalogDisplay(game, $gameInfo[game.id])}
          {@const libId = libraryByGame.get(game.id)}
          {@const isFav = libId ? Boolean(favoriteByLibraryId.get(libId)) : false}
          {@const installedId = installedByGame.get(game.id) ?? ''}
          <div class="cell" data-index={row.placeholder ? undefined : index}>
            <GameCard
              id={game.id}
              libraryId={libId ?? ''}
              title={shown.title}
              cover={game.coverUrl || $gameArt[game.id]?.cover || ''}
              artWidth={GRID_CARD_MAX}
              installed={!!installedId}
              launching={busy(installedId)}
              running={$runningGames.has(installedId)}
              meta={catalogMeta(shown)}
              compat={data.compatRelevant ? data.pages.compatByGame[game.id] : undefined}
              actions={cardActions(game, shown.title, libId, isFav)}
              footer={installedId ? installedStatus : undefined}
              onplay={playableIds.has(installedId) ? () => toggleRun(installedId, shown.title) : undefined}
            />
          </div>
        {/each}
      </div>{#if row.placeholder}<div class="tiles" aria-hidden="true">
        {#each row.items as _}
          <div class="tile">
            <div class="tile-part loading-cover"></div>
            <div class="loading-copy">
              <div class="tile-part loading-title"></div>
              <div class="tile-part loading-meta"></div>
            </div>
          </div>
        {/each}
      </div>{/if}</div>
    {/each}
  </div>
{:else}
  <div class="list windowed" class:switched={viewSwitched} onanimationend={endViewSwitch} {@attach list.attach}
    style:height="{list.total}px">
    {#each list.rows as row (row.slot)}
      <div class="row" data-slot={row.slot} style:transform="translateY({row.top}px)" style:height="{row.height}px"><div class="row-body">
        {#each row.items as index}
          {@const game = data.displayedItems[index]}
          {@const shown = mergeCatalogDisplay(game, $gameInfo[game.id])}
          <div class="list-entry" class:ruled={index > 0} data-index={index}>
            <button
              class="list-row"
              onclick={() => navigate('game', { id: game.id })}
            >
              <div class="list-thumb" aria-hidden="true">
                <Artwork src={game.coverUrl || $gameArt[game.id]?.cover || ''} alt="" label={shown.title} radius="var(--radius-xs)" width={32} />
              </div>
              <span class="list-title">{shown.title}</span>
              <span class="list-meta">{listMeta(shown)}</span>
              <SaveConflictBadge gameId={libraryByGame.get(game.id) ?? ''} />
              {#if installedByGame.has(game.id)}
                <span class="list-meta right">{@render installedStatus()}</span>
              {/if}
            </button>
            <span class="list-action" class:pinned={data.isDismissed(game)}>
              <IconButton once label={data.isDismissed(game) ? msg('games.recommendationRestore') : msg('games.recommendationNotInterested')}
                lit={data.isDismissed(game)} busy={data.saving(game.id)} onclick={() => void data.dismiss(game, !data.isDismissed(game))}>
                {#if data.isDismissed(game)}<Undo2 size="1.4rem" />{:else}<ThumbsDown size="1.4rem" />{/if}
              </IconButton>
            </span>
          </div>
        {/each}
      </div></div>
    {/each}
  </div>
{/if}

<style>
  .list-entry { display: flex; align-items: center; }
  .list-entry .list-row { flex: 1; min-width: 0; }
  .list-action { display: inline-flex; opacity: 0; pointer-events: none; transition: opacity var(--dur) var(--ease); }
  .list-entry:hover .list-action, .list-entry:focus-within .list-action, .list-action.pinned { opacity: 1; pointer-events: auto; }
  /* Touch, including a second pointer on a laptop: the row's action shows and takes a tap from the start. */
  @media (hover: none), (any-pointer: coarse) { .list-action { opacity: 1; pointer-events: auto; } }

  .catalog-skeleton { margin-top: var(--space-4); }
  /* The first page's skeleton, still: a placeholder row lasts a drag, and a row bound anew starts no
     animation. Before the shapes below, which round the cover wider. */
  .tile-part { background: var(--surface-3); border-radius: var(--radius-sm); }
  .loading-item { min-width: 0; }
  .loading-cover { aspect-ratio: 3 / 4; border-radius: var(--radius-md); }
  .loading-copy { margin-top: 0.9rem; }
  .loading-title { height: 1.6rem; width: 75%; }
  .loading-meta { height: 1.2rem; width: 45%; margin-top: 0.6rem; }
  .loading-list { display: grid; gap: var(--space-3); }
  .loading-list .loading-item { display: flex; align-items: center; gap: var(--space-3); }
  .loading-list .loading-cover { width: 5rem; flex-shrink: 0; }
  .loading-list .loading-copy { width: min(32rem, 60%); margin-top: 0; }

  .cell {
    min-width: 0;
  }

  /* The rows are placed by the window (recycledList.svelte.ts), each out of flow at its row's offset:
     a row showing other games lays out itself, not the list. */
  .windowed {
    position: relative;
  }

  .grid.windowed {
    display: block;
  }

  /* Sized by the window and laid out on its own: games bound into it lay out this row alone. Not
     painted apart: a raised cover and its shadow reach past it. */
  .row {
    position: absolute;
    top: 0;
    left: 0;
    width: 100%;
    contain: size layout style;
  }

  .grid .row-body,
  .tiles {
    display: grid;
    grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
    column-gap: var(--space-5);
  }

  /* A row brought in by a drag: its cards still show the games they showed, under the placeholders
     laid over them in the same columns. */
  .row.blank .row-body {
    visibility: hidden;
  }

  .tiles {
    position: absolute;
    top: 0;
    left: 0;
    width: 100%;
    pointer-events: none;
  }

  .tile {
    min-width: 0;
  }

  /* One column at its narrowest: the window counts the columns by it. */
  .probe {
    position: absolute;
    top: 0;
    left: 0;
    width: var(--card-min);
    height: 0;
    visibility: hidden;
    pointer-events: none;
  }

  /* The scroll position is held still by the window; the browser's own anchoring would move it a
     second time. */
  .grid,
  .list {
    overflow-anchor: none;
  }

  /* The steps below change --card-step; the cover size (stores/ui.ts) scales it. */
  .grid {
    --card-step: 16rem;
    --card-min: calc(var(--card-step) * var(--cover-scale, 1));
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--card-min), 1fr));
    gap: var(--space-6) var(--space-5);
  }

  .grid:not(.catalog-skeleton),
  .list {
    animation: media-in var(--dur-panel) var(--ease);
  }

  .grid.switched:not(.catalog-skeleton),
  .list.switched {
    animation: rise-in var(--dur-panel) var(--ease);
  }

  .list {
    display: flex;
    flex-direction: column;
  }

  .list-row {
    display: flex;
    align-items: center;
    gap: var(--space-4);
    padding: 0.8rem;
    border-radius: var(--radius-md);
    text-align: left;
    transition: background var(--dur) var(--ease);
  }

  /* By its place in the whole list, not among the mounted rows: a row keeps its height wherever the
     window starts. */
  .list-entry.ruled {
    border-top: 1px solid var(--border);
  }

  .list-row:hover {
    background: var(--hover);
  }

  .list-thumb {
    width: 3.2rem;
    height: 4.2rem;
    flex-shrink: 0;
    border-radius: var(--radius-xs);
    overflow: hidden;
  }

  .list-title {
    flex: 1;
    min-width: 0;
    font-size: var(--font-md);
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .list-meta {
    font-size: var(--font-sm);
    color: var(--text-3);
    white-space: nowrap;
  }

  .list-meta.right {
    min-width: 10rem;
    text-align: right;
  }

  .muted {
    font-size: var(--font-sm);
    color: var(--text-3);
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
