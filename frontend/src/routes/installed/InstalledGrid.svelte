<script lang="ts">
  import { Ellipsis, Play, Square } from '@lucide/svelte';
  import { createRecycledList } from '../../lib/utils/recycledList.svelte';
  import Artwork from '../../lib/components/Artwork.svelte';
  import { GRID_CARD_MAX } from '../../lib/library/artWidth';
  import ConsoleTag from '../../lib/components/ConsoleTag.svelte';
  import GameLink from '../../lib/components/GameLink.svelte';
  import IconButton from '../../lib/components/IconButton.svelte';
  import SaveConflictBadge from '../../lib/components/SaveConflictBadge.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import type { LibraryGame } from '../../lib/services/library';
  import { runningGames } from '../../lib/stores/library';
  import { emulationPlatform, isEmulated } from '../../lib/library/emulation';
  import { missingImages } from '../../lib/stores/missingImages';
  import { isLaunchable } from '../../lib/library/external';
  import { gameArt } from '../../lib/stores/metadata';
  import { gameContextMenu, gameMenu, gameMenuButton } from '../../lib/stores/gameMenu';
  import { updatesByGame } from '../../lib/stores/updates';
  import { msg } from '../../lib/i18n';
  import { coverFor, play, sizeLabel, stop, updateLabel } from './installedGame';

  // The grid view: one cover per game with Play or Stop over it, one control that follows the game's
  // state, run through the page's `act` (busy until Go answers). `uid` is the page's id prefix: a
  // cover's button is described by its card's title through an id made from it.
  let {
    games,
    uid,
    busy,
    act,
  }: {
    games: LibraryGame[];
    uid: string;
    busy: (id: string) => boolean;
    act: (id: string, run: () => Promise<void>) => void;
  } = $props();

  // The game's menu, the one its right click opens, from a button for the pointer and the keyboard
  // (a Mac keyboard has no ContextMenu key). Its source is the card: focus goes to the next card when
  // a pick removes the game.
  const moreId = (id: string) => `${uid}-${id}-more`;
  const moreMenu = (id: string) => gameMenuButton(id, moreId(id), $gameMenu, (button) => button?.closest<HTMLElement>('[data-game-row]') ?? button);

  let results = $state<HTMLElement>();
  const windowed = $derived(games.length > 64);
  const view = createRecycledList({
    count: () => games.length,
    keyOf: (index) => games[index]?.id,
    indexOf: (id) => games.findIndex((game) => game.id === id),
    estimate: 290,
    memory: 'installed-grid',
    hold: () => $gameMenu?.source,
  });

  export function reveal(index: number) {
    return windowed ? view.reveal(index) : undefined;
  }
</script>

