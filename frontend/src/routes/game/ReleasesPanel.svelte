<script lang="ts">
  import EmptyState from '../../lib/components/EmptyState.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import ReleaseList from '../../lib/components/ReleaseList.svelte';
  import { msg } from '../../lib/i18n';
  import type { ReleaseGroup } from '../../lib/services/sources';
  import type { UpdateAvailability } from '../../lib/services/updates';
  import type { GamePageData } from './gamePageData.svelte';

  let {
    releases,
    currentReleaseId,
    availability,
    ondownload,
    retrying = $bindable(),
    list = $bindable(),
  }: {
    releases: GamePageData['releases'];
    currentReleaseId: string;
    availability: UpdateAvailability | undefined;
    ondownload: (group: ReleaseGroup) => void;
    retrying: boolean;
    list: HTMLElement | undefined;
  } = $props();
</script>

{#if releases.failed || retrying}
  <Notice
    tone="danger"
    bind:retrying
    retry={{ label: msg('games.catalogRetry'), run: releases.retry, within: () => list }}
  >
    {msg('games.detailReleasesFailed')}
  </Notice>
{/if}
{#if !releases.loading && !releases.failed && releases.groups.length === 0}
  <EmptyState size="inline" title={msg('games.detailNoReleases')} />
{/if}
<div bind:this={list}>
  <ReleaseList
    groups={releases.groups}
    loading={releases.loading}
    {currentReleaseId}
    targetReleaseId={availability?.targetReleaseId ?? ''}
    updateKind={availability?.kind ?? 'none'}
    {ondownload}
  />
</div>
