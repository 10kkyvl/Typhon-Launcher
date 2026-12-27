<script lang="ts">
  import { Download } from '@lucide/svelte';
  import Tooltip from './Tooltip.svelte';
  import { buildKind, buildLabel, consoleGroupStart, orderReleases, releaseBadge, repackNote } from '../game/releases';
  import { languageLabel } from '../game/view';
  import type { ReleaseGroup } from '../services/sources';
  import type { AvailabilityKind } from '../services/updates';
  import { bytesSize, relativeDate } from '../utils/format';
  import { msg } from '../i18n';
  import Button from './Button.svelte';
  import ConsoleTag from './ConsoleTag.svelte';
  import StatusBadge from './StatusBadge.svelte';

  let {
    groups,
    loading = false,
    currentReleaseId = '',
    targetReleaseId = '',
    updateKind = 'none',
    ondownload,
  }: {
    groups: ReleaseGroup[];
    loading?: boolean;
    currentReleaseId?: string;
    targetReleaseId?: string;
    updateKind?: AvailabilityKind;
    ondownload: (group: ReleaseGroup) => void;
  } = $props();

  const ordered = $derived(orderReleases(groups));
  const consoleStart = $derived(consoleGroupStart(groups));
  const showLanguages = $derived(groups.some((group) => languageLabel(group.release.languages) !== ''));

  // Each Download says which release it takes: its version and source, or its full name when it has
  // no version or another row has the same version from the same source.
  const downloadNames = $derived.by(() => {
    const short = (group: ReleaseGroup) => JSON.stringify([group.release.version, group.sourceName]);
    const seen = new Map<string, number>();
    for (const group of groups) if (group.release.version) seen.set(short(group), (seen.get(short(group)) ?? 0) + 1);
    const names = new Map<string, string>();
    for (const group of groups) {
      const { version, rawTitle, id } = group.release;
      const release = version && seen.get(short(group)) === 1 ? version : rawTitle || version;
      const source = group.sourceName.trim();
      names.set(id, source ? msg('games.blocks.releaseDownload', { release, source }) : msg('games.blocks.releaseDownloadNoSource', { release }));
    }
    return names;
  });
</script>

<div class="release-list">
  {#if loading && groups.length === 0}
    <p class="hint">{msg('release.loading')}</p>
  {:else}
    {#each ordered as group, index (group.release.id)}
      {@const release = group.release}
      {@const removed = release.availability === 'removed'}
      {@const badge = releaseBadge({
        releaseId: release.id,
        currentReleaseId,
        targetReleaseId,
        updateKind,
        isNew: Boolean(release.new),
      })}
      {@const current = badge === 'installed'}
      {@const build = buildLabel(buildKind(release))}
      {@const repack = repackNote(release, msg('release.buildRepack'))}
      {#if index === consoleStart}
        <h3 class="release-group">{msg('release.consoleHeading')}</h3>
      {/if}
      <div class="release-row" class:current>
        <div class="release-main">
          <span class="release-version">
            {#if release.platform}<ConsoleTag platform={release.platform} />{/if}
            {release.version || '—'}
          </span>
          <span class="release-title">{release.rawTitle}</span>
          {#if release.edition}
            <span class="release-edition">{release.edition}</span>
          {/if}
        </div>
        <span class="release-size"
          >{bytesSize(release.size)}{#if release.dlcCount} {msg('games.blocks.releaseDlc', { count: release.dlcCount })}{/if}</span
        >
        {#if showLanguages}
          <span class="release-lang">{languageLabel(release.languages)}</span>
        {/if}
        <span class="release-source">
          {group.sourceName}
          {#if repack}
            <span class="release-repack">({repack})</span>
          {/if}
          {#if group.duplicates && group.duplicates.length > 0}
            <Tooltip text={group.duplicates.map((d) => d.sourceName).join(', ')}>
              <!-- svelte-ignore a11y_no_noninteractive_tabindex (A stop in the Tab order so the names of the other sources reach keyboard users; pressing it does nothing.) -->
              <span class="release-dup" tabindex="0">
                +{group.duplicates.length}
                {msg('release.duplicateSources', { count: group.duplicates.length })}
              </span>
            </Tooltip>
          {/if}
        </span>
        <span class="release-date">{relativeDate(release.uploadedAt)}</span>
        <div class="release-badges">
          {#if build}
            <StatusBadge kind="neutral" label={msg(build)} plain />
          {/if}
          {#if badge === 'installed'}
            <StatusBadge kind="success" label={msg('ui.installed')} plain />
          {:else if badge === 'update'}
            <StatusBadge kind="accent" label={msg('ui.update')} plain />
          {:else if badge === 'new-release'}
            <StatusBadge kind="neutral" label={msg('release.newRelease')} plain />
          {:else if badge === 'new'}
            <StatusBadge kind="accent" label={msg('release.new')} plain />
          {/if}
          {#if removed}
            <StatusBadge kind="danger" label={msg('release.unavailable')} plain />
          {/if}
        </div>
        <Tooltip text={removed ? '' : release.rawTitle}>
          <Button size="sm" disabled={removed} reason={msg('release.removedFromSource')} aria-label={downloadNames.get(release.id)} onclick={() => ondownload(group)}>
            <Download size="1.4rem" strokeWidth={1.8} />
            {msg('ui.download')}
          </Button>
        </Tooltip>
      </div>
    {/each}
  {/if}
</div>

<style>
  .release-list {
    display: flex;
    flex-direction: column;
  }

  .hint {
    font-size: var(--font-sm);
    color: var(--text-3);
    padding: 0.8rem 0;
  }

  .release-row {
    position: relative;
    display: flex;
    align-items: center;
    gap: var(--space-4);
    padding: 1.1rem 0;
  }

  .release-group {
    margin: var(--space-4) 0 0;
    padding-top: var(--space-4);
    border-top: 1px solid var(--border);
    font-size: var(--font-xs);
    font-weight: 600;
    color: var(--text-3);
  }

  .release-row + .release-row {
    border-top: 1px solid var(--border);
  }

  .release-main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1.3;
    gap: 2px;
  }

  .release-version {
    font-size: var(--font-sm);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .release-title {
    font-size: var(--font-xs);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }

  .release-edition {
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .release-size {
    flex: 0 0 7rem;
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  .release-row.current .release-version {
    color: var(--text);
  }

  .release-row.current::before {
    content: '';
    position: absolute;
    left: -1.2rem;
    top: 1.2rem;
    bottom: 1.2rem;
    width: 2px;
    border-radius: 2px;
    background: var(--success);
  }

  .release-lang {
    flex: 0 0 9rem;
    min-width: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .release-source {
    flex: 1;
    min-width: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .release-repack {
    color: var(--text-2);
  }

  .release-dup {
    margin-left: 0.6rem;
    color: var(--accent-text);
  }

  .release-date {
    flex: 0 0 8.5rem;
    font-size: var(--font-xs);
    color: var(--text-3);
    white-space: nowrap;
  }

  .release-badges {
    display: flex;
    gap: 0.6rem;
    flex-shrink: 0;
  }
</style>
