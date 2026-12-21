import { toMetadataView } from '../../services/metadataWire';
import * as AppEvents from '../../../../bindings/events';
import { onDestroy, onMount, untrack } from 'svelte';
import { Events } from '@wailsio/runtime';
import { msg } from '../../i18n';
import type { LibraryGame } from '../../services/library';
import { getCatalogGame, getReleasesForGame, getReleasesForTitle, type CatalogGame, type ReleaseGroup } from '../../services/sources';
import { getMetadataView, ensureMetadataFresh, type MetadataView } from '../../services/metadata';
import { isEmulated, pageGame } from '../../library/emulation';
import { LatestRequestGate } from '../latestRequest';
import { metadataErrorText } from '../../metadata/metadataErrors';

/** A page owns its library match, metadata stream and latest detail and release reads. */
export function createGameDetails(page: {
  readonly id: string;
  readonly games: LibraryGame[];
  reset(): void;
}) {
  const gameRequests = new LatestRequestGate();
  const releaseRequests = new LatestRequestGate();
  let catalogGame = $state<CatalogGame | null>(null);
  let metadata = $state<MetadataView | null>(null);
  let detailsLoading = $state(false);
  let detailsFailed = $state(false);
  let releaseGroups = $state<ReleaseGroup[]>([]);
  let releasesLoading = $state(false);
  let releasesFailed = $state(false);
  let metadataError = $state('');
  let detailLoadId = '';
  let releaseLoadKey = '';

  const pageOwn = $derived(
    page.games.find((game) => game.id === page.id) ??
      page.games.find((game) => game.canonicalGameId === page.id || (game.canonicalGameId && catalogGame?.aliasIds?.includes(game.canonicalGameId))),
  );
  const found = $derived(pageGame(pageOwn, page.games, [page.id, ...(catalogGame?.aliasIds ?? [])]));
  const localGame = $derived(found.game);
  const viaCatalog = $derived(found.viaCatalog);
  const canonicalId = $derived(localGame?.canonicalGameId || catalogGame?.id || page.id);
  const releaseCanonicalId = $derived(
    (viaCatalog ? '' : localGame?.canonicalGameId) || catalogGame?.id || (localGame && !viaCatalog ? '' : page.id),
  );
  const installed = $derived(Boolean(localGame && !localGame.uninstalled));
  const emulated = $derived(isEmulated(localGame));
  const sideloaded = $derived(emulated && !viaCatalog);

  $effect(() => {
    const targetId = page.id;
    const knownGame = localGame;
    untrack(() => {
      void loadDetails(targetId, knownGame);
    });
  });

  $effect(() => {
    const key = `${page.id}|${releaseCanonicalId}|${localGame?.title ?? catalogGame?.title ?? ''}`;
    const gameId = releaseCanonicalId;
    const gameTitle = localGame?.title ?? catalogGame?.title ?? '';
    if (sideloaded) return;
    untrack(() => {
      if (key === releaseLoadKey) return;
      releaseLoadKey = key;
      void loadReleases(gameId, gameTitle);
    });
  });

  onMount(() => {
    if (!Events?.On) return;
    return Events.On(AppEvents.MetadataUpdated, (event) => {
      const update = toMetadataView(event.data);
      if (update?.game?.id === canonicalId) metadata = update;
    });
  });

  onDestroy(() => {
    gameRequests.invalidate();
    releaseRequests.invalidate();
  });

  async function loadDetails(targetId: string, game: LibraryGame | undefined) {
    if (detailLoadId === targetId) return;
    detailLoadId = targetId;
    const gameId = game?.canonicalGameId || targetId;
    const ticket = gameRequests.begin();
    detailsLoading = true;
    detailsFailed = false;
    catalogGame = null;
    metadata = null;
    page.reset();
    metadataError = '';
    const [catalog, view] = await Promise.all([
      gameRequests.settle(ticket, getCatalogGame(gameId)),
      gameRequests.settle(ticket, getMetadataView(gameId)),
    ]);
    if (catalog.kind === 'stale' || view.kind === 'stale') return;
    if (catalog.kind === 'error') {
      detailsFailed = true;
      metadataError = metadataErrorText(catalog.error, msg('bp.game.loadFailed'));
    } else {
      catalogGame = catalog.value;
      if (!catalogGame && !game) detailsFailed = true;
    }
    if (view.kind === 'error') {
      metadataError = metadataErrorText(view.error, msg('bp.game.loadFailed'));
    } else {
      metadata = view.value;
      ensureMetadataFresh(gameId).catch((error) => {
        if (gameRequests.isCurrent(ticket)) metadataError = metadataErrorText(error, msg('bp.game.loadFailed'));
      });
    }
    if (gameRequests.isCurrent(ticket)) detailsLoading = false;
  }

  async function loadReleases(gameId: string, gameTitle: string) {
    const ticket = releaseRequests.begin();
    releasesLoading = true;
    releasesFailed = false;
    const request = gameId ? getReleasesForGame(gameId) : gameTitle ? getReleasesForTitle(gameTitle) : Promise.resolve([]);
    const result = await releaseRequests.settle(ticket, request);
    if (result.kind === 'stale') return;
    if (result.kind === 'error') {
      releasesFailed = true;
      releaseGroups = [];
    } else {
      releasesFailed = false;
      releaseGroups = result.value;
    }
    if (releaseRequests.isCurrent(ticket)) releasesLoading = false;
  }

  return {
    get catalogGame() { return catalogGame; },
    get metadata() { return metadata; },
    get loading() { return detailsLoading; },
    get failed() { return detailsFailed; },
    get metadataError() { return metadataError; },
    get releaseGroups() { return releaseGroups; },
    get releasesLoading() { return releasesLoading; },
    get releasesFailed() { return releasesFailed; },
    get localGame() { return localGame; },
    get canonicalId() { return canonicalId; },
    get installed() { return installed; },
    get emulated() { return emulated; },
    get sideloaded() { return sideloaded; },
    retryDetails() {
      detailLoadId = '';
      return loadDetails(page.id, localGame);
    },
    retryReleases() {
      return loadReleases(releaseCanonicalId, localGame?.title ?? catalogGame?.title ?? '');
    },
  };
}
