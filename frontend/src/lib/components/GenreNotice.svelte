<script lang="ts">
  import { msg } from '../i18n';
  import { metadataErrorText } from '../metadata/metadataErrors';
  import { genreFailures, retryLibraryGenres } from '../stores/genres';
  import Notice from './Notice.svelte';

  let { ids, bpDefault }: { ids: string[]; bpDefault?: () => HTMLElement | null } = $props();
  const failed = $derived(ids.find((id) => $genreFailures.has(id)));
  let retrying = $state(false);
</script>

{#if failed || retrying}
  <Notice
    tone="danger"
    compact
    retry={{
      label: msg('common.retry'),
      run: () => retryLibraryGenres(ids),
      bpFocus: bpDefault ? 'genres-retry' : undefined,
      focus: bpDefault,
    }}
    bind:retrying
  >
    {metadataErrorText($genreFailures.get(failed ?? ''), msg('games.libraryGenresFailed'))}
  </Notice>
{/if}
