<script lang="ts">
  import { createDialogLifetime } from '../../components/dialogLifetime';
  import { toMetadataView } from '../../services/metadataWire';
  import * as AppEvents from '../../../../bindings/events';
  import { onDestroy, onMount, tick, untrack } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { ArrowDown, ArrowLeft, ArrowUp, Check, ChevronLeft, ChevronRight, Download, Heart, Play, RotateCw, Square, X } from '@lucide/svelte';
  import Artwork from '../../components/Artwork.svelte';
  import StoreLinks from '../../components/StoreLinks.svelte';
  import ProgressBar from '../../components/ProgressBar.svelte';
  import LibrarySetup from './LibrarySetup.svelte';
  import { galleryShots, languageLabel, pickHero, primaryAction } from '../../game/view';
  import { genreLabel } from '../../metadata/labels';
  import { downloadActive, gameDownloads, gameInstalls } from '../../game/transfers';
  import { consoleGroupStart, consoleOrigin, firstWebUrl, orderReleases, sharedPlatform, splitReleases } from '../../game/releases';
  import { dlcView, hasRequirements, requirementColumns } from '../../game/extras';
  import { GAME_STATUSES, statusLabel, type GameStatus } from '../../game/status';
  import { msg, t, type MessageKey, type Params } from '../../i18n';
  import { installActive, installStatusLabels, installations } from '../../stores/install';
  import { downloads } from '../../stores/downloads';
  import { libraryGames, runningGames } from '../../stores/library';
  import { settings } from '../../stores/settings';
  import { addCatalogGame, launchesInFlight, setFavorite, setStatus, stopGame, type LibraryGame } from '../../services/library';
  import { cancelDownload, pauseDownload, resumeDownload, type Download as DownloadItem, type DownloadOrigin, type TorrentInfo } from '../../services/downloads';
  import { getCatalogGame, getReleasesForGame, getReleasesForTitle, type CatalogGame, type ReleaseGroup } from '../../services/sources';
  import { getMetadataView, ensureMetadataFresh, openStoreLink, type MetadataView, type StoreId } from '../../services/metadata';
  import { appInfo, elevationSupported, type AppInfo } from '../../services/system';
  import { offerElevateAhead } from '../../services/install';
  import { selectFolder } from '../../services/settings';
  import { isEmulated, pageGame, platformBadge } from '../../library/emulation';
  import { canPlay } from '../../library/launch';
  import { LatestRequestGate } from '../latestRequest';
  import { GameDownloadFlow } from '../gameDownload';
  import type { BigPictureCommand } from '../input';
  import { focusControl } from '../navigation';
  import type { RequestText } from '../contracts';
  import { bytesSize, progressPercent, relativeDate } from '../../utils/format';
  import { installErrorText } from '../../install/installErrors';
  import { installTotalUnknown } from '../../install/progress';
  import { sourceErrorText } from '../../sources/sourceErrors';
  import { metadataErrorText } from '../../metadata/metadataErrors';
  import { actionErrorText, lateErrorText, lateGameErrorText } from '../../library/errors';
  import { toast } from '../../stores/toasts';

  import { bigpictureCatalog } from '../../i18n/catalog/en/bigpictureCatalog';

  let { id, onback, ondownloads, onlaunch, requestText }: {
    id: string;
    onback: () => void;
    ondownloads: () => void;
    onlaunch: (id: string) => Promise<boolean>;
    requestText: RequestText;
  } = $props();

  type CatalogMessage = keyof typeof bigpictureCatalog;
  const bp = (key: CatalogMessage, params?: Params) => $t(key as MessageKey, params);
  type Dialog = 'download' | 'status' | 'stop' | 'cancel-download' | 'screenshot' | 'description' | null;
  type DownloadStep = 'preparing' | 'fetching' | 'files' | 'prepare-error' | 'fetch-error';

  const gameRequests = new LatestRequestGate();
  const releaseRequests = new LatestRequestGate();
  const downloadFlow = new GameDownloadFlow();

  let catalogGame = $state<CatalogGame | null>(null);
  let metadata = $state<MetadataView | null>(null);
  let detailsLoading = $state(false);
  let detailsFailed = $state(false);
  let releaseGroups = $state<ReleaseGroup[]>([]);
  let releasesLoading = $state(false);
  let releasesFailed = $state(false);
  let activeTab = $state<'overview' | 'releases'>('overview');
  let pageError = $state('');
  let metadataError = $state('');
  const dialogLifetime = createDialogLifetime();
  let dialog = $state<Dialog>(null);
  let dialogRoot: HTMLElement | undefined = $state();
  let dialogReturnFocus = '';
  let cancelDownloadId = '';
  let pendingReleaseId = $state('');
  let consoleDownload = $state<DownloadOrigin>({});
  let downloadStep = $state<DownloadStep>('preparing');
  let dialogError = $state('');
  let torrent = $state<TorrentInfo | null>(null);
  let selectedFiles = $state<boolean[]>([]);
  let customDestination = $state<string>();
  const destination = $derived(customDestination ?? $settings?.downloadsPath ?? '');
  let autoInstall = $state(false);
  let elevateAhead = $state(false);
  let platform = $state<AppInfo | null>(null);
  let elevationCheckFailed = $state(false);
  let startingDownload = $state(false);
  // The files came back after a Start Go answered with nothing waiting: Start has to be pressed again.
  let restartNeeded = $state(false);
  let changingFavorite = $state(false);
  let changingStatus = $state(false);
  let launching = $state(false);
  let stopping = $state(false);
  let changingDownloadState = $state(false);
  let cancelingDownload = $state(false);
  let addingToLibrary = $state(false);
  let screenshotIndex = $state(0);
  let dlcExpanded = $state(false);
  let descriptionReader: HTMLDivElement | undefined = $state();
  let detailLoadId = '';
  let releaseLoadKey = '';
  let eventOff: (() => void) | undefined;
  let alive = true;

  const pageOwn = $derived(
    $libraryGames.find((game) => game.id === id) ??
      $libraryGames.find((game) => game.canonicalGameId === id || (game.canonicalGameId && catalogGame?.aliasIds?.includes(game.canonicalGameId))),
  );
  const found = $derived(pageGame(pageOwn, $libraryGames, [id, ...(catalogGame?.aliasIds ?? [])]));
  const localGame = $derived(found.game);
  const viaCatalog = $derived(found.viaCatalog);
  const title = $derived(localGame?.title || metadata?.game.title || catalogGame?.title || bp('bp.game.unknownTitle'));
  const canonicalId = $derived(localGame?.canonicalGameId || catalogGame?.id || id);
  const releaseCanonicalId = $derived(
    (viaCatalog ? '' : localGame?.canonicalGameId) || catalogGame?.id || (localGame && !viaCatalog ? '' : id),
  );
  const installed = $derived(Boolean(localGame && !localGame.uninstalled));
  const emulated = $derived(isEmulated(localGame));
  const sideloaded = $derived(emulated && !viaCatalog);
  const running = $derived(Boolean(localGame && $runningGames.has(localGame.id)));
  // A launch from this page or from another screen: Play stays focused and busy, and ignores presses.
  // The desktop page's and the library's rule: an installed game with nothing to start offers no Launch.
  const launchable = $derived(Boolean(localGame && canPlay(localGame)));
  const launchBusy = $derived(launching || Boolean(localGame && $launchesInFlight.has(localGame.id)));
  const cover = $derived(metadata?.cover || catalogGame?.coverUrl || localGame?.cover || '');
  const shots = $derived(metadata?.screenshots ?? []);
  const hero = $derived(pickHero(metadata) || cover);
  const displayShots = $derived(galleryShots(shots, hero));
  const requirements = $derived(requirementColumns(metadata?.steam));
  const dlc = $derived(dlcView(metadata?.steam?.dlc, dlcExpanded));
  const summary = $derived(metadata?.game.summary || catalogGame?.summary || '');
  const year = $derived(metadata?.game.releaseYear || catalogGame?.releaseYear || (metadata?.game.releaseDate ? new Date(metadata.game.releaseDate).getFullYear() : 0));
  const gameMeta = $derived([year || '', metadata?.game.developer || catalogGame?.developer, metadata?.game.publisher || catalogGame?.publisher].filter(Boolean).join(' · '));
  const genres = $derived([...new Set([...(metadata?.game.genres ?? []), ...(catalogGame?.genres ?? [])].map(genreLabel))]);
  const availableReleases = $derived(releaseGroups.filter((group) => group.release.availability !== 'removed'));
  const releaseSplit = $derived(splitReleases(availableReleases));
  const orderedReleases = $derived(orderReleases(releaseGroups));
  const consoleStart = $derived(consoleGroupStart(releaseGroups));
  const heroDownloadLabel = $derived(
    releaseSplit.pc.length === 0 && releaseSplit.console.length > 0
      ? primaryAction({
          installed: false,
          running: false,
          updateAvailable: false,
          releaseCount: 0,
          releasesLoading: false,
          consoleCount: releaseSplit.console.length,
          consolePlatform: sharedPlatform(releaseSplit.console),
        }).label
      : bp('bp.game.tabReleases'),
  );
  const owner = $derived({ gameIds: [id, canonicalId, catalogGame?.id, localGame?.canonicalGameId], libraryId: localGame?.id });
  const downloadRows = $derived(gameDownloads($downloads, owner));
  const currentDownload = $derived(downloadRows[0]);
  const currentInstall = $derived(gameInstalls($installations, downloadRows, localGame?.id)[0]);
  // A release card then leads to the running transfer: a second download of the game is not offered.
  const transferRunning = $derived(
    Boolean((currentDownload && downloadActive(currentDownload.status)) || (currentInstall && installActive(currentInstall.status))),
  );
  const selectedPaths = $derived((torrent?.files ?? []).filter((_, index) => selectedFiles[index]).map((file) => file.path));
  const selectedCount = $derived(selectedFiles.filter(Boolean).length);
  const selectedBytes = $derived((torrent?.files ?? []).reduce((total, file, index) => total + (selectedFiles[index] ? file.size : 0), 0));
  const canElevate = $derived(offerElevateAhead({ elevationSupported: Boolean(platform && elevationSupported(platform)), autoInstall, paths: selectedPaths }));
  const canStartDownload = $derived(selectedCount > 0 && Boolean(destination.trim()) && Boolean($settings?.libraryPath) && !startingDownload);

  $effect(() => {
    const targetId = id;
    const knownGame = localGame;
    untrack(() => {
      void loadDetails(targetId, knownGame);
    });
  });

  $effect(() => {
    const key = `${id}|${releaseCanonicalId}|${localGame?.title ?? catalogGame?.title ?? ''}`;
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
    eventOff = Events.On(AppEvents.MetadataUpdated, (event) => {
      const update = toMetadataView(event.data);
      if (update?.game?.id === canonicalId) metadata = update;
    });
  });

  onDestroy(() => {
    alive = false;
    gameRequests.invalidate();
    releaseRequests.invalidate();
    void downloadFlow.cancel();
    eventOff?.();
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
    activeTab = 'overview';
    pageError = '';
    metadataError = '';
    const [catalog, view] = await Promise.all([
      gameRequests.settle(ticket, getCatalogGame(gameId)),
      gameRequests.settle(ticket, getMetadataView(gameId)),
    ]);
    if (catalog.kind === 'stale' || view.kind === 'stale') return;
    if (catalog.kind === 'error') {
      detailsFailed = true;
      metadataError = metadataErrorText(catalog.error, bp('bp.game.loadFailed'));
    } else {
      catalogGame = catalog.value;
      if (!catalogGame && !game) detailsFailed = true;
    }
    if (view.kind === 'error') {
      metadataError = metadataErrorText(view.error, bp('bp.game.loadFailed'));
    } else {
      metadata = view.value;
      ensureMetadataFresh(gameId).catch((error) => {
        if (gameRequests.isCurrent(ticket)) metadataError = metadataErrorText(error, bp('bp.game.loadFailed'));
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

  function focusKey(key: string) {
    const nodes = [...document.querySelectorAll<HTMLButtonElement>('[data-bp-focus]')];
    const found = nodes.find((node) => node.dataset.bpFocus === key && node.getClientRects().length > 0 && !node.disabled);
    if (found) focusControl(found);
  }

  async function focusDialogDefault() {
    await tick();
    if (!dialog || !dialogRoot) return;
    const target = dialogRoot.querySelector<HTMLButtonElement>('[data-bp-default]') ?? dialogRoot.querySelector<HTMLButtonElement>('[data-bp-focus]:not(:disabled)');
    focusControl(target ?? undefined);
  }

  function rememberFocus() {
    const active = document.activeElement as HTMLElement | null;
    dialogReturnFocus = active?.dataset?.bpFocus ?? '';
  }

  function showDialog(next: Exclude<Dialog, null>) {
    if (!dialog) rememberFocus();
    dialogError = '';
    dialogLifetime.advance();
    dialog = next;
    void focusDialogDefault();
  }

  function openScreenshot(index: number) {
    screenshotIndex = index;
    showDialog('screenshot');
  }

  function openDescription() {
    showDialog('description');
  }

  function scrollDescription(direction: 'up' | 'down') {
    const reader = descriptionReader;
    if (!reader) return;
    const reducedMotion = document.documentElement.classList.contains('no-anim') ||
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true;
    const distance = Math.max(220, Math.round(reader.clientHeight * 0.72));
    reader.scrollBy({ top: direction === 'down' ? distance : -distance, behavior: reducedMotion ? 'instant' : 'smooth' });
  }

  async function closeDialog() {
    if (startingDownload) return;
    dialogLifetime.advance();
    const closing = dialog;
    dialog = null;
    if (closing === 'download') {
      void downloadFlow.cancel();
      pendingReleaseId = '';
      torrent = null;
      selectedFiles = [];
      restartNeeded = false;
      dialogError = '';
    }
    await tick();
    if (dialogReturnFocus) focusKey(dialogReturnFocus);
    dialogReturnFocus = '';
  }

  export function handleCommand(command: BigPictureCommand): boolean {
    if (command === 'back' && dialog) {
      void closeDialog();
      return true;
    }
    if (dialog === 'description' && (command === 'up' || command === 'down')) {
      scrollDescription(command);
      return true;
    }
    if (dialog === 'screenshot' && (command === 'previous' || command === 'next')) {
      if (displayShots.length) screenshotIndex = (screenshotIndex + (command === 'next' ? 1 : displayShots.length - 1)) % displayShots.length;
      return true;
    }
    if (dialog) return false;
    if (command === 'previous' || command === 'next') {
      activeTab = command === 'previous' || sideloaded ? 'overview' : 'releases';
      return true;
    }
    return false;
  }

  async function addToLibrary() {
    if (localGame || !canonicalId || addingToLibrary) return;
    addingToLibrary = true;
    pageError = '';
    const gameTitle = title;
    try {
      await addCatalogGame(canonicalId, title, cover);
    } catch (error) {
      if (alive) pageError = actionErrorText(error, bp('bp.game.installAddError'));
      else toast(lateErrorText(error, msg('games.addToLibraryFailedFor', { title: gameTitle })), 'danger');
    } finally {
      addingToLibrary = false;
    }
  }

  async function openStore(store: StoreId) {
    pageError = '';
    try {
      await openStoreLink(canonicalId, store);
    } catch (error) {
      pageError = metadataErrorText(error, bp('bp.game.loadFailed'));
    }
  }

  async function toggleFavorite() {
    if (!localGame || changingFavorite) return;
    changingFavorite = true;
    const gameTitle = title;
    const next = !localGame.favorite;
    pageError = '';
    try {
      await setFavorite(localGame.id, next);
    } catch (error) {
      if (alive) pageError = actionErrorText(error, bp('bp.game.favoriteError'));
      else toast(lateErrorText(error, msg(next ? 'games.favoriteAddFailedFor' : 'games.favoriteRemoveFailedFor', { title: gameTitle })), 'danger');
    } finally {
      changingFavorite = false;
    }
  }

  async function updateStatus(value: GameStatus) {
    if (!localGame || changingStatus) return;
    changingStatus = true;
    const current = dialogLifetime.capture();
    const gameTitle = localGame.title;
    dialogError = '';
    try {
      await setStatus(localGame.id, value);
      if (current()) await closeDialog();
    } catch (error) {
      if (current()) dialogError = actionErrorText(error, bp('bp.game.statusError'));
      else toast(lateGameErrorText(error, gameTitle, 'modals.gameStatusFailedFor', 'modals.gameStatusUpdateFailed'), 'danger');
    } finally {
      changingStatus = false;
    }
  }

  async function launch() {
    if (!localGame || !installed || !launchable || running || launchBusy) return;
    const gameTitle = localGame.title;
    launching = true;
    pageError = '';
    try {
      await onlaunch(localGame.id);
    } catch (error) {
      // The shell answers a launch only once the game shows up: a player who left the page meanwhile
      // learns of the failure from a toast, as the desktop's late failures are said.
      if (alive) pageError = actionErrorText(error, bp('bp.game.launchFailed'));
      else toast(lateGameErrorText(error, gameTitle, 'games.errorPlayFailedFor', 'games.errorPlayFailed'), 'danger');
    } finally {
      launching = false;
    }
  }

  async function stop() {
    if (!localGame || !running || stopping) return;
    stopping = true;
    const current = dialogLifetime.capture();
    const gameTitle = localGame.title;
    dialogError = '';
    pageError = '';
    try {
      await stopGame(localGame.id);
      if (current()) await closeDialog();
    } catch (error) {
      if (current()) dialogError = actionErrorText(error, bp('bp.game.stopFailed'));
      else toast(lateGameErrorText(error, gameTitle, 'games.errorStopFailedFor', 'games.errorStopFailed'), 'danger');
    } finally {
      stopping = false;
    }
  }

  function openReleases() {
    if (sideloaded) return;
    activeTab = 'releases';
  }

  async function beginDownload(releaseId: string) {
    if (transferRunning) {
      ondownloads();
      return;
    }
    pendingReleaseId = releaseId;
    dialogError = '';
    const picked = releaseGroups.find((group) => group.release.id === releaseId);
    consoleDownload = picked ? consoleOrigin(picked.release, title, firstWebUrl(catalogGame?.coverUrl, metadata?.cover, localGame?.cover), canonicalId) : {};
    downloadStep = 'preparing';
    torrent = null;
    selectedFiles = [];
    restartNeeded = false;
    const currentSettings = $settings;
    customDestination = undefined;
    autoInstall = currentSettings?.autoInstall ?? false;
    elevateAhead = currentSettings?.elevateAhead ?? false;
    platform = null;
    elevationCheckFailed = false;
    showDialog('download');
    void loadPlatform();
    const result = await downloadFlow.prepare(releaseId, (phase) => { downloadStep = phase; });
    applyDownloadResult(result);
  }

  async function retryPrepare() {
    const result = await downloadFlow.retry((phase) => { downloadStep = phase; });
    applyDownloadResult(result);
  }

  async function loadPlatform() {
    try {
      platform = await appInfo();
    } catch {
      platform = null;
      elevationCheckFailed = true;
    }
  }

  function applyDownloadResult(result: Awaited<ReturnType<GameDownloadFlow['prepare']>>) {
    if (result.kind === 'stale' || dialog !== 'download') return;
    if (result.kind === 'error') {
      downloadStep = result.phase;
      restartNeeded = false;
      dialogError = result.phase === 'prepare-error'
        ? sourceErrorText(result.error, bp('bp.game.prepareFailed'))
        : installErrorText(result.error, bp('bp.game.downloadFetchFailed'));
      return;
    }
    torrent = result.torrent;
    selectedFiles = result.kept ?? result.torrent.files.map(() => true);
    restartNeeded = result.kept !== undefined;
    downloadStep = 'files';
    dialogError = '';
  }

  // A fetch after Start replaces the step whose control held focus. Focus waits on the dialog's first
  // control while it runs (`parked`), then goes to `key` or the step's default, unless the player has
  // moved it meanwhile.
  let parkedFocus: Element | null = null;

  async function keepDialogFocus(key = '') {
    await tick();
    if (dialog !== 'download' || !dialogRoot) return;
    const active = document.activeElement;
    const lost = !active || active === document.body || active === dialogRoot || !active.isConnected;
    if (!lost && active !== parkedFocus) return;
    const wanted = key ? dialogRoot.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]:not(:disabled)`) : null;
    focusControl(wanted ?? dialogRoot.querySelector<HTMLButtonElement>('[data-bp-default]') ?? dialogRoot.querySelector<HTMLButtonElement>('[data-bp-focus]:not(:disabled)') ?? undefined);
    parkedFocus = key ? null : document.activeElement;
  }

  async function retryMetadata() {
    const result = await downloadFlow.retry((phase) => { downloadStep = phase; });
    applyDownloadResult(result);
  }

  async function changeDestination() {
    const value = await requestText({
      title: bp('bp.game.downloadDestinationTitle'),
      initialValue: destination,
      maxLength: 2048,
    });
    if (value === null) return;
    customDestination = value.trim();
  }

  async function browseDestination() {
    try {
      const path = await selectFolder(bp('bp.game.downloadDestinationTitle'));
      if (path) customDestination = path;
    } catch {
      dialogError = bp('bp.game.errorFallback');
    }
  }

  function toggleAllFiles() {
    if (!torrent) return;
    const select = selectedCount !== torrent.files.length;
    selectedFiles = torrent.files.map(() => select);
  }

  async function startDownload() {
    if (!torrent || !canStartDownload) return;
    const indices = selectedFiles.map((selected, index) => selected ? index : -1).filter((index) => index >= 0);
    startingDownload = true;
    restartNeeded = false;
    dialogError = '';
    try {
      // With nothing waiting in Go the flow fetches the release once more; the dialog can be closed then.
      const result = await downloadFlow.start(
        destination.trim(),
        indices,
        consoleDownload.platform ? { ...consoleDownload } : { autoInstall, elevateAhead: autoInstall && canElevate && elevateAhead },
        (phase) => {
          startingDownload = false;
          downloadStep = phase;
          void keepDialogFocus();
        },
      );
      startingDownload = false;
      if (result.kind === 'started') {
        await closeDialog();
        return;
      }
      applyDownloadResult(result);
      await keepDialogFocus('game:dialog:start');
    } catch (error) {
      dialogError = installErrorText(error, bp('bp.game.downloadStartFailed'));
    } finally {
      startingDownload = false;
    }
  }

  async function requestCancelDownload() {
    if (!currentDownload || !['queued', 'metadata', 'downloading', 'paused', 'verifying'].includes(currentDownload.status)) return;
    cancelDownloadId = currentDownload.id;
    showDialog('cancel-download');
  }

  async function confirmCancelDownload() {
    if (!cancelDownloadId || cancelingDownload) return;
    cancelingDownload = true;
    dialogError = '';
    try {
      await cancelDownload(cancelDownloadId);
      cancelDownloadId = '';
      await closeDialog();
    } catch (error) {
      dialogError = installErrorText(error, bp('bp.game.cancelDownloadFailed'));
    } finally {
      cancelingDownload = false;
    }
  }

  async function setDownloadPaused(paused: boolean) {
    if (!currentDownload || changingDownloadState) return;
    const downloadId = currentDownload.id;
    changingDownloadState = true;
    try {
      if (paused) await resumeDownload(downloadId);
      else await pauseDownload(downloadId);
      pageError = '';
    } catch (error) {
      pageError = installErrorText(error, bp('bp.game.errorFallback'));
    } finally {
      changingDownloadState = false;
    }
  }

  function downloadStatus(item: DownloadItem) {
    switch (item.status) {
      case 'queued': return bp('bp.game.downloadQueued');
      case 'metadata': return bp('bp.game.downloadMetadata');
      case 'paused': return bp('bp.game.downloadPaused');
      case 'verifying': return bp('bp.game.downloadVerifying');
      case 'completed': return bp('bp.game.downloadCompleted');
      case 'failed': return bp('bp.game.downloadFailed');
      case 'downloading': return bp('bp.game.downloadProgress', { percent: progressPercent(item.progress) });
    }
  }

  // As the desktop rows say it: a cancelled or interrupted install as stopped, only a failed one as
  // needing attention.
  function installStatusText() {
    if (!currentInstall) return '';
    if (currentInstall.status === 'completed') return bp('bp.game.installComplete');
    if (currentInstall.status === 'failed') return bp('bp.game.installFailed');
    if (currentInstall.status === 'cancelled') return $t('downloads.done.cancelled');
    if (currentInstall.status === 'interrupted') return $t('downloads.done.interrupted');
    return installStatusLabels(currentInstall.status);
  }

  function formattedSize(value: number) {
    return bytesSize(value);
  }
</script>

<div class="bp-game">
  <div class="game-content" inert={Boolean(dialog)}>
    <header class="page-head">
      <button class="large-button secondary back-button" data-bp-focus="game:back" onclick={onback}><ArrowLeft size="2.2rem" />{bp('bp.game.back')}</button>
      <div class="head-tabs" role="tablist" aria-label={title}>
        <button class="tab" class:selected={activeTab === 'overview'} role="tab" aria-selected={activeTab === 'overview'} data-bp-focus="game:tab:overview" onclick={() => activeTab = 'overview'}>{bp('bp.game.tabOverview')}</button>
        {#if !sideloaded}<button class="tab" class:selected={activeTab === 'releases'} role="tab" aria-selected={activeTab === 'releases'} data-bp-focus="game:tab:releases" onclick={openReleases}>{bp('bp.game.tabReleases')}<span>{availableReleases.length}</span></button>{/if}
      </div>
    </header>

    {#if detailsLoading && !catalogGame && !localGame}
      <div class="loading-state" role="status"><span class="spinner"></span><span>{bp('bp.game.loading')}</span></div>
    {:else if detailsFailed && !catalogGame && !localGame}
      <section class="bp-empty" role="alert">
        <h1>{bp('bp.game.loadFailed')}</h1>
        <button class="large-button primary" data-bp-focus="game:retry-details" data-bp-default onclick={() => { detailLoadId = ''; void loadDetails(id, localGame); }}><RotateCw size="1.98rem" />{bp('bp.game.retry')}</button>
      </section>
    {:else}
      <section class="hero" style:background-image={`linear-gradient(90deg, var(--bg) 0%, color-mix(in srgb, var(--bg) 85%, transparent) 55%, color-mix(in srgb, var(--bg) 40%, transparent) 100%), linear-gradient(0deg, var(--bg), transparent 70%), url("${hero}")`}>
        <div class="hero-cover"><Artwork src={cover} alt={title} label={title} ratio="3 / 4" width={286} radius="1.54rem" /></div>
        <div class="hero-info">
          <span class="eyebrow">{bp('bp.game.eyebrow')}</span>
          <h1>{title}</h1>
          {#if gameMeta}<p class="meta-line">{gameMeta}</p>{/if}
          {#if genres.length}<div class="genre-list">{#each genres.slice(0, 5) as genre (genre)}<span>{genre}</span>{/each}</div>{/if}
          <StoreLinks links={metadata?.storeLinks} onopen={(store) => void openStore(store)} focusPrefix="game:store:" />
          <div class="badges">
            {#if running}<span class="badge running"><span class="dot"></span>{bp('bp.game.running')}</span>
            {:else if installed}<span class="badge installed">{bp('bp.game.installed')}</span>
            {:else if localGame}<span class="badge">{bp('bp.game.notInstalled')}</span>{/if}
            {#if emulated && localGame?.emulation}<span class="badge">{platformBadge(localGame.emulation.platform)}</span>{/if}
            {#if localGame?.status}<span class="badge status">{statusLabel(localGame.status)}</span>{/if}
          </div>
          <div class="hero-actions">
            {#if installed && localGame}
              {#if running}
                <button class="large-button danger" data-bp-focus="game:play-toggle" data-bp-default onclick={() => { pageError = ''; showDialog('stop'); }}><Square size="1.98rem" fill="currentColor" />{bp('bp.game.stop')}</button>
              {:else if launchable}
                <button class="large-button primary" data-bp-focus="game:play-toggle" data-bp-default aria-busy={launchBusy || undefined} onclick={() => void launch()}>{#if launchBusy}<span class="spinner in-button" aria-hidden="true"></span>{$t('bp.starting')}{:else}<Play size="2.09rem" fill="currentColor" />{bp('bp.game.launch')}{/if}</button>
              {/if}
            {:else if currentInstall && installActive(currentInstall.status)}
              <button class="large-button primary" data-bp-focus="game:hero:continue-install" data-bp-default onclick={ondownloads}><Download size="2.09rem" />{bp('bp.game.installContinue')}</button>
            {:else if currentDownload?.status === 'completed'}
              <button class="large-button primary" data-bp-focus="game:hero:continue-install" data-bp-default onclick={ondownloads}><Download size="2.09rem" />{bp('bp.game.installContinue')}</button>
            {:else if currentDownload}
              <button class="large-button primary" data-bp-focus="game:download-status" data-bp-default onclick={ondownloads}><Download size="2.09rem" />{bp('bp.game.downloads')}</button>
            {:else}
              <button class="large-button primary" data-bp-focus="game:see-releases" data-bp-default onclick={openReleases}><Download size="2.09rem" />{heroDownloadLabel}</button>
            {/if}
            {#if !localGame && canonicalId}
              <button class="large-button secondary" data-bp-focus="game:add-library" onclick={() => void addToLibrary()}><Check size="1.98rem" />{bp('bp.game.addToLibrary')}</button>
            {/if}
            {#if localGame}
              <button class="large-button secondary" data-bp-focus="game:favorite" aria-pressed={Boolean(localGame.favorite)} disabled={changingFavorite} onclick={() => void toggleFavorite()}><Heart size="1.98rem" fill={localGame.favorite ? 'currentColor' : 'none'} />{localGame.favorite ? bp('bp.game.favoriteRemove') : bp('bp.game.favoriteAdd')}</button>
              <button class="large-button secondary" data-bp-focus="game:status" onclick={() => { dialogError = ''; showDialog('status'); }}>{bp('bp.game.status')}: {statusLabel(localGame.status)}</button>
            {/if}
          </div>
          {#if installed && localGame && !running && !launchable}<p class="launch-note">{bp('bp.game.noExecutable')}</p>{/if}
        </div>
      </section>

      {#if metadataError}<div class="page-error" role="alert">{metadataError}</div>{/if}
      {#if pageError}<div class="page-error" role="alert">{pageError}</div>{/if}

      {#if currentDownload}
        <section class="state-card" aria-label={bp('bp.game.downloadStatus')}>
          <div class="state-heading">
            <div><span class="section-kicker">{bp('bp.game.downloadStatus')}</span><h2>{currentDownload.name}</h2></div>
            <span class="state-label">{downloadStatus(currentDownload)}</span>
          </div>
          <div class="progress-track" role="progressbar" aria-valuenow={progressPercent(currentDownload.progress)} aria-valuemin="0" aria-valuemax="100"><span style:width={`${progressPercent(currentDownload.progress)}%`}></span></div>
          <div class="progress-foot"><span>{formattedSize(currentDownload.downloaded)} / {formattedSize(currentDownload.total)}</span><span>{progressPercent(currentDownload.progress)}%</span></div>
          <div class="state-actions">
            {#if ['downloading', 'metadata', 'verifying'].includes(currentDownload.status)}
              <button class="large-button secondary" data-bp-focus="game:download-toggle" disabled={changingDownloadState} onclick={() => void setDownloadPaused(false)}>{bp('bp.game.downloadPause')}</button>
            {:else if ['queued', 'paused', 'failed'].includes(currentDownload.status)}
              <button class="large-button secondary" data-bp-focus="game:download-toggle" disabled={changingDownloadState} onclick={() => void setDownloadPaused(true)}>{currentDownload.status === 'failed' ? bp('bp.game.downloadRetry') : bp('bp.game.downloadResume')}</button>
            {/if}
            {#if ['queued', 'metadata', 'downloading', 'paused', 'verifying'].includes(currentDownload.status)}
              <button class="large-button secondary" data-bp-focus="game:download-cancel" onclick={() => void requestCancelDownload()}>{bp('bp.game.downloadCancel')}</button>
            {:else}
              <button class="large-button primary" data-bp-focus="game:open-downloads" onclick={ondownloads}>{bp('bp.game.downloads')}</button>
            {/if}
          </div>
        </section>
      {/if}

      {#if currentInstall}
        <section class="state-card install-card" aria-label={installStatusText()}>
          <div class="state-heading"><div><span class="section-kicker">{bp('bp.game.installation')}</span><h2>{currentInstall.name}</h2></div><span class="state-label">{installStatusText()}</span></div>
          {#if installActive(currentInstall.status)}
            {#if installTotalUnknown(currentInstall)}
              <div class="progress-unknown"><ProgressBar value={0} indeterminate height={11} label={currentInstall.name} /></div>
            {:else}
              <div class="progress-track" role="progressbar" aria-valuenow={progressPercent(currentInstall.progress)} aria-valuemin="0" aria-valuemax="100"><span style:width={`${progressPercent(currentInstall.progress)}%`}></span></div>
            {/if}
            <div class="progress-foot"><span>{currentInstall.currentFile || installStatusLabels(currentInstall.status)}</span><span>{installTotalUnknown(currentInstall) ? $t('bp.transfers.installWritten', { size: bytesSize(currentInstall.bytesDone) }) : `${progressPercent(currentInstall.progress)}%`}</span></div>
          {:else if currentInstall.status === 'failed'}
            <p class="install-error" role="alert">{$t('downloads.done.failed', { error: installErrorText(currentInstall.error) })}</p>
          {/if}
          {#if currentInstall.status !== 'completed'}
            <div class="state-actions"><button class="large-button primary" data-bp-focus="game:install:continue" onclick={ondownloads}>{bp('bp.game.installContinue')}</button></div>
          {/if}
        </section>
      {/if}

      {#if activeTab === 'overview'}
        <section class="detail-layout">
          <article class="description-card">
            <h2>{bp('bp.game.description')}</h2>
            {#if summary}
              <p class="summary summary-preview">{summary}</p>
              <button class="large-button secondary description-open" data-bp-focus="game:description:open" onclick={openDescription}>{bp('bp.game.readDescription')}<ChevronRight size="1.98rem" /></button>
            {:else}<p class="muted">{bp('bp.game.noDescription')}</p>{/if}
          </article>
          <article class="screenshots-card">
            <h2>{bp('bp.game.screenshots')}</h2>
            {#if displayShots.length}
              <div class="screenshots">
                {#each displayShots as shot, index (shot.id)}
                  <button class="shot" data-bp-focus={`game:screenshot:${encodeURIComponent(shot.id)}`} aria-label={bp('bp.game.screenshotOpen', { number: index + 1 })} onclick={() => openScreenshot(index)}><Artwork src={shot.url || shot.path} alt="" width="auto" ratio="16 / 9" /></button>
                {/each}
              </div>
            {:else}<p class="muted">{bp('bp.game.noScreenshots')}</p>{/if}
          </article>
        </section>
        {#if hasRequirements(requirements) || dlc.total > 0}
          <section class="detail-extras">
            {#if hasRequirements(requirements)}
              <article class="description-card">
                <h2>{bp('bp.game.requirements')}</h2>
                <div class="requirement-columns">
                  {#each [{ title: bp('bp.game.requirementsMinimum'), list: requirements.minimum }, { title: bp('bp.game.requirementsRecommended'), list: requirements.recommended }] as column (column.title)}
                    {#if column.list.length}
                      <div>
                        <h3>{column.title}</h3>
                        <dl class="requirement-list">
                          {#each column.list as row (row.key)}<div><dt>{row.label}</dt><dd>{row.value}</dd></div>{/each}
                        </dl>
                      </div>
                    {/if}
                  {/each}
                </div>
              </article>
            {/if}
            {#if dlc.total > 0}
              <article class="description-card">
                <h2>{bp('bp.game.dlc', { count: dlc.total })}</h2>
                <ul class="dlc-list">
                  {#each dlc.items as item (item.appId)}<li>{item.name}</li>{/each}
                </ul>
                {#if dlc.collapsible}
                  <button class="large-button secondary description-open" data-bp-focus="game:dlc:toggle" onclick={() => dlcExpanded = !dlcExpanded}>{dlcExpanded ? bp('bp.game.dlcCollapse') : bp('bp.game.dlcShowAll')}</button>
                {/if}
              </article>
            {/if}
          </section>
        {/if}
        {#if localGame?.notes}
          <section class="detail-extras">
            <article class="description-card">
              <h2>{bp('bp.game.notes')}</h2>
              <p class="summary">{localGame.notes}</p>
            </article>
          </section>
        {/if}
      {:else}
        <section class="release-section" aria-label={bp('bp.game.releases')}>
          <div class="section-title"><div><span class="section-kicker">{bp('bp.game.eyebrow')}</span><h2>{bp('bp.game.releases')}</h2></div>
            {#if releasesLoading}<span class="loading-inline">{bp('bp.game.releaseLoading')}</span>{/if}
          </div>
          {#if releasesFailed}
            <div class="notice error" role="alert"><span>{bp('bp.game.releaseFailed')}</span><button class="large-button secondary" data-bp-focus="game:retry-releases" onclick={() => void loadReleases(releaseCanonicalId, localGame?.title ?? catalogGame?.title ?? '')}><RotateCw size="1.87rem" />{bp('bp.game.releaseRetry')}</button></div>
          {:else if releasesLoading && !releaseGroups.length}
            <div class="loading-state compact" role="status"><span class="spinner"></span><span>{bp('bp.game.releaseLoading')}</span></div>
          {:else if !availableReleases.length}
            <div class="bp-empty small"><h2>{bp('bp.game.releaseEmpty')}</h2></div>
          {:else}
            <div class="release-grid">
              {#each orderedReleases as group, index (group.release.id)}
                {@const release = group.release}
                {@const removed = release.availability === 'removed'}
                {#if index === consoleStart}<h3 class="release-group">{bp('bp.game.consoleHeading')}</h3>{/if}
                <button class="release-card" class:unavailable={removed} disabled={removed || Boolean(pendingReleaseId === release.id)} data-bp-focus={`game:release:${encodeURIComponent(release.id)}`} onclick={() => void beginDownload(release.id)}>
                  <span class="release-heading"><strong>{release.version || release.rawTitle}</strong>{#if release.platform}<span class="console-chip">{platformBadge(release.platform)}</span>{/if}{#if release.new}<span class="new-badge">{$t('release.new')}</span>{/if}</span>
                  <span class="release-name">{release.rawTitle}</span>
                  {#if release.edition}<span class="release-edition">{release.edition}</span>{/if}
                  <span class="release-info"><span>{formattedSize(release.size)}</span>{#if release.languages?.length}<span>{languageLabel(release.languages)}</span>{/if}<span>{relativeDate(release.uploadedAt)}</span></span>
                  <span class="release-source">{group.sourceName}{#if release.repacker} · {release.repacker}{/if}{#if group.duplicates?.length}<span> · +{group.duplicates.length}</span>{/if}</span>
                  {#if removed}<span class="release-unavailable">{bp('bp.game.releaseRemoved')}</span>{:else}<span class="release-cta">{pendingReleaseId === release.id ? bp('bp.game.prepareRelease') : transferRunning ? bp('bp.game.installContinue') : bp('bp.game.releaseDownload')}<ChevronRight size="1.98rem" /></span>{/if}
                </button>
              {/each}
            </div>
          {/if}
        </section>
      {/if}
    {/if}
  </div>

  {#if dialog}
    <div class="dialog-backdrop">
      <div class="bp-dialog" class:screenshot-dialog={dialog === 'screenshot'} class:description-dialog={dialog === 'description'} role="dialog" aria-modal="true" aria-labelledby="bp-game-dialog-title" tabindex="-1" bind:this={dialogRoot} data-bp-scope>
        {#if dialog === 'download'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.downloads')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.downloadTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.downloadClose')} data-bp-focus="game:dialog:download-close" onclick={() => void closeDialog()}><X size="2.2rem" /></button></header>
          {#if downloadStep === 'preparing'}
            <div class="loading-state compact" role="status"><span class="spinner"></span><span>{bp('bp.game.prepareRelease')}</span></div>
          {:else if downloadStep === 'prepare-error'}
            <div class="dialog-error" role="alert">{dialogError}</div>
            <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:retry-prepare" data-bp-default onclick={() => void retryPrepare()}><RotateCw size="1.98rem" />{bp('bp.game.releaseRetry')}</button><button class="large-button secondary" data-bp-focus="game:dialog:close" onclick={() => void closeDialog()}>{bp('bp.game.cancel')}</button></div>
          {:else if downloadStep === 'fetching'}
            <div class="loading-state compact" role="status"><span class="spinner"></span><span>{bp('bp.game.downloadFetching')}</span></div>
          {:else if downloadStep === 'fetch-error'}
            <div class="dialog-error" role="alert">{dialogError}</div>
            <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:retry-metadata" data-bp-default onclick={() => void retryMetadata()}><RotateCw size="1.98rem" />{bp('bp.game.releaseRetry')}</button><button class="large-button secondary" data-bp-focus="game:dialog:close" onclick={() => void closeDialog()}>{bp('bp.game.cancel')}</button></div>
          {:else if torrent}
            <div class="torrent-summary"><strong>{torrent.name}</strong><span>{formattedSize(torrent.totalBytes)}</span></div>
            {#if restartNeeded}<p class="muted" role="status">{$t('modals.addDownloadRestartNeeded')}</p>{/if}
            {#if !$settings?.libraryPath}<LibrarySetup focusPrefix="game:dialog:" {requestText} next={() => dialogRoot?.querySelector<HTMLButtonElement>('[data-bp-focus="game:dialog:start"]:not(:disabled)')} />{/if}
            {#if consoleDownload.platform}
              <p class="muted">{bp('bp.game.consoleNote')}</p>
              {#if dialogError}<div class="dialog-error" role="alert">{dialogError}</div>{/if}
            {:else}
            <div class="destination-card"><div><span class="field-label">{bp('bp.game.downloadDestination')}</span><span class="path">{destination || '—'}</span></div><div class="destination-actions"><button class="large-button secondary" data-bp-focus="game:dialog:destination" onclick={() => void changeDestination()}>{bp('bp.game.changeDestination')}</button><button class="large-button secondary" data-bp-focus="game:dialog:browse-destination" onclick={() => void browseDestination()}>{bp('bp.game.browseFolder')}</button></div></div>
            <div class="file-heading"><span class="field-label">{bp('bp.game.selectFiles')}</span><button class="text-button" data-bp-focus="game:dialog:select-all" onclick={toggleAllFiles}>{selectedCount === torrent.files.length ? bp('bp.game.deselectAll') : bp('bp.game.selectAll')}</button></div>
            <div class="file-list" role="group" aria-label={bp('bp.game.selectFiles')}>
              {#each torrent.files as file, index (`${index}:${file.path}`)}
                <button class="file-row" role="checkbox" aria-checked={Boolean(selectedFiles[index])} data-bp-focus={`game:dialog:file:${index}`} onclick={() => selectedFiles[index] = !selectedFiles[index]}>
                  <span class="check-box" class:on={selectedFiles[index]}>{#if selectedFiles[index]}<Check size="1.76rem" />{/if}</span><span class="file-path">{file.path}</span><span class="file-size">{formattedSize(file.size)}</span>
                </button>
              {/each}
            </div>
            <div class="selected-summary">{bp('bp.game.selectedFiles', { count: selectedCount, size: formattedSize(selectedBytes) })}</div>
            <button class="option-row" role="checkbox" aria-checked={autoInstall} data-bp-focus="game:dialog:auto-install" onclick={() => autoInstall = !autoInstall}>
              <span class="check-box" class:on={autoInstall}>{#if autoInstall}<Check size="1.76rem" />{/if}</span><span><strong>{bp('bp.game.autoInstall')}</strong><small>{bp('bp.game.autoInstallHint')}</small></span>
            </button>
            {#if canElevate}<button class="option-row nested" role="checkbox" aria-checked={elevateAhead} data-bp-focus="game:dialog:elevate" onclick={() => elevateAhead = !elevateAhead}>
              <span class="check-box" class:on={elevateAhead}>{#if elevateAhead}<Check size="1.76rem" />{/if}</span><span><strong>{bp('bp.game.elevateAhead')}</strong><small>{bp('bp.game.elevateAheadHint')}</small></span>
            </button>{/if}
            {#if elevationCheckFailed}<p class="muted">{bp('bp.game.elevationFailed')}</p>{/if}
            {#if dialogError}<div class="dialog-error" role="alert">{dialogError}</div>{/if}
            {#if selectedCount === 0}<p class="dialog-error" role="status">{bp('bp.game.noFilesSelected')}</p>{/if}
            {/if}
            <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:cancel" data-bp-default onclick={() => void closeDialog()}>{bp('bp.game.cancel')}</button><button class="large-button primary" data-bp-focus="game:dialog:start" disabled={!canStartDownload} onclick={() => void startDownload()}>{startingDownload ? bp('bp.game.downloadStarting') : bp('bp.game.downloadStart')}</button></div>
          {/if}
        {:else if dialog === 'screenshot'}
          {@const shot = displayShots.length ? displayShots[screenshotIndex % displayShots.length] : undefined}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.screenshots')}</span><h2 id="bp-game-dialog-title">{title}</h2></div><button class="icon-button" aria-label={bp('bp.game.screenshotClose')} data-bp-focus="game:dialog:screenshot-close" data-bp-default onclick={() => void closeDialog()}><X size="2.2rem" /></button></header>
          {#if shot}
            <div class="screenshot-viewer">
              <button class="large-button secondary screenshot-nav" aria-label={bp('bp.game.screenshotPrevious')} data-bp-focus="game:dialog:screenshot-previous" onclick={() => screenshotIndex = (screenshotIndex + displayShots.length - 1) % displayShots.length}><ChevronLeft size="2.75rem" /></button>
              <figure><img src={shot.url || shot.path} alt="" /><figcaption>{bp('bp.game.screenshotCounter', { current: screenshotIndex + 1, total: displayShots.length })}</figcaption></figure>
              <button class="large-button secondary screenshot-nav" aria-label={bp('bp.game.screenshotNext')} data-bp-focus="game:dialog:screenshot-next" onclick={() => screenshotIndex = (screenshotIndex + 1) % displayShots.length}><ChevronRight size="2.75rem" /></button>
            </div>
            <p class="viewer-hint">{bp('bp.game.screenshotNavigationHint')}</p>
          {/if}
        {:else if dialog === 'description'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.description')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.descriptionDialogTitle')}</h2></div></header>
          <div class="description-reader" bind:this={descriptionReader} role="region" aria-label={bp('bp.game.description')} aria-describedby="bp-game-description-text">
            <p id="bp-game-description-text">{summary}</p>
          </div>
          <div class="description-actions">
            <button class="large-button secondary" data-bp-focus="game:dialog:description-up" aria-label={bp('bp.game.descriptionScrollUp')} onclick={() => scrollDescription('up')}><ArrowUp size="1.98rem" />{bp('bp.game.descriptionScrollUp')}</button>
            <button class="large-button secondary" data-bp-focus="game:dialog:description-down" aria-label={bp('bp.game.descriptionScrollDown')} onclick={() => scrollDescription('down')}><ArrowDown size="1.98rem" />{bp('bp.game.descriptionScrollDown')}</button>
            <button class="large-button primary" data-bp-focus="game:dialog:description-close" data-bp-default onclick={() => void closeDialog()}><X size="1.98rem" />{bp('bp.game.descriptionClose')}</button>
          </div>
        {:else if dialog === 'status' && localGame}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.status')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.statusTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:status-close" data-bp-default onclick={() => void closeDialog()}><X size="2.2rem" /></button></header>
          <div class="status-options">
            <button class="status-option" aria-pressed={!localGame.status} data-bp-focus="game:dialog:status:none" onclick={() => void updateStatus('')}>{bp('bp.game.statusNone')}</button>
            {#each GAME_STATUSES as value (value)}<button class="status-option" aria-pressed={localGame.status === value} data-bp-focus={`game:dialog:status:${value}`} onclick={() => void updateStatus(value)}>{bp(`bp.game.status${value[0].toUpperCase()}${value.slice(1)}` as CatalogMessage)}</button>{/each}
          </div>
          {#if dialogError}<div class="dialog-error" role="alert">{dialogError}</div>{/if}
        {:else if dialog === 'stop'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.stop')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.stopTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:stop-close" data-bp-default onclick={() => void closeDialog()}><X size="2.2rem" /></button></header>
          <p class="dialog-copy">{bp('bp.game.stopWarning')}</p>
          {#if dialogError}<div class="dialog-error" role="alert">{dialogError}</div>{/if}
          <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:stop-cancel" onclick={() => void closeDialog()}>{bp('bp.game.cancel')}</button><button class="large-button danger" data-bp-focus="game:dialog:stop-confirm" onclick={() => void stop()} disabled={stopping}>{bp('bp.game.confirmStop')}</button></div>
        {:else if dialog === 'cancel-download'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.downloads')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.cancelDownloadTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:cancel-download-close" data-bp-default onclick={() => void closeDialog()}><X size="2.2rem" /></button></header>
          <p class="dialog-copy">{bp('bp.game.cancelDownloadText')}</p>
          {#if dialogError}<div class="dialog-error" role="alert">{dialogError}</div>{/if}
          <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:cancel-download-keep" onclick={() => void closeDialog()}>{bp('bp.game.cancel')}</button><button class="large-button danger" data-bp-focus="game:dialog:cancel-download-confirm" onclick={() => void confirmCancelDownload()} disabled={cancelingDownload}>{bp('bp.game.confirmCancelDownload')}</button></div>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .bp-game { position: relative; min-height: 100%; color: var(--text); }
  .game-content { max-width: 176rem; margin: 0 auto; padding: 2.2rem clamp(2.2rem, 4vw, 6.6rem) 5.5rem; }
  .page-head { display: flex; align-items: center; gap: 2.2rem; margin-bottom: 2.2rem; }
  .head-tabs { display: flex; align-items: center; gap: .88rem; }
  .large-button { min-height: 6.16rem; display: inline-flex; align-items: center; justify-content: center; gap: .99rem; padding: 0 1.98rem; border: 1px solid transparent; border-radius: var(--radius-control); background: var(--surface-2); color: var(--text); font-size: 1.705rem; font-weight: 700; line-height: 1.2; text-align: center; cursor: pointer; transition: transform 120ms ease, border-color 120ms ease, background 120ms ease; }
  .large-button:hover:not(:disabled), .tab:hover, .status-option:hover { border-color: color-mix(in srgb, var(--text) 35%, transparent); }
  .large-button.primary { background: var(--accent); color: var(--accent-on, white); }
  .large-button.secondary { border-color: var(--border); background: color-mix(in srgb, var(--surface-2) 86%, transparent); }
  .large-button.danger { background: color-mix(in srgb, var(--danger) 84%, black); color: white; }
  .large-button:disabled { opacity: .5; cursor: default; }
  .large-button[aria-busy='true'] { cursor: progress; }
  :global([data-bp-focus]:focus-visible) { outline: 3px solid var(--accent-ring); outline-offset: 4px; }
  .back-button { min-height: 5.28rem; padding: 0 1.54rem; font-size: 1.485rem; }
  .tab { min-height: 5.28rem; display: inline-flex; align-items: center; gap: .88rem; padding: 0 1.65rem; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--surface); color: var(--text-2); font-size: 1.595rem; font-weight: 700; cursor: pointer; }
  .tab.selected { border-color: var(--accent-bright); background: color-mix(in srgb, var(--accent) 18%, var(--surface)); color: var(--text); }
  .tab span { min-width: 2.53rem; padding: .22rem .55rem; border-radius: 999px; background: var(--surface-3); color: var(--text-3); font-size: 1.32rem; text-align: center; }
  .hero { position: relative; isolation: isolate; display: grid; grid-template-columns: minmax(19.8rem, 28.6rem) minmax(0, 1fr); gap: clamp(2.64rem, 4vw, 6.6rem); align-items: center; min-height: 50.6rem; padding: clamp(2.64rem, 4vw, 5.5rem); overflow: hidden; border: 1px solid var(--border); border-radius: 2.2rem; background-color: var(--surface); background-size: cover; background-position: center; }
  .hero-cover { width: 100%; max-width: 26.4rem; overflow: hidden; border-radius: 1.54rem; box-shadow: 0 2.2rem 5.5rem rgba(0,0,0,.38); }
  .hero-info { display: flex; min-width: 0; flex-direction: column; align-items: flex-start; gap: 1.54rem; }
  .eyebrow, .section-kicker { color: var(--accent-text); font-size: 1.375rem; font-weight: 800; letter-spacing: .15em; text-transform: uppercase; }
  h1 { max-width: 96.8rem; margin: 0; font-size: clamp(3.74rem, 5vw, 7.7rem); line-height: 1.02; letter-spacing: -.04em; text-wrap: balance; }
  .meta-line { margin: 0; color: var(--text-2); font-size: 1.815rem; }
  .launch-note { margin: 1.1rem 0 0; color: var(--text-2); font-size: 1.65rem; }
  .genre-list, .badges { display: flex; flex-wrap: wrap; gap: .88rem; }
  .genre-list span, .badge { min-height: 3.52rem; display: inline-flex; align-items: center; gap: .77rem; padding: 0 1.1rem; border: 1px solid var(--border); border-radius: 999px; background: color-mix(in srgb, var(--surface) 75%, transparent); color: var(--text-2); font-size: 1.375rem; font-weight: 650; }
  .badge.installed { border-color: color-mix(in srgb, var(--success) 45%, var(--border)); color: var(--success); }
  .badge.running { border-color: color-mix(in srgb, var(--accent) 50%, var(--border)); color: var(--accent-text); }
  .badge.status { color: var(--text); }
  .dot { width: .88rem; height: .88rem; border-radius: 50%; background: currentColor; }
  .hero-actions { display: flex; flex-wrap: wrap; gap: 1.1rem; margin-top: 1.1rem; }
  .page-error, .dialog-error { padding: 1.32rem 1.65rem; border: 1px solid color-mix(in srgb, var(--danger) 45%, var(--border)); border-radius: 1.1rem; background: color-mix(in srgb, var(--danger) 10%, var(--surface)); color: var(--danger); font-size: 1.595rem; line-height: 1.4; }
  .page-error { margin-top: 1.65rem; }
  .state-card, .description-card, .screenshots-card, .release-section { margin-top: 2.2rem; padding: 2.42rem; border: 1px solid var(--border); border-radius: 1.76rem; background: var(--surface); }
  .state-heading, .section-title { display: flex; align-items: center; justify-content: space-between; gap: 2.2rem; }
  .state-heading h2, .section-title h2, .description-card h2, .screenshots-card h2 { margin: .55rem 0 0; font-size: 2.42rem; line-height: 1.2; }
  .state-label { color: var(--text-2); font-size: 1.595rem; text-align: right; }
  .progress-unknown { margin-top: 2.2rem; }
  .progress-track { height: 1.1rem; margin-top: 2.2rem; overflow: hidden; border-radius: 999px; background: var(--surface-3); }
  .progress-track span { display: block; height: 100%; border-radius: inherit; background: var(--accent-bright); transition: width 200ms ease; }
  .progress-foot { display: flex; justify-content: space-between; gap: 2.2rem; margin-top: .88rem; color: var(--text-3); font-size: 1.43rem; font-variant-numeric: tabular-nums; }
  .state-actions { display: flex; flex-wrap: wrap; gap: 1.1rem; margin-top: 1.65rem; }
  .install-card { border-color: color-mix(in srgb, var(--accent) 35%, var(--border)); }
  .install-error { color: var(--danger); font-size: 1.54rem; }
  .detail-layout { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(30.8rem, .85fr); gap: 2.2rem; margin-top: 2.2rem; }
  .description-card, .screenshots-card { min-width: 0; margin: 0; }
  .summary { margin: 1.54rem 0 0; color: var(--text-2); font-size: 1.705rem; line-height: 1.65; white-space: pre-line; }
  .summary-preview { display: -webkit-box; overflow: hidden; -webkit-box-orient: vertical; -webkit-line-clamp: 5; line-clamp: 5; }
  .description-open { margin-top: 1.65rem; }
  .detail-extras { display: grid; gap: 2.2rem; margin-top: 2.2rem; }
  .requirement-columns { display: grid; grid-template-columns: repeat(auto-fit, minmax(30.8rem, 1fr)); gap: 2.2rem; margin-top: 1.54rem; }
  .requirement-columns h3 { margin: 0 0 .88rem; color: var(--text-3); font-size: 1.54rem; font-weight: 600; }
  .requirement-list { display: flex; flex-direction: column; margin: 0; }
  .requirement-list div { display: flex; gap: 1.54rem; padding: .88rem 0; border-top: 1px solid var(--border); font-size: 1.54rem; line-height: 1.5; }
  .requirement-list dt { flex: 0 0 15.4rem; color: var(--text-3); }
  .requirement-list dd { flex: 1; min-width: 0; margin: 0; color: var(--text-2); overflow-wrap: anywhere; }
  .dlc-list { display: flex; flex-direction: column; gap: .66rem; margin: 1.54rem 0 0; padding: 0; list-style: none; color: var(--text-2); font-size: 1.595rem; }
  .muted { color: var(--text-3); font-size: 1.595rem; line-height: 1.5; }
  .screenshots { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.1rem; margin-top: 1.54rem; }
  .shot { display: block; overflow: hidden; width: 100%; padding: 0; aspect-ratio: 16 / 9; border: 0; border-radius: 1.1rem; background: var(--surface-3); cursor: pointer; }
  .bp-dialog.screenshot-dialog { width: min(162.8rem, 100%); height: min(92vh, 110rem); max-height: 92vh; overflow: hidden; }
  .screenshot-viewer { display: grid; min-height: 0; flex: 1; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 1.65rem; }
  .screenshot-viewer figure { display: flex; min-width: 0; height: 100%; flex-direction: column; align-items: center; justify-content: center; gap: 1.1rem; margin: 0; }
  .screenshot-viewer img { display: block; max-width: 100%; max-height: 72vh; object-fit: contain; }
  .screenshot-viewer figcaption, .viewer-hint { color: var(--text-3); font-size: 1.43rem; }
  .viewer-hint { margin: 0; text-align: center; }
  .screenshot-nav { width: 6.38rem; min-height: 6.38rem; padding: 0; }
  .description-dialog { width: min(96.8rem, 100%); }
  .description-reader { min-height: 22rem; max-height: min(58vh, 72.6rem); overflow: auto; padding: 2.2rem; border: 1px solid var(--border); border-radius: 1.32rem; background: var(--surface); color: var(--text-2); font-size: 1.815rem; line-height: 1.7; }
  .description-reader p { margin: 0; white-space: pre-line; }
  .description-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: .88rem; }
  @media (prefers-reduced-motion: reduce) { .description-reader { scroll-behavior: auto; } }
  .section-title { margin-bottom: 1.65rem; }
  .loading-inline { color: var(--text-3); font-size: 1.54rem; }
  .release-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1.32rem; }
  .release-card { min-width: 0; display: flex; flex-direction: column; align-items: flex-start; gap: .99rem; padding: 1.76rem; border: 1px solid var(--border); border-radius: 1.54rem; background: var(--surface-2); color: var(--text); text-align: left; cursor: pointer; transition: transform 120ms ease, border-color 120ms ease; }
  .release-card:hover:not(:disabled) { border-color: var(--accent-bright); }
  .release-card:disabled { opacity: .6; cursor: default; }
  .release-card.unavailable { opacity: .4; }
  .release-heading { display: flex; width: 100%; align-items: center; justify-content: space-between; gap: 1.1rem; }
  .release-heading strong { min-width: 0; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; font-size: 1.925rem; }
  .release-group { grid-column: 1 / -1; margin: 1.1rem 0 0; color: var(--text-3); font-size: 1.43rem; font-weight: 700; }
  .console-chip { padding: .385rem .715rem; border-radius: 999px; background: var(--surface-3); color: var(--text-2); font-size: 1.21rem; font-weight: 800; }
  .new-badge { padding: .385rem .715rem; border-radius: 999px; background: color-mix(in srgb, var(--accent) 20%, var(--surface)); color: var(--accent-text); font-size: 1.21rem; font-weight: 800; }
  .release-name { display: -webkit-box; overflow: hidden; color: var(--text-2); font-size: 1.485rem; line-height: 1.4; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; }
  .release-edition { color: var(--text-3); font-size: 1.375rem; }
  .release-info { display: flex; flex-wrap: wrap; gap: .77rem 1.32rem; color: var(--text-3); font-size: 1.32rem; }
  .release-source { max-width: 100%; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; color: var(--text-3); font-size: 1.32rem; }
  .release-cta { display: flex; width: 100%; align-items: center; justify-content: space-between; margin-top: .33rem; padding-top: 1.1rem; border-top: 1px solid var(--border); color: var(--accent-text); font-size: 1.595rem; font-weight: 750; }
  .release-unavailable { color: var(--danger); font-size: 1.43rem; }
  .notice { display: flex; align-items: center; justify-content: space-between; gap: 1.1rem; padding: 1.54rem; border-radius: 1.1rem; background: var(--surface-2); color: var(--text-2); font-size: 1.54rem; }
  .notice.error { color: var(--danger); }
  .bp-empty { display: flex; min-height: 33rem; flex-direction: column; align-items: center; justify-content: center; gap: 1.65rem; padding: 3.3rem; border: 1px dashed var(--border); border-radius: 1.65rem; text-align: center; }
  .bp-empty h1, .bp-empty h2 { margin: 0; font-size: 2.75rem; }
  .bp-empty.small { min-height: 15.4rem; }
  .loading-state { display: flex; min-height: 30.8rem; flex-direction: column; align-items: center; justify-content: center; gap: 1.65rem; color: var(--text-2); font-size: 1.76rem; }
  .loading-state.compact { min-height: 15.4rem; flex-direction: row; justify-content: flex-start; }
  .spinner { width: 3.3rem; height: 3.3rem; flex: 0 0 auto; border: 3px solid color-mix(in srgb, var(--accent) 22%, transparent); border-top-color: var(--accent-bright); border-radius: 50%; animation: spin 850ms linear infinite; }
  /* The same ring in the colour of the button it turns in: a busy Launch keeps its full colour. */
  .spinner.in-button { width: 2.09rem; height: 2.09rem; border-color: color-mix(in srgb, currentColor 28%, transparent); border-top-color: currentColor; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .dialog-backdrop { position: fixed; z-index: var(--z-bp-dialog); inset: 0; display: grid; place-items: center; padding: 2.2rem; background: rgba(0,0,0,.76); }
  .bp-dialog { display: flex; width: min(96.8rem, 100%); max-height: min(90vh, 110rem); flex-direction: column; gap: 1.65rem; overflow: auto; padding: 2.64rem; border: 1px solid var(--border); border-radius: 1.98rem; background: var(--surface-2); box-shadow: 0 3.3rem 8.8rem rgba(0,0,0,.5); }
  .dialog-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 2.2rem; }
  .dialog-head h2 { margin: .55rem 0 0; font-size: 2.75rem; }
  .icon-button { width: 5.28rem; height: 5.28rem; display: grid; flex: 0 0 auto; place-items: center; border: 1px solid var(--border); border-radius: 1.1rem; background: var(--surface-2); color: var(--text); cursor: pointer; }
  .torrent-summary { display: flex; align-items: center; justify-content: space-between; gap: 2.2rem; font-size: 1.595rem; }
  .torrent-summary strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .torrent-summary span { flex: 0 0 auto; color: var(--text-3); }
  .destination-card { display: flex; align-items: center; justify-content: space-between; gap: 1.54rem; padding: 1.43rem; border: 1px solid var(--border); border-radius: 1.21rem; background: var(--surface); }
  .destination-card > div { display: flex; min-width: 0; flex-direction: column; gap: .44rem; }
  .field-label { color: var(--text-3); font-size: 1.375rem; font-weight: 700; }
  .path { overflow: hidden; color: var(--text-2); font-size: 1.375rem; text-overflow: ellipsis; white-space: nowrap; }
  .destination-actions { display: flex; flex-wrap: wrap; gap: .77rem; }
  .destination-card .large-button { min-height: 4.95rem; flex: 0 0 auto; padding-inline: 1.32rem; font-size: 1.375rem; }
  .file-heading { display: flex; align-items: center; justify-content: space-between; gap: 1.1rem; }
  .text-button { min-height: 4.18rem; padding: 0 .88rem; background: none; color: var(--accent-text); font-size: 1.43rem; font-weight: 700; cursor: pointer; }
  .file-list { display: flex; max-height: 27.5rem; flex-direction: column; gap: .55rem; overflow: auto; padding: .55rem; border: 1px solid var(--border); border-radius: 1.21rem; background: var(--surface); }
  .file-row { display: flex; min-height: 5.28rem; align-items: center; gap: 1.1rem; padding: .55rem .88rem; border: 1px solid transparent; border-radius: .88rem; background: transparent; color: var(--text); text-align: left; cursor: pointer; }
  .file-row:hover { background: var(--surface-2); }
  .check-box { width: 2.64rem; height: 2.64rem; display: grid; flex: 0 0 auto; place-items: center; border: 1px solid var(--border); border-radius: .55rem; color: var(--accent-on, white); }
  .check-box.on { border-color: var(--accent-bright); background: var(--accent); color: var(--accent-on); }
  .file-path { min-width: 0; flex: 1; overflow: hidden; font-size: 1.375rem; text-overflow: ellipsis; white-space: nowrap; }
  .file-size { flex: 0 0 auto; color: var(--text-3); font-size: 1.32rem; font-variant-numeric: tabular-nums; }
  .selected-summary { color: var(--text-3); font-size: 1.375rem; text-align: right; }
  .option-row { display: flex; align-items: center; gap: 1.1rem; padding: 1.1rem; border: 1px solid transparent; border-radius: 1.1rem; background: var(--surface); color: var(--text); text-align: left; cursor: pointer; }
  .option-row.nested { margin-left: 3.74rem; }
  .option-row > span:last-child { display: flex; flex-direction: column; gap: .385rem; }
  .option-row strong { font-size: 1.485rem; }
  .option-row small { color: var(--text-3); font-size: 1.265rem; line-height: 1.4; }
  .dialog-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 1.1rem; margin-top: .55rem; }
  .dialog-copy { margin: 0; color: var(--text-2); font-size: 1.76rem; line-height: 1.5; }
  .status-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .88rem; }
  .status-option { min-height: 5.94rem; padding: 1.1rem 1.43rem; border: 1px solid var(--border); border-radius: 1.1rem; background: var(--surface); color: var(--text); font-size: 1.65rem; font-weight: 650; cursor: pointer; }
  .status-option[aria-pressed="true"] { border-color: var(--accent-bright); background: color-mix(in srgb, var(--accent) 16%, var(--surface)); }
  @media (max-width: 900px) { .hero { grid-template-columns: 19.8rem minmax(0, 1fr); min-height: 41.8rem; } .release-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .detail-layout { grid-template-columns: 1fr; } }
  @media (max-width: 640px) { .game-content { padding-inline: 1.43rem; } .page-head { align-items: stretch; flex-direction: column; } .hero { grid-template-columns: minmax(0, 1fr); justify-items: center; padding: 2.2rem; text-align: center; } .hero-cover { max-width: 19.8rem; } .hero-info { align-items: center; } .hero-actions { justify-content: center; } .release-grid { grid-template-columns: 1fr; } .state-heading, .destination-card { align-items: flex-start; flex-direction: column; } .state-label { text-align: left; } .dialog-backdrop { padding: .88rem; } .bp-dialog { max-height: 96vh; padding: 1.65rem; } .screenshot-dialog { width: 100%; height: 96vh; max-height: 96vh; } .screenshot-viewer { grid-template-columns: auto minmax(0, 1fr) auto; gap: .55rem; } .screenshot-nav { width: 4.62rem; min-height: 4.62rem; } .screenshot-viewer img { max-height: 72vh; } .description-reader { min-height: 17.6rem; max-height: 60vh; padding: 1.65rem; } .description-actions .large-button { min-width: 0; flex: 1; padding-inline: .88rem; font-size: 1.43rem; } .dialog-actions .large-button { flex: 1; } }
</style>
