<script lang="ts">
  import type { Snippet } from 'svelte';
  import Button from '../../lib/components/Button.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import BlockGrid from '../../lib/components/profile/BlockGrid.svelte';
  import { msg } from '../../lib/i18n';
  import type { GridBlock } from '../../lib/profile/layoutView';
  import { inWails } from '../../lib/services/backend';
  import { profileSnapshot } from '../../lib/stores/profile';
  import { navigate } from '../../lib/stores/router';
  import StatsUnlocks from '../stats/StatsUnlocks.svelte';
  import ProfileTaste from './ProfileTaste.svelte';

  let { blocks, external, flag }: { blocks: GridBlock[]; external: Snippet<[GridBlock]>; flag: Snippet } = $props();
  const hasGames = $derived($profileSnapshot.stats.games > 0);
  const genres = $derived($profileSnapshot.genres?.genres ?? []);
</script>

<div class="overview">
  <div class="columns">
    <BlockGrid {blocks} {external} {flag}>
      {#snippet empty()}
        <EmptyState
          level={3}
          title={hasGames ? msg('profile.startShowcase') : msg('profile.firstGame')}
          description={hasGames ? msg('profile.startShowcaseHint') : msg('profile.firstGameHint')}
          align="center"
        >
          {#snippet actions()}
            <Button variant="primary" onclick={() => navigate('library')}>{msg('profile.openLibrary')}</Button>
          {/snippet}
        </EmptyState>
      {/snippet}
    </BlockGrid>
    <!-- Keep the blocks adjacent so :empty also matches while unlocks are loading. -->
    <aside>
      {#if genres.length}
        <ProfileTaste {genres} />
      {/if}{#if inWails && hasGames}
        <StatsUnlocks compact />
      {/if}
    </aside>
  </div>
</div>

<style>
  .overview { container-type: inline-size; --profile-tile-min: 10rem; }
  .columns, aside { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-5); align-content: start; }
  aside:empty { display: none; }

  @container (min-width: 86rem) {
    /* Only a visible aside creates a second track and a gap. */
    .columns {
      grid-auto-flow: column;
      grid-auto-columns: max(28rem, calc((100cqw - var(--space-5)) / 3));
    }
    aside { border-inline-start: 1px solid var(--border); padding-inline-start: var(--space-5); }
  }
</style>
