import { untrack } from 'svelte';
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
  let releaseToken = 0;

  let related = $state<RelatedReleases[]>([]);
  let relatedLoading = $state(false);
  let relatedFailed = $state(false);
  let relatedLoaded = $state(false);
  let relatedToken = 0;

  // A feed can finish importing while this game is already open; a refresh that changed nothing the
  // releases depend on sends the sources again and must not ask again.
  const sourcesKey = $derived(releaseSourcesKey(page.sources));
  let loadedReleaseKey: string | null = null;

  // `refresh`: the same game asked again because its sources changed. What is shown stays until the
  // answer, so the lists and the main action that reads them never pass through loading; a failed
  // refresh keeps the last answer.
  async function loadReleases(canonicalGameId: string | undefined, gameTitle: string | undefined, refresh = false) {
    const current = ++releaseToken;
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
      if (current !== releaseToken) return;
      releaseGroups = groups;
      releasesFailed = false;
    } catch {
      if (current !== releaseToken || refresh) return;
      releasesFailed = true;
    } finally {
      if (current === releaseToken) releasesLoading = false;
    }
  }

  async function loadRelated(canonicalGameId: string | undefined, refresh = false) {
    const current = ++relatedToken;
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
      if (current !== relatedToken) return;
      related = list;
      relatedFailed = false;
      relatedLoaded = true;
    } catch {
      if (current !== relatedToken || refresh) return;
      relatedFailed = true;
    } finally {
      if (current === relatedToken) relatedLoading = false;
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
        releaseToken++;
        relatedToken++;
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
