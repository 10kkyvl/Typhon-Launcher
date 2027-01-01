import { focusControl } from '../navigation';
import { cancelFetchMetadata, discardMetadata, fetchMetadata, selectTorrentFile, startDownloadFrom, type TorrentInfo } from '../../services/downloads';
import { selectFolder } from '../../services/settings';
import { appInfo, elevationSupported, type AppInfo } from '../../services/system';
import { settings } from '../../stores/settings';
import { t } from '../../i18n';
import { choicesByPath, keptChoices, nothingWaiting } from '../gameDownload';
import { fromStore } from 'svelte/store';
import { actionKey, type TransferHost } from './transferHost';

/** A metadata reservation survives one add flow, including a retry after Start. */
export function createDownloadEntry(host: TransferHost) {
  const settingsView = fromStore(settings);
  const tView = fromStore(t);

  let addSession = $state(0);
  let metadataRequest = 0;
  let metadataFlight: Promise<void> = Promise.resolve();
  const startingHashes = new Set<string>();

  let torrentSource = $state('');
  let torrentInfo = $state<TorrentInfo | null>(null);
  let selectedFiles = $state<boolean[]>([]);
  let pendingMetadataHash = '';
  // Set by a Start Go answered with nothing waiting: the choices by path the next fetch keeps, which
  // a Retry of a failed fetch keeps too. After that fetch Start has to be pressed again.
  let keptFiles: Map<string, boolean> | null = null;
  let restartNeeded = $state(false);
  let downloadDestination = $state('');
  let autoInstall = $state(false);
  let elevateAhead = $state(false);
  let platformInfo = $state<AppInfo | null>(null);
  const selectedFilesCount = $derived(selectedFiles.filter(Boolean).length);
  const startReason = $derived(
    !downloadDestination.trim() ? tView.current('modals.addDownloadChooseFolder')
    : !selectedFilesCount ? tView.current('bp.game.noFilesSelected')
    : '',
  );
  const selectedFilesSize = $derived((torrentInfo?.files ?? []).reduce((sum, file, index) => sum + (selectedFiles[index] ? file.size : 0), 0));
  const allFilesSelected = $derived(selectedFiles.length > 0 && selectedFilesCount === selectedFiles.length);
  const selectedPaths = $derived((torrentInfo?.files ?? []).filter((_, index) => selectedFiles[index]).map((file) => file.path));
  const canElevateAhead = $derived(
    autoInstall && platformInfo !== null && elevationSupported(platformInfo) &&
      selectedPaths.some((path) => /\.(?:exe|msi)$/i.test(path)),
  );

  function addActionKey(action: string) {
    return actionKey('add', String(addSession), action);
  }

  function discardMetadataSafely(infoHash: string) {
    if (infoHash) void discardMetadata(infoHash).catch(() => undefined);
  }

  function cancelMetadataSafely(source: string) {
    if (source) void cancelFetchMetadata(source).catch(() => undefined);
  }

  function discardPendingTorrent() {
    metadataRequest++;
    if (host.dialog === 'metadata') cancelMetadataSafely(torrentSource);
    if (pendingMetadataHash && !startingHashes.has(pendingMetadataHash)) discardMetadataSafely(pendingMetadataHash);
    pendingMetadataHash = '';
    torrentInfo = null;
    selectedFiles = [];
    torrentSource = '';
    keptFiles = null;
    restartNeeded = false;
    host.clearActionPrefix(`add:${addSession}:`);
    addSession++;
  }

  async function beginAdd() {
    host.clearActionPrefix('add:');
    addSession++;
    metadataRequest++;
    const session = addSession;
    downloadDestination = settingsView.current?.downloadsPath ?? '';
    autoInstall = settingsView.current?.autoInstall ?? false;
    elevateAhead = settingsView.current?.elevateAhead ?? false;
    let source: string | null;
    try {
      source = await host.requestText({ title: tView.current('bp.transfers.addSourceTitle'), maxLength: 4096 });
    } catch {
      return;
    }
    if (!host.active() || session !== addSession) return;
    const value = source?.trim();
    if (!value) return;
    torrentSource = value;
    torrentInfo = null;
    pendingMetadataHash = '';
    keptFiles = null;
    restartNeeded = false;
    await host.showDialog('metadata');
    await loadMetadata(value);
  }

  async function loadMetadata(source: string) {
    const session = addSession;
    const requestId = metadataRequest + 1;
    const currentRequest = () => host.active() && session === addSession && requestId === metadataRequest;
    const key = addActionKey('metadata');
    const previousFlight = metadataFlight;
    const operation = host.perform(key, async () => {
      // A second press refused by the action runner must not invalidate the accepted retry.
      metadataRequest = requestId;
      torrentSource = source;
      await previousFlight;
      if (!currentRequest() || host.dialog !== 'metadata') return;
      let info: TorrentInfo;
      try {
        info = await fetchMetadata(source);
      } catch (error) {
        if (!currentRequest()) return;
        throw error;
      }
      if (!currentRequest() || host.dialog !== 'metadata') {
        discardMetadataSafely(info.infoHash);
        return;
      }
      torrentInfo = info;
      pendingMetadataHash = info.infoHash;
      selectedFiles = keptFiles ? keptChoices(keptFiles, info.files) : info.files.map(() => true);
      restartNeeded = keptFiles !== null;
      keptFiles = null;
    });
    metadataFlight = Promise.all([previousFlight, operation]).then(() => undefined);
    if (currentRequest() && host.dialog === 'metadata') await host.focusDialog();
    const ok = await operation;
    if (!ok || !currentRequest() || host.dialog !== 'metadata') {
      if (currentRequest() && host.dialog === 'metadata') await host.focusDialog();
      return;
    }
    await host.showDialog('files', true);
    if (currentRequest()) {
      void appInfo().then((info) => { if (currentRequest()) platformInfo = info; }).catch(() => { platformInfo = null; });
    }
  }

  async function retryMetadata() {
    await loadMetadata(torrentSource);
  }

  async function chooseTorrentFile() {
    const session = addSession;
    await host.perform(addActionKey('choose-torrent'), async () => {
      let path: string;
      try {
        path = await selectTorrentFile();
      } catch (error) {
        if (!host.active() || session !== addSession) return;
        throw error;
      }
      if (!path || !host.active() || session !== addSession) return;
      torrentSource = path;
      keptFiles = null;
      restartNeeded = false;
      await loadMetadata(path);
    });
  }

  async function chooseDownloadFolder() {
    const key = addActionKey('download-folder');
    const session = addSession;
    await host.perform(key, async () => {
      try {
        const path = await selectFolder(tView.current('modals.addDownloadChooseFolder'));
        if (path && host.active() && session === addSession) downloadDestination = path;
      } catch (error) {
        if (!host.active() || session !== addSession) return;
        throw error;
      }
    });
  }

  async function editDownloadFolder() {
    const value = await host.requestText({
      title: tView.current('bp.transfers.destination'),
      initialValue: downloadDestination,
      maxLength: 2048,
    });
    if (value !== null) downloadDestination = value.trim();
  }

  async function startDownload() {
    if (!torrentInfo || startReason) return;
    const info = torrentInfo;
    const session = addSession;
    const indices = selectedFiles.map((selected, index) => selected ? index : -1).filter((index) => index >= 0);
    const key = addActionKey('start');
    const current = () => host.active() && session === addSession && host.dialog === 'files';
    let fetchAgain: Map<string, boolean> | null = null;
    restartNeeded = false;
    const ok = await host.perform(key, async () => {
      startingHashes.add(info.infoHash);
      try {
        await startDownloadFrom(info.infoHash, downloadDestination, indices, {
          autoInstall,
          elevateAhead: autoInstall && canElevateAhead && elevateAhead,
        });
        if (pendingMetadataHash === info.infoHash) pendingMetadataHash = '';
        if (current()) await host.closeDialog();
      } catch (error) {
        if (!nothingWaiting(error) || !current()) throw error;
        fetchAgain = choicesByPath(info.files, (index) => Boolean(selectedFiles[index]));
      } finally {
        startingHashes.delete(info.infoHash);
      }
    });
    if (fetchAgain) {
      // Go holds nothing for this torrent any more: nothing to discard, and one fetch of the same
      // source brings it back, with the metadata dialog's loading, error and Retry.
      if (pendingMetadataHash === info.infoHash) pendingMetadataHash = '';
      keptFiles = fetchAgain;
      torrentInfo = null;
      selectedFiles = [];
      await host.showDialog('metadata', true);
      await loadMetadata(torrentSource);
      if (restartNeeded && host.dialog === 'files' && session === addSession) {
        focusControl(host.dialogElement?.querySelector<HTMLButtonElement>('[data-bp-focus="files:start"]:not(:disabled)') ?? undefined);
      }
      return;
    }
    if (!ok && (!host.active() || session !== addSession || host.dialog !== 'files')) {
      if (pendingMetadataHash === info.infoHash) pendingMetadataHash = '';
      discardMetadataSafely(info.infoHash);
    }
  }

  function toggleAllFiles() {
    selectedFiles = selectedFiles.map(() => !allFilesSelected);
  }

  function invalidate() {
    if (host.dialog === 'metadata' || host.dialog === 'files') discardPendingTorrent();
    else {
      host.clearActionPrefix('add:');
      addSession++;
      metadataRequest++;
    }
  }

  return {
    invalidate, discardPendingTorrent,
    get torrentInfo() { return torrentInfo; },
    get selectedFiles() { return selectedFiles; },
    get restartNeeded() { return restartNeeded; },
    get downloadDestination() { return downloadDestination; },
    get autoInstall() { return autoInstall; },
    set autoInstall(value) { autoInstall = value; },
    get elevateAhead() { return elevateAhead; },
    set elevateAhead(value) { elevateAhead = value; },
    get startReason() { return startReason; },
    get selectedFilesCount() { return selectedFilesCount; },
    get selectedFilesSize() { return selectedFilesSize; },
    get allFilesSelected() { return allFilesSelected; },
    get canElevateAhead() { return canElevateAhead; },
    addActionKey, beginAdd, retryMetadata, chooseTorrentFile,
    chooseDownloadFolder, editDownloadFolder, startDownload, toggleAllFiles,
  };
}
