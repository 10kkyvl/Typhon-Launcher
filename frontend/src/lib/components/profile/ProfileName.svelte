<script lang="ts">
  import type { Snippet } from 'svelte';
  import { locale } from '../../i18n';
  import type { ProfileBadge } from '../../services/account';
  import Tooltip from '../Tooltip.svelte';

  let { badges, children }: { badges?: ProfileBadge[]; children: Snippet } = $props();

  // A new profile response can retry an image that failed on an earlier visit.
  let failed = $state.raw<ProfileBadge[]>([]);
  const visible = $derived.by(() => {
    const seen = new Set<string>();
    return (badges ?? []).filter((badge) => {
      if (!badge?.id || !badge.url || !badge.name || seen.has(badge.id) || failed.includes(badge)) return false;
      seen.add(badge.id);
      return true;
    });
  });

  function drop(badge: ProfileBadge) {
    failed = [...failed.filter((item) => badges?.includes(item)), badge];
  }
</script>

{#if visible.length}
  <div class="profile-name">
    {@render children()}
    <div class="badges">
      {#each visible as badge (badge.id)}
        {@const label = badge.names?.[$locale]?.trim() || badge.name}
        <Tooltip text={label} describe={false}>
          <!-- svelte-ignore a11y_no_noninteractive_tabindex (Tab reveals the same name as hover.) -->
          <span class="badge" role="img" aria-label={label} tabindex="0">
            {#key badge.url}
              <img src={badge.url} alt="" draggable="false" referrerpolicy="no-referrer" onerror={() => drop(badge)} />
            {/key}
          </span>
        </Tooltip>
      {/each}
    </div>
  </div>
{:else}
  {@render children()}
{/if}

<style>
  .profile-name, .badges {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    min-width: 0;
  }
  .profile-name { column-gap: var(--space-3); }
  .badge {
    display: inline-flex;
    width: 2.4rem;
    height: 2.4rem;
    border-radius: var(--radius-xs);
    cursor: help;
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
</style>
