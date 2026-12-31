<script lang="ts" module>
  import type { DownloadStatus, FileState } from '../services/downloads';

  // Go's progress events omit per-file bytes. Status changes also
  // trigger a read, including the final update after verification.
  const PAGE_SIZE = 40;
  const FILES_READ_MS = 1000;

  const polled: DownloadStatus = 'downloading';
</script>

<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import { get } from 'svelte/store';
  import { installErrorText } from '../install/installErrors';
  import { FolderOpen, Gamepad2 } from '@lucide/svelte';
  import { gamePageId, getDownload, getDownloadFiles } from '../services/downloads';
  import { openFolder } from '../services/settings';
  import { downloadsById, statusLabels } from '../stores/downloads';
  import { navigate } from '../stores/router';
  import { bytesSize, dateTime, progressPercent, speedBytes } from '../utils/format';
  import IconButton from './IconButton.svelte';
  import Modal from './Modal.svelte';
  import Notice from './Notice.svelte';
  import ProgressBar from './ProgressBar.svelte';
  import { msg } from '../i18n';

  let { open = $bindable(false), id }: { open?: boolean; id: string | null } = $props();
  const uid = $props.id();

  const download = $derived(id ? $downloadsById.get(id) : undefined);
  const gameId = $derived(download ? gamePageId(download) : '');
  const status = $derived(download?.status);
  const running = $derived(status === polled);
  // Only a download that moves data has a speed to show: the record keeps the last one Go sent.
  const takesData = $derived(download?.status === 'downloading');
  const givesData = $derived(download?.status === 'downloading' || Boolean(download?.seeding));

  // The last status event owns the initial rows. Poll just the visible
  // range and discard an old reply if that snapshot has been replaced.
  let read = $state.raw<{ files: FileState[]; base: FileState[]; offset: number; total: number } | null>(null);
  let requested = $state(0);
  let generation = $state(0);
  const reading = new Set<string>();
  const owed = new Set<string>();
  const page = $derived(download && read?.base === download.files ? read : null);
  const total = $derived(page?.total ?? download?.files.length ?? 0);
  const offset = $derived(Math.min(requested, Math.max(0, total - PAGE_SIZE)));
  const files = $derived(page?.offset === offset
    ? page.files.slice(0, PAGE_SIZE)
    : (download?.files ?? []).slice(offset, offset + PAGE_SIZE));

  let fileList = $state<HTMLDivElement>();
  let heights = $state.raw(new Map<number, number>());
  let estimate = $state(40);
  const positions = $derived.by(() => {
    const result = new Float64Array(total + 1);
    for (let i = 0; i < total; i++) result[i + 1] = result[i] + (heights.get(i) ?? estimate);
    return result;
  });

  function firstVisible(top: number) {
    let low = 0;
    let high = total;
    while (low < high) {
      const mid = (low + high) >>> 1;
      if (positions[mid + 1] <= top) low = mid + 1;
      else high = mid;
    }
    return low;
  }

  function scrollFiles() {
    if (!fileList || total <= PAGE_SIZE) return;
    const first = firstVisible(fileList.scrollTop);
    const start = Math.min(Math.max(0, first - 12), total - PAGE_SIZE);
    // A small scroll inside the overscan needs no round trip.
    if (start === offset || (first >= offset + 6 && first < offset + 20)) return;
    requested = start;
    if (open && id) void readFiles(id, true);
  }

  function fileListKey(event: KeyboardEvent) {
    if (!fileList || total <= PAGE_SIZE || (event.key !== 'Home' && event.key !== 'End')) return;
    event.preventDefault();
    fileList.scrollTop = event.key === 'Home' ? 0 : fileList.scrollHeight;
    scrollFiles();
  }

  // Long file names wrap. Remember measured rows across pages and keep
  // the same visible file when a measurement above it changes.
  $effect(() => {
    const node = fileList;
    const start = offset;
    if (!open || !node || total <= PAGE_SIZE || typeof ResizeObserver === 'undefined') return;
    const token = generation;
    const observer = new ResizeObserver(() => {
      if (generation !== token || node !== fileList || start !== offset) return;
      const top = node.scrollTop;
      const end = node.scrollHeight - node.clientHeight - top < 1;
      const first = firstVisible(top);
      const shift = top - positions[first];
      const gap = parseFloat(getComputedStyle(node.querySelector('.file-rows')!).rowGap) || 0;
      let next: Map<number, number> | undefined;
      const measured: number[] = [];
      node.querySelectorAll<HTMLElement>('.file').forEach((row, i) => {
        const height = row.getBoundingClientRect().height;
        if (height <= 0) return;
        const size = height + gap;
        measured.push(size);
        if (heights.get(start + i) !== size) (next ??= new Map(heights)).set(start + i, size);
      });
      if (!next) return;
      if (heights.size === 0) estimate = Math.min(...measured);
      heights = next;
      // A microtask can still see the previous scroll extent while the
      // browser is delivering ResizeObserver notifications.
      requestAnimationFrame(() => {
        if (generation !== token || node !== fileList || start !== offset || node.scrollTop !== top) return;
        node.scrollTop = end ? node.scrollHeight : positions[Math.min(first, total)] + shift;
      });
    });
    observer.observe(node);
    node.querySelectorAll('.file').forEach((row) => observer.observe(row));
    return () => observer.disconnect();
  });

  async function readFiles(target: string, settled = false) {
    if (reading.has(target)) {
      if (settled) owed.add(target);
      return;
    }
    const base = get(downloadsById).get(target)?.files;
    if (!base) return;
    reading.add(target);
    try {
      const token = generation;
      const start = offset;
      const fresh = Math.max(base.length, total) > PAGE_SIZE
        ? await getDownloadFiles(target, start, PAGE_SIZE)
        : await getDownload(target).then(({ files }) => ({ files, offset: 0, total: files.length }));
      if (open && id === target && token === generation && offset === start
        && get(downloadsById).get(target)?.files === base) {
        read = { ...fresh, base };
        if (offset !== start) owed.add(target);
      }
    } catch {
      // A missed read keeps the numbers already shown and says nothing; the next tick asks again.
    } finally {
      reading.delete(target);
      if (owed.delete(target) && open && id === target) void readFiles(target);
    }
  }

  // The dialog's download: what Go answered for another one is not shown.
  let shownFor: string | null = null;

  // One read on open and one on each status change, so the numbers a download stops at are Go's last.
  $effect(() => {
    const target = open ? id : null;
    const now = target ? status : undefined;
    untrack(() => {
      if (target !== shownFor) {
        shownFor = target;
        generation++;
        requested = 0;
        heights = new Map();
        estimate = 40;
        if (fileList) fileList.scrollTop = 0;
        read = null;
        owed.clear();
      }
      if (target && now) void readFiles(target, true);
    });
  });

  $effect(() => {
    if (!open || !id || !running) return;
    const target = id;
    const timer = setInterval(() => readFiles(target), FILES_READ_MS);
    return () => clearInterval(timer);
  });

  function openGamePage(target: string) {
    open = false;
    navigate('game', { id: target });
  }

  function addedLabel(iso: string) {
    const date = new Date(iso);
    return Number.isNaN(date.getTime()) ? '—' : dateTime(date);
  }

  // Opening the folder: the button stays focused and busy, a second press does nothing, the game page
  // waits. Go answers a folder it cannot open without a code (platform.OpenFolder): one sentence for all.
  let opening = $state(false);
  let failure = $state('');
  let alive = true;
  onDestroy(() => {
    alive = false;
  });

  $effect(() => {
    void open;
    void id;
    untrack(() => {
      failure = '';
    });
  });

  async function openDestination(path: string) {
    if (opening) return;
    const target = id;
    opening = true;
    failure = '';
    try {
      await openFolder(path);
    } catch (err) {
      console.warn('download details: open folder', err);
      if (alive && open && id === target) failure = msg('modals.downloadDetailsFolderUnavailable');
    } finally {
      if (alive) opening = false;
    }
  }

  const heldReason = $derived(opening ? msg('modals.actionRunning') : '');
