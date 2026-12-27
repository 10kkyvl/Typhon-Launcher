import { untrack } from 'svelte';
import { LatestRequestGate } from '../../lib/utils/latestRequest';
import { releaseSourcesKey } from '../../lib/game/releases';
import {
  getRelatedReleases,
  getReleasesForGame,
  getReleasesForTitle,
  type RelatedReleases,
  type ReleaseGroup,
  type Source,
} from '../../lib/services/sources';

export interface ReleaseInputs {
  readonly canonicalId: string | undefined;
  readonly sources: readonly Source[];
  readonly releaseKey: string;
  readonly releaseTitle: string | undefined;
  readonly external: boolean;
  readonly sideloaded: boolean;
}

/** The release lists follow the game and its feeds, even when the section is hidden. */
export function useReleases(page: ReleaseInputs) {
  let releaseGroups = $state<ReleaseGroup[]>([]);
  let releasesLoading = $state(false);
  let releasesFailed = $state(false);
  const releaseGate = new LatestRequestGate();

  let related = $state<RelatedReleases[]>([]);
  let relatedLoading = $state(false);
  let relatedFailed = $state(false);
  let relatedLoaded = $state(false);
  const relatedGate = new LatestRequestGate();

  // A feed can finish importing while this game is already open; a refresh that changed nothing the
  // releases depend on sends the sources again and must not ask again.
  const sourcesKey = $derived(releaseSourcesKey(page.sources));
  let loadedReleaseKey: string | null = null;

  // `refresh`: the same game asked again because its sources changed. What is shown stays until the
  // answer, so the lists and the main action that reads them never pass through loading; a failed
  // refresh keeps the last answer. If it supersedes the first read, there is no answer to
  // keep. Leave loading set in that case so a failure still offers Retry.
  async function loadReleases(canonicalGameId: string | undefined, gameTitle: string | undefined, refresh = false) {
    const current = releaseGate.begin();
    if (!refresh) {
      releasesLoading = true;
      releasesFailed = false;
      releaseGroups = [];
    }
    try {
      const groups = canonicalGameId
        ? await getReleasesForGame(canonicalGameId)
        : gameTitle
          ? await getReleasesForTitle(gameTitle)
          : [];
      if (!releaseGate.isCurrent(current)) return;
      releaseGroups = groups;
      releasesFailed = false;
    } catch {
      if (releaseGate.isCurrent(current) && releasesLoading) releasesFailed = true;
    } finally {
      if (releaseGate.isCurrent(current)) releasesLoading = false;
    }
  }

  async function loadRelated(canonicalGameId: string | undefined, refresh = false) {
    const current = relatedGate.begin();
    if (!refresh) {
      related = [];
      relatedFailed = false;
      relatedLoaded = false;
    }
    if (!canonicalGameId) {
      relatedLoading = false;
      return;
    }
    if (!refresh) relatedLoading = true;
    try {
      const list = await getRelatedReleases(canonicalGameId);
      if (!relatedGate.isCurrent(current)) return;
      related = list;
      relatedFailed = false;
      relatedLoaded = true;
    } catch {
      if (relatedGate.isCurrent(current) && relatedLoading) relatedFailed = true;
    } finally {
      if (relatedGate.isCurrent(current)) relatedLoading = false;
    }
  }

  $effect(() => {
    const key = page.releaseKey;
    void sourcesKey;
    untrack(() => {
      const refresh = key === loadedReleaseKey;
      loadedReleaseKey = key;
      const canonicalGameId = page.canonicalId;
      const gameTitle = page.releaseTitle;
      const isExternalGame = page.external;
      if (page.sideloaded) {
        releaseGroups = [];
        releasesLoading = false;
        releasesFailed = false;
        related = [];
        relatedLoading = false;
        relatedFailed = false;
        relatedLoaded = false;
        return;
      }
      loadRelated(isExternalGame ? undefined : canonicalGameId, refresh);
      loadReleases(canonicalGameId, gameTitle, refresh);
    });
    return () => {
      releaseGate.invalidate();
      relatedGate.invalidate();
    };
  });

  async function retryReleases(): Promise<boolean> {
    await loadReleases(page.canonicalId, page.releaseTitle);
    return !releasesFailed;
  }

  async function retryRelated(): Promise<boolean> {
    await loadRelated(page.canonicalId);
    return !relatedFailed;
  }

  return {
    get groups() { return releaseGroups; },
    get loading() { return releasesLoading; },
    get failed() { return releasesFailed; },
    get related() { return related; },
    get relatedLoading() { return relatedLoading; },
    get relatedFailed() { return relatedFailed; },
    get relatedLoaded() { return relatedLoaded; },
    load: loadReleases,
    loadRelated,
    retry: retryReleases,
    retryRelated,
  };
}
