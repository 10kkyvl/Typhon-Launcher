<script lang="ts">
  import { Copy } from '@lucide/svelte';
  import { dateTime } from '../utils/format';
  import { listSentData, type SentDataEntry } from '../services/telemetryLog';
  import { createLatest } from '../services/latest';
  import { toast } from '../stores/toasts';
  import EmptyState from './EmptyState.svelte';
  import IconButton from './IconButton.svelte';
  import Modal from './Modal.svelte';
  import Notice from './Notice.svelte';
  import Spinner from './Spinner.svelte';
  import StatusBadge from './StatusBadge.svelte';
  import { msg } from '../i18n';

  let { open = $bindable(false) }: { open?: boolean } = $props();

  let entries = $state<SentDataEntry[]>([]);
  let loading = $state(false);
  let failed = $state(false);
  let retrying = $state(false);
  let list = $state<HTMLElement>();

  $effect(() => {
    if (open) load();
  });

  // Closing and reopening starts a second load while the first is still in
  // flight; without this guard the earlier response can land last and replace
  // the newer list with a stale one.
  const latest = createLatest();

  // True when the list came, false when it failed; undefined when a newer load has taken over.
  async function fetchEntries(): Promise<boolean | undefined> {
    const isCurrent = latest.start();
    try {
      const next = await listSentData();
      if (!isCurrent()) return undefined;
      entries = next;
      failed = false;
      return true;
    } catch (err) {
      if (!isCurrent()) return undefined;
      console.error('sent data', err);
      entries = [];
      failed = true;
      return false;
    }
  }

  async function load() {
    loading = true;
    failed = false;
    retrying = false;
    if ((await fetchEntries()) !== undefined) loading = false;
  }

  function kindLabel(kind: string): string {
    if (kind === 'diagnostics') return msg('modals.sentDataKindDiagnostics');
    if (kind === 'usagestats') return msg('modals.sentDataKindUsageStats');
    if (kind === 'heartbeat') return msg('modals.sentDataKindHeartbeat');
    if (kind === 'compat') return msg('modals.sentDataKindCompat');
    return kind || '—';
  }

  function timeLabel(iso: string): string {
    const date = new Date(iso);
    return Number.isNaN(date.getTime()) ? '—' : dateTime(date);
  }

  async function copyPayload(entry: SentDataEntry) {
    try {
      await navigator.clipboard.writeText(entry.payload);
      toast(msg('modals.sentDataCopied'), 'info');
    } catch {
      toast(msg('modals.sentDataCopyFailed'), 'danger');
    }
  }
</script>

<Modal bind:open title={msg('modals.sentDataTitle')} width="76rem">
  {#if loading}
    <div class="status"><Spinner label={msg('modals.sentDataLoading')} /></div>
  {:else if failed || retrying}
    <Notice tone="danger" compact bind:retrying retry={{ label: msg('common.retry'), run: fetchEntries, within: () => list }}>
      {msg('modals.sentDataLoadFailed')}
    </Notice>
  {:else if entries.length === 0}
    <EmptyState level={4}
      title={msg('modals.sentDataEmptyTitle')}
      description={msg('modals.sentDataEmptyDescription')}
    />
  {:else}
    <div class="list" bind:this={list}>
      {#each entries as entry, i (i)}
        <div class="entry">
          <div class="entry-head">
            <div class="entry-meta">
              <StatusBadge kind={entry.kind === 'diagnostics' ? 'accent' : 'neutral'} label={kindLabel(entry.kind)} />
              <span class="time">{timeLabel(entry.sentAt)}</span>
              <span class="endpoint">{entry.endpoint}</span>
            </div>
            <IconButton label={msg('modals.sentDataCopyLabel')} size="sm" onclick={() => copyPayload(entry)}>
              <Copy size="1.5rem" strokeWidth={1.8} />
            </IconButton>
          </div>
          {#if !entry.formatted}
            <Notice tone="warning" compact announce={false}>{msg('modals.sentDataTruncatedWarning')}</Notice>
          {/if}
          <pre class="payload">{entry.payload}</pre>
        </div>
      {/each}
    </div>
  {/if}
</Modal>

<style>
  .status {
    display: flex;
    padding: var(--space-6) 0;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .entry {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
  }

  .entry-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .entry-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }

  .time {
    font-size: var(--font-xs);
    color: var(--text-3);
    flex-shrink: 0;
    font-variant-numeric: tabular-nums;
  }

  /* A long address wraps where it must: it is read whole, never cut. */
  .endpoint {
    min-width: 0;
    font-size: var(--font-xs);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .payload {
    max-width: 100%;
    max-height: 32rem;
    overflow: auto;
    margin: 0;
    padding: var(--space-3) var(--space-4);
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    font-family: var(--font-mono);
    font-variant-ligatures: none;
    font-size: var(--font-xs);
    line-height: 1.5;
    white-space: pre;
    color: var(--text-2);
  }
</style>