</script>

<Modal bind:open title={download?.name ?? msg('modals.downloadDetailsTitle')} width="62rem">
  {#if download}
    <div class="sections">
      <section class="block">
        <h4>{msg('modals.downloadDetailsGeneral')}</h4>
        <div class="rows">
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsStatus')}</span>
            <span class="value">{statusLabels(download.status)}</span>
          </div>
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsFolder')}</span>
            <span class="value path">
              <span class="path-text">{download.destination}</span>
              <IconButton label={msg('modals.downloadDetailsOpenFolder')} size="sm" busy={opening} onclick={() => openDestination(download.destination)}>
                <FolderOpen size="1.6rem" strokeWidth={1.8} />
              </IconButton>
              {#if gameId}
                <IconButton label={msg('transfers.gamePage')} size="sm" disabled={opening} reason={heldReason} onclick={() => openGamePage(gameId)}>
                  <Gamepad2 size="1.6rem" strokeWidth={1.8} />
                </IconButton>
              {/if}
            </span>
          </div>
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsSize')}</span>
            <span class="value">{bytesSize(download.total)}</span>
          </div>
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsProgress')}</span>
            <span class="value">{msg('format.percent', { value: progressPercent(download.progress) })}</span>
          </div>
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsAdded')}</span>
            <span class="value">{addedLabel(download.addedAt)}</span>
          </div>
          {#if download.error}
            <div class="row">
              <span class="key">{msg('common.error')}</span>
              <span class="value danger">{installErrorText(download.error)}</span>
            </div>
          {/if}
        </div>
      </section>

      <section class="block">
        <h4>{msg('modals.downloadDetailsNetwork')}</h4>
        <div class="rows">
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsSeeds')}</span>
            <span class="value">{download.seeders}</span>
          </div>
          <div class="row">
            <span class="key">{msg('modals.downloadDetailsPeers')}</span>
            <span class="value">{download.peers}</span>
          </div>
          {#if takesData}
            <div class="row">
              <span class="key">{msg('modals.downloadDetailsDownloadSpeed')}</span>
              <span class="value">{speedBytes(download.downloadSpeed)}</span>
            </div>
          {/if}
          {#if givesData}
            <div class="row">
              <span class="key">{msg('modals.downloadDetailsUploadSpeed')}</span>
              <span class="value">{speedBytes(download.uploadSpeed)}</span>
            </div>
          {/if}
        </div>
      </section>

      <section class="block">
        <h4>{msg('modals.downloadDetailsFiles')}</h4>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions (The scroll region takes focus for Home, End and page keys.) -->
        <div
          class="file-list"
          role="region"
          aria-label={msg('modals.downloadDetailsFiles')}
          tabindex={total > PAGE_SIZE ? 0 : undefined}
          bind:this={fileList}
          onscroll={scrollFiles}
          onkeydown={fileListKey}
        >
          <div class="file-space" style:height={total > PAGE_SIZE ? `calc(${positions[total]}px - 1rem)` : undefined}>
            <div class="file-rows" class:windowed={total > PAGE_SIZE} style:top={positions[offset] + 'px'}>
              {#each files as file, pos (offset + pos)}
                {@const i = offset + pos}
                {@const amount = file.selected
                  ? msg('modals.downloadDetailsFileBytes', { done: bytesSize(file.bytesDone), total: bytesSize(file.size) })
                  : msg('modals.downloadDetailsSkipped')}
                <div
                  class="file"
                  class:skipped={!file.selected}
                >
                  <div class="file-head">
                    <span class="file-path" id="{uid}-file-{i}">{file.path}</span>
                    <!-- Said by the bar below as its value: once. -->
                    <span class="file-size" aria-hidden="true">{amount}</span>
                  </div>
                  <ProgressBar
                    value={file.selected && file.size > 0 ? (file.bytesDone / file.size) * 100 : 0}
                    height={4}
                    tone={file.selected ? 'accent' : 'muted'}
                    labelledby="{uid}-file-{i}"
                    valueText={amount}
                  />
                </div>
              {/each}
            </div>
          </div>
        </div>
      </section>
      {#if failure}
        <Notice tone="danger" compact>{failure}</Notice>
      {/if}
    </div>
  {:else if id}
    <Notice tone="info" compact>{msg('modals.downloadDetailsGone')}</Notice>
  {/if}
</Modal>

<style>
  .sections {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .block h4 {
    font-size: 1.2rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-3);
    margin-bottom: var(--space-2);
  }

  .rows {
    display: flex;
    flex-direction: column;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
    padding: 0.8rem 0;
    font-size: var(--font-sm);
  }

  .row + .row {
    border-top: 1px solid var(--border);
  }

  .key {
    color: var(--text-3);
    flex-shrink: 0;
  }

  .value {
    min-width: 0;
    color: var(--text);
    text-align: right;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }

  /* A path or a message is read whole: it wraps where it must instead of being cut. */
  .value.path {
    display: inline-flex;
    align-items: center;
    gap: 0.6rem;
    overflow: visible;
    white-space: normal;
  }

  .path-text {
    overflow-wrap: anywhere;
  }

  .value.danger {
    color: var(--danger);
    overflow: visible;
    white-space: normal;
  }

  .file-list {
    overflow-anchor: none;
    max-height: 26rem;
    overflow-y: auto;
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    border-radius: var(--radius-md);
  }

  /* Keep the scroll extent stable even while Svelte replaces overlapping pages. */
  .file-space {
    position: relative;
    overflow: clip;
  }

  .file-rows {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .file-rows.windowed {
    position: absolute;
    inset-inline: 0;
  }

  .file {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .file.skipped {
    opacity: 0.45;
  }

  .file-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .file-path {
    min-width: 0;
    font-size: var(--font-sm);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .file-size {
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
    flex-shrink: 0;
  }
</style>
