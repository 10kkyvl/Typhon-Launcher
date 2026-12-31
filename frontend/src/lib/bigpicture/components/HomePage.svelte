<script lang="ts">
  import { untrack } from 'svelte';
  import { Clock, Gamepad2, Play, Square, Star } from '@lucide/svelte';
  import { buildShelves, resolveSelection, type ShelfID } from '../library';
  import type { BigPictureCommand } from '../input';
  import { focusControl } from '../navigation';
  import { collections } from '../../stores/collections';
  import { libraryGenres, requestLibraryGenres } from '../../stores/genres';
  import { libraryGames, runningGames, stoppedSinceList } from '../../stores/library';
  import { gameArt, requestArt } from '../../stores/metadata';
  import { playtime } from '../../utils/format';
  import { locale, t } from '../../i18n';
  import { actionErrorText } from '../../library/errors';
  import { stopGame } from '../../services/library';
  import GenreNotice from '../../components/GenreNotice.svelte';
  import SaveConflictBadge from '../../components/SaveConflictBadge.svelte';
  import Artwork from '../../components/Artwork.svelte';
  let { ongame, oncatalog, onlaunch }: { ongame: (id: string) => void; oncatalog: () => void; onlaunch: (id: string) => Promise<boolean> } = $props();
  let root: HTMLElement;
  let selectedId = $state('');
  let lastCard = '';
  let busy = $state(false);
  let stopping = $state(false);
  let failure = $state('');
  const shelves = $derived(buildShelves($libraryGames, { collections: $collections, genres: $libraryGenres, stopped: $stoppedSinceList }, $locale));
  const selected = $derived(resolveSelection(shelves, selectedId));
  const art = $derived(selected?.canonicalGameId ? $gameArt[selected.canonicalGameId] : undefined);
  const running = $derived(selected ? $runningGames.has(selected.id) : false);
  function shelfTitle(id: ShelfID): string {
    if (id === 'recent') return $t('bp.recent');
    if (id === 'favorites') return $t('bp.favorites');
    if (id === 'installed') return $t('bp.installed');
    return $collections.find((collection) => `collection:${collection.id}` === id)?.name ?? '';
  }

  // Stop does what it says, as the desktop library's toggle: no detour through the game page.
  async function play() {
    if (!selected || busy) return;
    const id = selected.id;
    const stop = running;
    busy = true; stopping = stop; failure = '';
    try { if (stop) await stopGame(id); else await onlaunch(id); }
    catch (error) { failure = actionErrorText(error, $t(stop ? 'games.errorStopFailed' : 'games.errorPlayFailed')); }
    // Play stays mounted and focusable while busy. A late answer must not pull the player back to it.
    finally { busy = false; stopping = false; }
  }
  export function handleCommand(command: BigPictureCommand): boolean {
    if (command !== 'next' && command !== 'previous') return false;
    const index = shelves.findIndex((shelf) => lastCard.startsWith(`${shelf.id}:`));
    const next = shelves[(Math.max(index, 0) + (command === 'next' ? 1 : -1) + shelves.length) % shelves.length];
    if (next) focusControl([...root.querySelectorAll<HTMLButtonElement>('[data-game-id]')].find((node) => node.dataset.bpFocus === `${next.id}:${next.games[0].id}`));
    return true;
  }
  const genreIds = $derived($libraryGames.map((game) => game.canonicalGameId ?? ''));
  $effect(() => { void requestLibraryGenres(genreIds); });
  $effect(() => { const ids = shelves.flatMap((shelf) => shelf.games.map((game) => game.canonicalGameId ?? '')); untrack(() => requestArt(ids)); });
</script>

