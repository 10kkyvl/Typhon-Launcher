<script lang="ts">
  import { Database, Search } from '@lucide/svelte';
  import { onMount } from 'svelte';
  import Button from '../../lib/components/Button.svelte';
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import { msg } from '../../lib/i18n';
  import { importErrorText, summarizeImport } from '../../lib/library/extlibSummary';
  import { importExternalGames } from '../../lib/services/extlib';
  import { appInfo } from '../../lib/services/system';
  import { navigate } from '../../lib/stores/router';
  import { toast } from '../../lib/stores/toasts';

  let windows = $state(false);
  let importing = $state(false);
  let details = $state<string[]>([]);

  onMount(() => {
    void appInfo().then((info) => {
      windows = info.platform === 'windows';
    }).catch((err) => console.warn('library: platform unavailable', err));
  });

  async function findGames() {
    if (importing) return;
    importing = true;
    details = [];
    try {
      const report = summarizeImport(await importExternalGames());
      details = report.details;
      toast(report.text, report.kind);
    } catch (err) {
      toast(importErrorText(err), 'danger');
    } finally {
      importing = false;
    }
  }
</script>

<EmptyState level={3} title={msg('games.libraryEmptyTitle')} description={msg('games.libraryEmptyDescription')} align="center">
  {#snippet actions()}
    <div class="start-actions">
      {#if windows}
        <Button variant="primary" busy={importing} onclick={findGames}>
          {#if !importing}<Search size="1.6rem" />{/if}
          {importing ? msg('settings.extlibRunning') : msg('settings.extlibLabel')}
        </Button>
      {/if}
      <Button onclick={() => navigate('sources')}>
        <Database size="1.6rem" />
        {msg('games.manageSources')}
      </Button>
    </div>
    {#if details.length}
      <details>
        <summary>{msg('settings.extlibDetailsTitle')}</summary>
        {#each details as line}
          <p>{line}</p>
        {/each}
      </details>
    {/if}
  {/snippet}
</EmptyState>

<style>
  .start-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    justify-content: center;
  }

  details {
    margin-top: var(--space-3);
    text-align: start;
    overflow-wrap: anywhere;
    color: var(--text-2);
  }
</style>
