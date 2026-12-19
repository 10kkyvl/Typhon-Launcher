<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Dices, Play } from '@lucide/svelte';
  import Artwork from './Artwork.svelte';
  import Button from './Button.svelte';
  import Chip from './Chip.svelte';
  import EmptyState from './EmptyState.svelte';
  import Modal from './Modal.svelte';
  import Notice from './Notice.svelte';
  import Select from './Select.svelte';
  import { msg } from '../i18n';
  import { actionErrorText } from '../library/errors';
  import { canPlay } from '../library/launch';
  import {
    pickCandidates,
    pickRandom,
    readFilters,
    reducedMotion,
    runSpin,
    spinFrames,
    writeFilters,
    type PickFilters,
    type PickSource,
  } from '../game/randomPick';
  import { launchGame, type LibraryGame } from '../services/library';
  import { collections } from '../stores/collections';
  import { libraryGenres } from '../stores/genres';
  import { libraryGames } from '../stores/library';
  import { gameArt } from '../stores/metadata';
  import { navigate } from '../stores/router';
  import { focusHandOff } from '../utils/focusHandOff';
  import { relativeDate } from '../utils/format';

  let { onclose }: { onclose: () => void } = $props();
  const uid = $props.id();
  const failureId = `${uid}-failure`;

  type Phase = 'setup' | 'spinning' | 'result' | 'empty';

  let filters = $state<PickFilters>(readFilters());
  let phase = $state<Phase>('setup');
  let shown = $state<LibraryGame | null>(null);
  let previousId = $state<string | null>(null);
  let launching = $state(false);
  // Why the pick could not be started, in the launcher's words; it goes with the pick.
  let failure = $state('');
  let cancelSpin: (() => void) | undefined;

  const sources: { id: PickSource; label: () => string }[] = [
    { id: 'installed', label: () => msg('games.randomSourceInstalled') },
    { id: 'all', label: () => msg('games.randomSourceAll') },
    { id: 'backlog', label: () => msg('games.randomSourceBacklog') },
    { id: 'collection', label: () => msg('games.randomSourceCollection') },
  ];

  // Hidden games are never picked, so their genres are not offered either.
  const shownGames = $derived($libraryGames.filter((game) => !game.hidden));

  const knownGenres = $derived(
    [
      ...new Set(
        shownGames.flatMap((game) => (game.canonicalGameId ? ($libraryGenres[game.canonicalGameId] ?? []) : [])),
      ),
    ].toSorted((a, b) => a.localeCompare(b)),
  );

  // The genres of every game have arrived (none is still loading or failed): only then does a saved
  // genre that none of them has no longer exist. Until then it is kept, and left out of the pick.
  const genresLoaded = $derived(
    shownGames.length > 0 && shownGames.every((game) => !game.canonicalGameId || game.canonicalGameId in $libraryGenres),
  );
  const pickGenre = $derived(knownGenres.includes(filters.genre) ? filters.genre : '');

  const genreOptions = $derived([
    { id: '', label: msg('games.randomGenreAny') },
    ...knownGenres.map((genre) => ({ id: genre, label: genre })),
  ]);

  const collectionOptions = $derived($collections.map((item) => ({ id: item.id, label: item.name })));

  $effect(() => {
    if (filters.genre && genresLoaded && !knownGenres.includes(filters.genre)) filters.genre = '';
  });

  // An empty list may be one that has not loaded or failed to: the saved collection waits for a list
  // that lacks it.
  $effect(() => {
    if (filters.source !== 'collection' || $collections.length === 0) return;
    if ($collections.some((item) => item.id === filters.collectionId)) return;
    filters.collectionId = $collections[0].id;
  });

  $effect(() => {
    writeFilters({ ...filters });
  });

  function art(game: LibraryGame): string {
    return (game.canonicalGameId ? $gameArt[game.canonicalGameId]?.cover : '') || game.cover;
  }

  const spinningReason = $derived(phase === 'spinning' ? msg('games.randomSpinning') : '');
  // While the pick is being started nothing else may change it: one press of Play starts one game.
  const launchingReason = $derived(launching ? msg('games.randomLaunching') : '');

  // The footer the spin was asked from stays while it spins, its button busy, so the focus on it stays.
  let spunFrom = $state<'setup' | 'result'>('setup');
  let spinSlot = $state<HTMLElement>();
  let againSlot = $state<HTMLElement>();

  function spin() {
    if (launching) return;
    failure = '';
    // When the footer changes under the spin button, focus it held goes to the spin button of the new
    // footer: "Again" after a result, so a second Enter spins again rather than starting a game.
    const hand = focusHandOff();
    const keepFocus = () => void hand(() => (phase === 'result' ? againSlot : spinSlot)?.querySelector<HTMLElement>('button'));
    cancelSpin?.();
    spunFrom = phase === 'result' ? 'result' : 'setup';
    const candidates = pickCandidates($libraryGames, { ...filters, genre: pickGenre }, $libraryGenres, $collections, Date.now());
    const final = pickRandom(candidates, previousId);
    if (!final) {
      shown = null;
      phase = 'empty';
      keepFocus();
      return;
    }
    previousId = final.id;
    if (reducedMotion()) {
      shown = final;
      phase = 'result';
      keepFocus();
      return;
    }
    phase = 'spinning';
    cancelSpin = runSpin(
      spinFrames(candidates, final),
      (game) => (shown = game),
      (game) => {
        shown = game;
        phase = 'result';
        keepFocus();
      },
    );
  }

  async function play(game: LibraryGame) {
    if (launching) return;
    if (!canPlay(game)) {
      navigate('game', { id: game.id });
      onclose();
      return;
    }
    // The focus Play holds at the press goes to the words of a refusal.
    const pressed = document.activeElement;
    const hand = focusHandOff(() => pressed);
    launching = true;
    failure = '';
    try {
      // A launch the player gave up (a question left unanswered) keeps the pick on screen.
      if (await launchGame(game.id)) onclose();
    } catch (err) {
      failure = actionErrorText(err, msg('games.errorPlayFailed'));
    } finally {
      launching = false;
    }
    if (failure) await hand(() => document.getElementById(failureId));
  }

  onDestroy(() => cancelSpin?.());