<div class="home" bind:this={root}>
  <div class="backdrop" aria-hidden="true">{#if art?.hero || art?.cover || selected?.cover}<Artwork src={art?.hero || art?.cover || selected?.cover || ''} />{/if}</div>
  {#if selected}
    <section class="hero" aria-label={selected.title}>
      <div class="eyebrow"><span class="dot"></span>{running ? $t('bp.running') : $t('bp.library')}</div>
      <h1>{selected.title}</h1>
      <div class="hero-meta">
        {#if selected.playtimeSeconds > 0}<span><Clock size="20" />{playtime(selected.playtimeSeconds)}</span>{/if}
        {#if selected.favorite}<span><Star size="20" />{$t('bp.favorites')}</span>{/if}
        {#if selected.version}<span>{selected.version}</span>{/if}
      </div>
      <div class="bp-actions">
        <button data-bp-focus="home-play" data-bp-row="hero" class="bp-button bp-primary" aria-busy={busy || undefined} onclick={play}>
          {#if running || stopping}<Square size="23" />{:else}<Play size="24" fill="currentColor" />{/if}{busy && !stopping ? $t('bp.starting') : running || stopping ? $t('ui.stop') : $t('ui.play')}
        </button>
        <button data-bp-focus="home-details" data-bp-row="hero" class="bp-button" onclick={() => ongame(selected.id)}>{$t('bp.details')}</button>
      </div>
      {#if failure}<p class="bp-error" role="alert">{failure}</p>{/if}
    </section>
    <div class="shelves">
      <GenreNotice ids={genreIds} bpDefault={() => root.querySelector<HTMLElement>('[data-bp-default]')} />
      {#each shelves as shelf (shelf.id)}
        <section class="shelf" aria-label={shelfTitle(shelf.id)}>
          <h2>{shelfTitle(shelf.id)}<span>{shelf.games.length}</span></h2>
          <div class="rail" data-bp-track="rail">
            {#each shelf.games as game (game.id)}
              {@const key = `${shelf.id}:${game.id}`}
              <button class="game" data-bp-focus={key} data-bp-row={shelf.id} data-game-id={game.id} data-bp-default={shelf === shelves[0] && game === shelf.games[0] ? '' : undefined}
                aria-label={game.title} onfocus={() => { selectedId = game.id; lastCard = key; failure = ''; }} onclick={() => ongame(game.id)}>
                <div class="cover">
                  <Artwork src={(game.canonicalGameId ? $gameArt[game.canonicalGameId]?.cover : '') || game.cover} alt="" label={game.title} ratio="3 / 4" width={320} radius="12px" />
                  {#if $runningGames.has(game.id)}<span class="running-badge"><span class="dot"></span>{$t('bp.running')}</span>{/if}
                </div>
                <span class="game-title">
                  <span>{game.title}</span>
                  <SaveConflictBadge gameId={game.id} plain wrap />
                </span>
              </button>
            {/each}
          </div>
        </section>
      {/each}
    </div>
  {:else}
    <section class="bp-empty"><Gamepad2 size="76" strokeWidth={1.2} /><h1>{$t('bp.emptyTitle')}</h1><p>{$t('bp.emptyText')}</p><button data-bp-focus="home-catalog" data-bp-row="empty" data-bp-default class="bp-button bp-primary" onclick={oncatalog}>{$t('bp.openCatalog')}</button></section>
  {/if}
</div>

<style>
  .home { position: relative; min-height: 100%; }.backdrop { position: absolute; inset: 0 0 auto; height: 75vh; opacity: .45; pointer-events: none; }.backdrop::after { content: ''; position: absolute; inset: 0; background: linear-gradient(90deg, var(--bg) 0%, color-mix(in srgb, var(--bg) 22%, transparent) 85%), linear-gradient(0deg, var(--bg) 10%, color-mix(in srgb, var(--bg) 40%, transparent) 70%); }
  .hero, .shelves { position: relative; }.hero { padding: clamp(20px, 4vh, 60px) 4vw 24px; min-height: 32vh; display: flex; flex-direction: column; align-items: flex-start; justify-content: flex-end; gap: 16px; }
  .eyebrow { display: flex; align-items: center; gap: 10px; color: var(--text-2); text-transform: uppercase; font-size: .72em; letter-spacing: .12em; font-weight: 600; }.dot { flex: none; width: 8px; height: 8px; background: var(--accent-bright); border-radius: 50%; }
  h1 { max-width: 78%; font-size: clamp(32px, 4vw, 88px); letter-spacing: -.035em; line-height: 1.08; overflow-wrap: anywhere; }.hero h1 { height: 2.16em; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .hero-meta { min-height: 26px; font-size: .85em; color: var(--text-2); display: flex; align-items: center; gap: 20px; }.hero-meta > span { display: flex; align-items: center; gap: 8px; }
  .shelves { padding-bottom: 24px; }.shelf { margin-top: 22px; }.shelf h2 { display: flex; gap: 14px; align-items: center; padding: 0 4vw; font-size: 1.1em; }.shelf h2 > span { font-size: .7em; color: var(--text-3); font-weight: 450; }
  .rail { display: flex; gap: clamp(18px, 1.7vw, 34px); overflow-x: auto; padding: 17px 4vw 18px; scroll-padding-inline: 4vw; scrollbar-width: none; scroll-behavior: smooth; }.rail::-webkit-scrollbar { display: none; }
  .game { flex: 0 0 clamp(138px, 13vw, 290px); min-width: 0; text-align: left; align-self: flex-start; padding: 0; background: var(--surface); position: relative; overflow: visible; }.game:focus { background: var(--surface-4); }.cover { position: relative; overflow: hidden; border-radius: 12px 12px 0 0; }.game-title { --plain-status-size: 1em; display: block; padding: 12px 10px; font-size: .78em; font-weight: 550; line-height: 1.35; }.game-title > span { display: -webkit-box; min-height: 2.7em; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; }
  .running-badge { position: absolute; bottom: 8px; left: 8px; right: 8px; display: flex; align-items: center; gap: 7px; background: color-mix(in srgb, var(--bg) 92%, transparent); border-radius: 5px; padding: 5px 8px; font-size: .6em; }
  @media (max-height: 760px) { .hero { gap: 10px; padding-top: 16px; min-height: 27vh; }.hero-meta { min-height: 20px; }.game { flex-basis: clamp(122px, 12vw, 200px); } }
  @media (prefers-reduced-motion: reduce) { .rail { scroll-behavior: auto; } }
</style>
