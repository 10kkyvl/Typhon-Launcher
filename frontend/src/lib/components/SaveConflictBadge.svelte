<script lang="ts">
  import { msg } from '../i18n';
  import { conflictedGames } from '../stores/cloudsaves';
  import StatusBadge from './StatusBadge.svelte';

  /**
   * "Save conflict" in words for a library game whose saves differ here and in the cloud, or nothing.
   * `gameId` is the library id ('' for a game the library does not have). `plain` and `wrap` are
   * StatusBadge's, to match the badges beside it.
   */
  let { gameId, plain = false, wrap = false }: { gameId: string; plain?: boolean; wrap?: boolean } = $props();
</script>

{#if gameId && $conflictedGames.has(gameId)}
  <StatusBadge kind="warning" label={msg('ui.liveIslandSaveConflict')} {plain} {wrap} />
{/if}