</script>

<!-- dismissible while spinning: the spin is only an animation; closing ends it and loses nothing. -->
<Modal dismissible={!launching} open title={msg('games.randomTitle')} width="52rem" {onclose}>
  {#if phase === 'setup' || phase === 'empty'}
    <div class="filters">
      <div class="group">
        <span class="label">{msg('games.randomSourceLabel')}</span>
        <div class="chips">
          {#each sources as source (source.id)}
            <Chip selected={filters.source === source.id} onclick={() => (filters.source = source.id)}>{source.label()}</Chip>
          {/each}
        </div>
        {#if filters.source === 'collection'}
          {#if collectionOptions.length > 0}
            <Select options={collectionOptions} bind:value={filters.collectionId} width="100%" label={msg('games.randomSourceCollection')} />
          {:else}
            <EmptyState size="inline" title={msg('games.randomNoCollections')} />
          {/if}
        {/if}
      </div>
      <div class="group">
        <div class="chips">
          <Chip selected={filters.stale} onclick={() => (filters.stale = !filters.stale)}>{msg('games.randomStale')}</Chip>
        </div>
      </div>
      {#if knownGenres.length > 0}
        <div class="group">
          <span class="label" id="{uid}-genre-label">{msg('games.randomGenreLabel')}</span>
          <Select options={genreOptions} value={pickGenre} onchange={(genre) => (filters.genre = genre)} width="100%" labelledby="{uid}-genre-label" />
        </div>
      {/if}
      {#if phase === 'empty'}
        <Notice tone="warning" compact>{msg('games.randomEmpty')}</Notice>
      {/if}
    </div>
  {:else if shown}
    <div class="card" class:spinning={phase === 'spinning'} aria-live="polite">
      <div class="cover">
        <Artwork src={art(shown)} alt="" label={shown.title} ratio="3 / 4" radius="var(--radius-md)" width={180} />
      </div>
      <div class="info">
        <h3>{shown.title}</h3>
        {#if phase === 'result'}
          <p class="meta">
            {shown.uninstalled
              ? msg('games.randomNotInstalled')
              : shown.lastPlayed
                ? relativeDate(shown.lastPlayed)
                : msg('games.randomNeverPlayed')}
          </p>
        {:else}
          <p class="meta">{msg('games.randomSpinning')}</p>
        {/if}
      </div>
    </div>
    {#if phase === 'result' && failure}
      <div class="notice">
        <Notice tone="danger" compact id={failureId} tabindex={-1}>{failure}</Notice>
      </div>
    {/if}
  {/if}

  {#snippet footer()}
    {#if phase === 'setup' || phase === 'empty' || (phase === 'spinning' && spunFrom === 'setup')}
      <Button onclick={onclose}>{msg('common.close')}</Button>
      <span class="slot" bind:this={spinSlot}>
        <Button variant="primary" busy={phase === 'spinning'} onclick={spin}>
          <Dices size="1.6rem" strokeWidth={1.8} />
          {phase === 'spinning' ? msg('games.randomSpinning') : msg('games.randomSpin')}
        </Button>
      </span>
    {:else if shown}
      <!-- Inert while it spins, not disabled: a focused control that turned disabled would drop focus. -->
      <Button
        disabled={phase === 'spinning' || launching}
        reason={spinningReason || launchingReason}
        onclick={() => {
          failure = '';
          phase = 'setup';
        }}>{msg('games.randomFilters')}</Button
      >
      <span class="slot" bind:this={againSlot}>
        <Button busy={phase === 'spinning'} disabled={launching} reason={launchingReason} onclick={spin}>
          <Dices size="1.6rem" strokeWidth={1.8} />
          {phase === 'spinning' ? msg('games.randomSpinning') : msg('games.randomAgain')}
        </Button>
      </span>
      <Button variant="primary" disabled={phase === 'spinning'} reason={spinningReason} busy={launching} onclick={() => play(shown!)}>
        {#if canPlay(shown)}
          <Play size="1.6rem" strokeWidth={1.8} />
          {msg('games.randomPlay')}
        {:else}
          {msg('games.randomOpen')}
        {/if}
      </Button>
    {/if}
  {/snippet}
</Modal>

<style>
  .filters {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .group {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .label {
    color: var(--text-2);
    font-size: var(--font-sm);
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }

  /* Holds a footer button for the focus to find, without a box of its own. */
  .slot {
    display: contents;
  }

  .card {
    display: flex;
    align-items: center;
    gap: var(--space-6);
  }

  .cover {
    flex: none;
    width: 18rem;
  }

  .info h3 {
    margin: 0 0 var(--space-3);
    font-size: var(--font-xl);
    line-height: 1.3;
  }

  .meta {
    margin: 0;
    color: var(--text-2);
  }

  .notice {
    margin-top: var(--space-4);
  }

  .card.spinning .info h3 {
    opacity: 0.7;
  }
</style>
