import { onDestroy, tick } from 'svelte';
import { msg } from '../../i18n';
import { settings } from '../../stores/settings';
import type { DownloadOrigin, TorrentInfo } from '../../services/downloads';
import { appInfo, elevationSupported, type AppInfo } from '../../services/system';
import { offerElevateAhead } from '../../services/install';
import { selectFolder } from '../../services/settings';
import { GameDownloadFlow } from '../gameDownload';
import { focusControl } from '../navigation';
import type { RequestText } from '../contracts';
import { installErrorText } from '../../install/installErrors';
import { sourceErrorText } from '../../sources/sourceErrors';
import { fromStore } from 'svelte/store';

/** Temporary metadata, file selection and focus belong to one release prompt. */
export function createGameDownloadPrompt(host: {
  readonly root: HTMLElement | undefined;
  readonly open: boolean;
  show(): void;
  capture(): () => boolean;
  close(): Promise<void>;
  requestText: RequestText;
}) {
  const config = fromStore(settings);
  type DownloadStep = 'preparing' | 'fetching' | 'files' | 'prepare-error' | 'fetch-error';

  const downloadFlow = new GameDownloadFlow();

  let pendingReleaseId = $state('');
  let consoleDownload = $state<DownloadOrigin>({});
  let downloadStep = $state<DownloadStep>('preparing');
  let dialogError = $state('');
  let torrent = $state<TorrentInfo | null>(null);
  let selectedFiles = $state<boolean[]>([]);
  let customDestination = $state<string>();
  const destination = $derived(customDestination ?? config.current?.downloadsPath ?? '');
  let autoInstall = $state(false);
  let elevateAhead = $state(false);
  let platform = $state<AppInfo | null>(null);
  let elevationCheckFailed = $state(false);
  let startingDownload = $state(false);
  // The files came back after a Start Go answered with nothing waiting: Start has to be pressed again.
  let restartNeeded = $state(false);

  const selectedPaths = $derived((torrent?.files ?? []).filter((_, index) => selectedFiles[index]).map((file) => file.path));
  const selectedCount = $derived(selectedFiles.filter(Boolean).length);
  const selectedBytes = $derived((torrent?.files ?? []).reduce((total, file, index) => total + (selectedFiles[index] ? file.size : 0), 0));
  const canElevate = $derived(offerElevateAhead({ elevationSupported: Boolean(platform && elevationSupported(platform)), autoInstall, paths: selectedPaths }));
  const startReason = $derived(
    !config.current?.libraryPath ? 'bp.game.librarySetupRequired'
    : !destination.trim() ? 'bp.game.downloadDestinationTitle'
    : selectedCount === 0 ? 'bp.game.noFilesSelected'
    : '',
  );

  onDestroy(() => { void downloadFlow.cancel(); });

  function reset() {
    void downloadFlow.cancel();
    pendingReleaseId = '';
    torrent = null;
    selectedFiles = [];
    restartNeeded = false;
    dialogError = '';
  }

  async function begin(releaseId: string, origin: DownloadOrigin) {
    pendingReleaseId = releaseId;
    dialogError = '';
    consoleDownload = origin;
    downloadStep = 'preparing';
    torrent = null;
    selectedFiles = [];
    restartNeeded = false;
    const currentSettings = config.current;
    customDestination = undefined;
    autoInstall = currentSettings?.autoInstall ?? false;
    elevateAhead = currentSettings?.elevateAhead ?? false;
    platform = null;
    elevationCheckFailed = false;
    host.show();
    const current = host.capture();
    void loadPlatform(current);
    const result = await downloadFlow.prepare(releaseId, (phase) => { downloadStep = phase; });
    if (current()) applyDownloadResult(result);
  }

  async function retry() {
    if (downloadStep !== 'fetch-error' && downloadStep !== 'prepare-error') return;
    const current = host.capture();
    const result = await downloadFlow.retry((phase) => { downloadStep = phase; });
    if (current()) applyDownloadResult(result);
  }

  async function loadPlatform(current: () => boolean) {
    try {
      const info = await appInfo();
      if (current()) platform = info;
    } catch {
      if (!current()) return;
      platform = null;
      elevationCheckFailed = true;
    }
  }

  function applyDownloadResult(result: Awaited<ReturnType<GameDownloadFlow['prepare']>>) {
    if (result.kind === 'stale' || !host.open) return;
    if (result.kind === 'error') {
      downloadStep = result.phase;
      restartNeeded = false;
      dialogError = result.phase === 'prepare-error'
        ? sourceErrorText(result.error, msg('bp.game.prepareFailed'))
        : installErrorText(result.error, msg('bp.game.downloadFetchFailed'));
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
    const current = host.capture();
    await tick();
    if (!current() || !host.open || !host.root) return;
    const active = document.activeElement;
    const lost = !active || active === document.body || active === host.root || !active.isConnected;
    if (!lost && active !== parkedFocus) return;
    const wanted = key ? host.root.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]:not(:disabled)`) : null;
    focusControl(wanted ?? host.root.querySelector<HTMLButtonElement>('[data-bp-default]') ?? host.root.querySelector<HTMLButtonElement>('[data-bp-focus]:not(:disabled)') ?? undefined);
    parkedFocus = key ? null : document.activeElement;
  }

  async function changeDestination() {
    const current = host.capture();
    const value = await host.requestText({
      title: msg('bp.game.downloadDestinationTitle'),
      initialValue: destination,
      maxLength: 2048,
    });
    if (!current() || value === null) return;
    customDestination = value.trim();
  }

  async function browseDestination() {
    const current = host.capture();
    try {
      const path = await selectFolder(msg('bp.game.downloadDestinationTitle'));
      if (current() && path) customDestination = path;
    } catch {
      if (current()) dialogError = msg('bp.game.errorFallback');
    }
  }

  function toggleAllFiles() {
    if (!torrent) return;
    const select = selectedCount !== torrent.files.length;
    selectedFiles = torrent.files.map(() => select);
  }

  async function startDownload() {
    if (!torrent || startReason || startingDownload) return;
    const current = host.capture();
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
          if (!current()) return;
          startingDownload = false;
          downloadStep = phase;
          void keepDialogFocus();
        },
      );
      if (!current()) return;
      startingDownload = false;
      if (result.kind === 'started') {
        await host.close();
        return;
      }
      applyDownloadResult(result);
      await keepDialogFocus('game:dialog:start');
    } catch (error) {
      if (current()) dialogError = installErrorText(error, msg('bp.game.downloadStartFailed'));
    } finally {
      if (current()) startingDownload = false;
    }
  }

  return {
    get pendingReleaseId() { return pendingReleaseId; },
    get consoleDownload() { return consoleDownload; },
    get downloadStep() { return downloadStep; },
    get torrent() { return torrent; },
    get selectedFiles() { return selectedFiles; },
    get destination() { return destination; },
    get autoInstall() { return autoInstall; },
    set autoInstall(value) { autoInstall = value; },
    get elevateAhead() { return elevateAhead; },
    set elevateAhead(value) { elevateAhead = value; },
    get elevationCheckFailed() { return elevationCheckFailed; },
    get startingDownload() { return startingDownload; },
    get restartNeeded() { return restartNeeded; },
    get selectedCount() { return selectedCount; },
    get selectedBytes() { return selectedBytes; },
    get canElevate() { return canElevate; },
    get startReason() { return startReason; },
    get dialogError() { return dialogError; },
    begin, reset, retry, changeDestination, browseDestination, toggleAllFiles, startDownload,
  };
}
