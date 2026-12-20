<script lang="ts">
  import { ChevronRight, Ellipsis } from '@lucide/svelte';
  import GameCard, { type GameCardAction } from '../../lib/components/GameCard.svelte';
  import TextLink from '../../lib/components/TextLink.svelte';
  import { msg } from '../../lib/i18n';
  import { gameMenu, gameMenuButton } from '../../lib/stores/gameMenu';
  import { playtime, relativeDate } from '../../lib/utils/format';
  import { focusableIn } from '../../lib/layers/focus';
  import { focusHandOff } from '../../lib/utils/focusHandOff';
  import { handOffInView } from './roving';
  import type { LibraryEntry } from '../../lib/library/entries';

  let {
    entries,
    cover,
    running,
    busy,
    onshowall,
    onplay,
  }: {
    entries: LibraryEntry[];
    cover: (entry: LibraryEntry) => string;
    running: ReadonlySet<string>;
    /** A launch or a stop of the game waits on Go. */
    busy: (id: string) => boolean;
    onshowall: () => void;
    onplay: (id: string) => void;
  } = $props();

  const uid = $props.id();
  let section = $state<HTMLElement>();

  // A game started from its capsule can leave the row for the carousel: focus that was on the capsule
  // moves to the capsule now in its place (the one before it at the end), else to the row's first
  // control. The row's last capsule leaving takes the row with it: the page hands focus on then.
  $effect.pre(() => {
    void entries;
    const row = section;
    if (!row?.contains(document.activeElement)) return;
    const capsules = () => [...row.querySelectorAll<HTMLElement>('.recent-item')];
    const index = capsules().findIndex((item) => item.contains(document.activeElement));
    void handOffInView(
      focusHandOff(),
      () => {
        const now = capsules();
        const capsule = index >= 0 ? now[Math.min(index, now.length - 1)] : undefined;
        return (capsule ? focusableIn(capsule)[0] : undefined) ?? focusableIn(row)[0];
      },
      (target) => target.closest('.recent-item'),
    );
  });

  // The game's menu, as on its card in the grid: opened next to the "…", the capsule its source.
  function capsuleActions(entry: LibraryEntry): GameCardAction[] | undefined {
    if (entry.kind !== 'game') return undefined;
    const menu = gameMenuButton(entry.id, `${uid}-more-${entry.id}`, $gameMenu, (button) => button?.closest<HTMLElement>('.recent-item') ?? button);
    return [{ id: 'more', label: msg('games.installedMenuFor', { title: entry.title }), icon: Ellipsis, menu }];
  }

  function recentMeta(entry: LibraryEntry) {
    return `${playtime(entry.playtimeSeconds)} · ${relativeDate(entry.lastPlayed)}`;
  }
</script>

<section class="section" aria-labelledby="{uid}-heading" bind:this={section}>
  <div class="section-head">
    <h2 id="{uid}-heading">{msg('games.recentLabel')}</h2>
    <span class="show-all">
      <TextLink tone="muted" onclick={onshowall}>
        {msg('games.libraryShowAllButton')}
        <ChevronRight size="1.4rem" strokeWidth={1.8} aria-hidden="true" />
      </TextLink>
    </span>
  </div>
  <div class="recent-row">
    {#each entries as entry (entry.id)}
      <div class="recent-item">
        <GameCard
          id={entry.id}
          title={entry.title}
          cover={cover(entry)}
          coverFallback={entry.game?.cover}
          artSeed={entry.catalogId ?? entry.id}
          variant="capsule"
          artWidth={270}
          ambient
          installed={entry.installed}
          running={running.has(entry.id)}
          launching={busy(entry.id)}
          source={entry.source}
          platform={entry.platform}
          onplay={entry.playable ? () => onplay(entry.id) : undefined}
          actions={capsuleActions(entry)}
        >
          {#snippet footer()}
            <span class="recent-meta">
              <span class="dot"></span>
              {recentMeta(entry)}
            </span>
          {/snippet}
        </GameCard>
      </div>
    {/each}
  </div>
</section>

<style>
  .section {
    margin-bottom: var(--space-8);
  }

  .section-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    margin-bottom: var(--space-4);
  }

  .section-head h2 {
    font-size: var(--font-xl);
  }

  .show-all {
    font-size: var(--font-sm);
  }

  .recent-row {
    display: flex;
    gap: var(--space-4);
    overflow-x: auto;
    scrollbar-width: none;
    margin: calc(-1 * var(--space-2)) calc(-1 * var(--space-2)) 0;
    padding: var(--space-2) var(--space-2) var(--space-3);
  }

  .recent-row::-webkit-scrollbar {
    display: none;
  }

  .recent-item {
    flex: 0 0 auto;
    width: 27rem;
  }

  .recent-meta {
    display: inline-flex;
    align-items: center;
    gap: 0.6rem;
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  .recent-meta .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    background: var(--success);
    flex-shrink: 0;
  }
</style>
