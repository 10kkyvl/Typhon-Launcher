import { createDialogLifetime } from '../../components/dialogLifetime';
import { onDestroy, tick } from 'svelte';
import { galleryShots, pickHero, primaryAction } from '../../game/view';
import { genreLabel } from '../../metadata/labels';
import { activeDownload, activeInstall, downloadActive, gameDownloads, gameInstalls, gameOwner } from '../../game/transfers';
import { consoleGroupStart, consoleOrigin, firstWebUrl, orderReleases, sharedPlatform, splitReleases } from '../../game/releases';
import { dlcView, requirementColumns } from '../../game/extras';
import type { GameStatus } from '../../game/status';
import { msg, type Params } from '../../i18n';
import { installStatusLabels, installations } from '../../stores/install';
import { downloads } from '../../stores/downloads';
import { libraryIndex, runningGames } from '../../stores/library';
import { addCatalogGame, launchesInFlight, setFavorite, setStatus, stopGame } from '../../services/library';
import { downloadCommand } from '../downloadCommand';
import type { Download as DownloadItem } from '../../services/downloads';
import { openStoreLink, type StoreId } from '../../services/metadata';
import { canPlay } from '../../library/launch';
import type { BigPictureCommand } from '../input';
import { focusControl } from '../navigation';
import type { RequestText } from '../contracts';
import { bytesSize, progressPercent } from '../../utils/format';
import { installErrorText } from '../../install/installErrors';
import { metadataErrorText } from '../../metadata/metadataErrors';
import { actionErrorText, lateErrorText, lateGameErrorText } from '../../library/errors';
import { toast } from '../../stores/toasts';
import { bigpictureCatalog } from '../../i18n/catalog/en/bigpictureCatalog';
import { createGameDetails } from './gameDetails.svelte';
import { createGameDownloadPrompt } from './gameDownloadPrompt.svelte';
import { fromStore } from 'svelte/store';