<div class="grid" bind:this={results} class:windowed {@attach windowed ? view.attach : undefined}
  style:height={windowed ? `${view.total}px` : undefined} style:--columns={view.columns}>
  {#snippet item(game: LibraryGame, index: number)}
    {@const running = $runningGames.has(game.id)}
    {@const update = $updatesByGame.get(game.id)?.availability}
    {@const updateText = updateLabel(update)}
    <div class="card" role="presentation" data-index={index} data-game-row={game.id} {@attach gameContextMenu(game.id)}>
      <div class="card-media">
        <div class="card-cover">
          <GameLink id={game.id} name={updateText ? `${game.title} — ${updateText}` : game.title}>
            <Artwork src={coverFor(game, $gameArt)} alt="" label={game.title} ratio="3 / 4" radius="var(--radius-md)" width={GRID_CARD_MAX} />
            {#if updateText}
              <span class="card-badge">
                <StatusBadge kind={update?.kind === 'update' ? 'warning' : 'neutral'} label={updateText} />
              </span>
            {/if}
          </GameLink>
        </div>
        {#if running || (isLaunchable(game) && !$missingImages.has(game.id))}
          <span class="card-play" class:running>
            <IconButton
              variant="primary"
              size="sm"
              label={running ? msg('games.installedStopButton') : msg('games.play')}
              aria-describedby="{uid}-{game.id}-title"
              busy={busy(game.id)}
              onclick={() => act(game.id, () => (running ? stop(game) : play(game)))}
            >
              {#if running}
                <Square size="1.2rem" strokeWidth={2} fill="currentColor" />
              {:else}
                <Play size="1.4rem" strokeWidth={2} fill="currentColor" />
              {/if}
            </IconButton>
          </span>
        {/if}
        <span class="card-more" class:open={$gameMenu?.trigger === moreId(game.id)}>
          <IconButton variant="secondary" size="sm" label={msg('games.installedMenuFor', { title: game.title })} {...moreMenu(game.id)}>
            <Ellipsis size="1.6rem" strokeWidth={1.8} />
          </IconButton>
        </span>
      </div>
      <div class="card-info">
        <span class="card-title" id="{uid}-{game.id}-title">{game.title}</span>
        <span class="card-meta">
          {#if isEmulated(game)}<ConsoleTag platform={emulationPlatform(game)} />{/if}
          {sizeLabel(game)}
          {#if $missingImages.has(game.id)}<StatusBadge kind="danger" label={msg('emul.imageMissing')} plain />{/if}
          <SaveConflictBadge gameId={game.id} plain wrap />
        </span>
      </div>
    </div>
  {/snippet}
  {#if windowed}
    <div data-probe></div>
    {#each view.rows as row (row.slot)}
      <div class="slot" data-slot={row.slot} style:top="{row.top}px">
        <div class="cells">
          {#each row.items as index}
            {@render item(games[index], index)}
          {/each}
        </div>
      </div>
    {/each}
  {:else}
    {#each games as game, index (game.id)}
      {@render item(game, index)}
    {/each}
  {/if}
</div>

<style>
  .windowed {
    position: relative;
    overflow-anchor: none;
  }

  .slot {
    position: absolute;
    inset-inline: 0;
  }

  [data-probe] {
    position: absolute;
    width: var(--card-min);
    height: 0;
  }

  .cells {
    display: grid;
    grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
    column-gap: inherit;
  }

  .slot {
    column-gap: inherit;
  }

  /* The steps below change --card-step; the cover size (stores/ui.ts) scales it. */
  .grid {
    --card-step: 16rem;
    --card-min: calc(var(--card-step) * var(--cover-scale, 1));
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(var(--card-min), 1fr));
    gap: var(--space-6) var(--space-5);
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    min-width: 0;
  }

  .card-media {
    position: relative;
    border-radius: var(--radius-md);
  }

  .card-cover {
    position: relative;
    display: block;
    width: 100%;
    border-radius: var(--radius-md);
    overflow: hidden;
  }

  .card-badge {
    position: absolute;
    top: 0.6rem;
    left: 0.6rem;
    display: flex;
    max-width: calc(100% - 1.2rem);
    overflow: hidden;
    transform-origin: left top;
    animation: badge-pop var(--dur-slow) var(--ease-spring) backwards;
  }

  @keyframes badge-pop {
    from {
      opacity: 0;
      transform: scale(0.6);
    }
  }

  .card-play {
    position: absolute;
    left: 1rem;
    bottom: 1rem;
    display: flex;
    opacity: 0;
    transition: opacity var(--dur) var(--ease);
  }

  .card-media:hover .card-play,
  .card-play:focus-within,
  .card-play.running {
    opacity: 1;
  }

  /* The bottom right, across from Play: the top left holds the update badge, which needs the cover's
     whole width at the least cover size. */
  .card-more {
    position: absolute;
    right: 1rem;
    bottom: 1rem;
    display: flex;
    opacity: 0;
    transition: opacity var(--dur) var(--ease);
  }

  .card-media:hover .card-more,
  .card-more:focus-within,
  .card-more.open {
    opacity: 1;
  }

  /* Touch, including a second pointer on a laptop: Play and the "…" show and take a tap
     from the start, or a tap would open the game's page under them. */
  @media (hover: none), (any-pointer: coarse) {
    .card-play,
    .card-more {
      opacity: 1;
      transform: none;
    }
  }

  .card-info {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
  }

  .card-title {
    font-size: var(--font-md);
    font-weight: 600;
    letter-spacing: var(--tracking-heading);
    line-height: 1.3;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  /* Wraps: a card is as narrow as 14.5rem times the least cover scale, and its badges are words. */
  .card-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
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