/** Coordinates the game, its actions and the focus shared by the inline dialogs. */
export function createGameScreen(host: {
  readonly id: string;
  ondownloads(): void;
  onlaunch(id: string): Promise<boolean>;
  requestText: RequestText;
  bp(key: keyof typeof bigpictureCatalog, params?: Params): string;
}) {
  const { bp } = host;
  const downloadsView = fromStore(downloads);
  const installationsView = fromStore(installations);
  const launchesInFlightView = fromStore(launchesInFlight);
  const libraryView = fromStore(libraryIndex);
  const runningGamesView = fromStore(runningGames);
  type Dialog = 'download' | 'status' | 'stop' | 'cancel-download' | 'screenshot' | 'description' | null;

  let activeTab = $state<'overview' | 'releases'>('overview');
  let pageError = $state('');
  const dialogLifetime = createDialogLifetime();
  let dialog = $state<Dialog>(null);
  let dialogRoot: HTMLElement | undefined = $state();
  let dialogReturnFocus = '';
  let cancelDownloadId = '';
  let dialogError = $state('');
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
  let alive = true;

  const details = createGameDetails({
    get id() { return host.id; },
    get library() { return libraryView.current; },
    reset() { activeTab = 'overview'; pageError = ''; },
  });
  const localGame = $derived(details.localGame);
  const metadata = $derived(details.metadata);
  const catalogGame = $derived(details.catalogGame);
  const canonicalId = $derived(details.canonicalId);
  const title = $derived(localGame?.title || metadata?.game.title || catalogGame?.title || bp('bp.game.unknownTitle'));
  const running = $derived(Boolean(localGame && runningGamesView.current.has(localGame.id)));
  // A launch from this page or from another screen: Play stays focused and busy, and ignores presses.
  // The desktop page's and the library's rule: an installed game with nothing to start offers no Launch.
  const launchable = $derived(Boolean(localGame && canPlay(localGame)));
  const launchBusy = $derived(launching || Boolean(localGame && launchesInFlightView.current.has(localGame.id)));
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
  const availableReleases = $derived(details.releaseGroups.filter((group) => group.release.availability !== 'removed'));
  const releaseSplit = $derived(splitReleases(availableReleases));
  const orderedReleases = $derived(orderReleases(details.releaseGroups));
  const consoleStart = $derived(consoleGroupStart(details.releaseGroups));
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
  const owner = $derived(gameOwner(host.id, localGame, catalogGame, metadata?.game));
  const downloadRows = $derived(gameDownloads(downloadsView.current, owner));
  const installRows = $derived(gameInstalls(installationsView.current, downloadRows, owner.libraryId));
  const pendingDownload = $derived(activeDownload(downloadRows));
  const pendingInstall = $derived(activeInstall(installRows));
  const currentDownload = $derived(pendingDownload ?? downloadRows[0]);
  const currentInstall = $derived(pendingInstall ?? installRows[0]);
  // A finished row cannot hide a transfer that still needs the player's attention.
  const transferRunning = $derived(Boolean(pendingDownload || pendingInstall));

  const prompt = createGameDownloadPrompt({
    get root() { return dialogRoot; },
    get open() { return dialog === 'download'; },
    show() { showDialog('download'); },
    capture: dialogLifetime.capture,
    close: closeDialog,
    requestText: (input) => host.requestText(input),
  });

  onDestroy(() => { alive = false; });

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
    if (prompt.startingDownload) return;
    dialogLifetime.advance();
    const closing = dialog;
    dialog = null;
    if (closing === 'download') prompt.reset();
    await tick();
    if (dialogReturnFocus) focusKey(dialogReturnFocus);
    dialogReturnFocus = '';
  }

  function handleCommand(command: BigPictureCommand): boolean {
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
      activeTab = command === 'previous' || details.sideloaded ? 'overview' : 'releases';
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
    if (!localGame || !details.installed || !launchable || running || launchBusy) return;
    const gameTitle = localGame.title;
    launching = true;
    pageError = '';
    try {
      await host.onlaunch(localGame.id);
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
    if (details.sideloaded) return;
    activeTab = 'releases';
  }

  async function beginDownload(releaseId: string) {
    if (transferRunning) {
      host.ondownloads();
      return;
    }
    const picked = details.releaseGroups.find((group) => group.release.id === releaseId);
    const origin = picked ? consoleOrigin(picked.release, title, firstWebUrl(catalogGame?.coverUrl, metadata?.cover, localGame?.cover), canonicalId) : {};
    await prompt.begin(releaseId, origin);
  }

  async function requestCancelDownload() {
    if (!currentDownload || !downloadActive(currentDownload.status)) return;
    cancelDownloadId = currentDownload.id;
    showDialog('cancel-download');
  }

  async function confirmCancelDownload() {
    if (!cancelDownloadId || cancelingDownload) return;
    const current = dialogLifetime.capture();
    cancelingDownload = true;
    dialogError = '';
    try {
      await downloadCommand(cancelDownloadId, 'cancel');
      if (!current()) return;
      cancelDownloadId = '';
      await closeDialog();
    } catch (error) {
      const failure = installErrorText(error, bp('bp.game.cancelDownloadFailed'));
      if (current()) dialogError = failure;
      else toast(failure, 'danger');
    } finally {
      cancelingDownload = false;
    }
  }

  async function setDownloadPaused(paused: boolean) {
    if (!currentDownload || changingDownloadState) return;
    const downloadId = currentDownload.id;
    changingDownloadState = true;
    try {
      await downloadCommand(downloadId, paused ? 'resume' : 'pause');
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
    if (currentInstall.status === 'cancelled') return msg('downloads.done.cancelled');
    if (currentInstall.status === 'interrupted') return msg('downloads.done.interrupted');
    return installStatusLabels(currentInstall.status);
  }

  function formattedSize(value: number) {
    return bytesSize(value);
  }

  return {
    details, prompt, handleCommand,
    get activeTab() { return activeTab; },
    set activeTab(value) { activeTab = value; },
    get pageError() { return pageError; },
    set pageError(value) { pageError = value; },
    get dialog() { return dialog; },
    get dialogRoot() { return dialogRoot; },
    set dialogRoot(value) { dialogRoot = value; },
    get dialogError() { return dialogError; },
    set dialogError(value) { dialogError = value; },
    get addingToLibrary() { return addingToLibrary; },
    get changingStatus() { return changingStatus; },
    get changingFavorite() { return changingFavorite; },
    get stopping() { return stopping; },
    get changingDownloadState() { return changingDownloadState; },
    get cancelingDownload() { return cancelingDownload; },
    get screenshotIndex() { return screenshotIndex; },
    set screenshotIndex(value) { screenshotIndex = value; },
    get dlcExpanded() { return dlcExpanded; },
    set dlcExpanded(value) { dlcExpanded = value; },
    get descriptionReader() { return descriptionReader; },
    set descriptionReader(value) { descriptionReader = value; },
    get localGame() { return localGame; },
    get metadata() { return metadata; },
    get catalogGame() { return catalogGame; },
    get canonicalId() { return canonicalId; },
    get title() { return title; },
    get running() { return running; },
    get launchable() { return launchable; },
    get launchBusy() { return launchBusy; },
    get cover() { return cover; },
    get hero() { return hero; },
    get displayShots() { return displayShots; },
    get requirements() { return requirements; },
    get dlc() { return dlc; },
    get summary() { return summary; },
    get gameMeta() { return gameMeta; },
    get genres() { return genres; },
    get availableReleases() { return availableReleases; },
    get orderedReleases() { return orderedReleases; },
    get consoleStart() { return consoleStart; },
    get heroDownloadLabel() { return heroDownloadLabel; },
    get currentDownload() { return currentDownload; },
    get currentInstall() { return currentInstall; },
    get transferRunning() { return transferRunning; },
    showDialog, openScreenshot, openDescription, scrollDescription,
    closeDialog, addToLibrary, openStore, toggleFavorite,
    updateStatus, launch, stop, openReleases,
    beginDownload, requestCancelDownload, confirmCancelDownload, setDownloadPaused,
    downloadStatus, installStatusText, formattedSize,
  };
}
