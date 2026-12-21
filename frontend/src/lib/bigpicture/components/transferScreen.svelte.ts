import { onDestroy, onMount, tick } from 'svelte';
import type { BigPictureCommand } from '../input';
import type { RequestText } from '../contracts';
import { focusControl } from '../navigation';
import { cancelDownload, removeDownload, type Download as DownloadRecord } from '../../services/downloads';
import { cancelInstall, deleteDownloadData, dismissInstall, type Installation } from '../../services/install';
import { openFolder } from '../../services/settings';
import { installErrorText } from '../../install/installErrors';
import { downloads, downloadsById, requestDownloadAction } from '../../stores/downloads';
import { installations, installationsByDownload } from '../../stores/install';
import { libraryGames } from '../../stores/library';
import { t } from '../../i18n';
import { createTransferActionRunner } from '../transfers';
import { actionKey, type LocalDialog, type TransferHost } from './transferHost';
import { createDownloadEntry } from './downloadEntry.svelte';
import { createInstallPrompt } from './installPrompt.svelte';
import { fromStore } from 'svelte/store';

/** Owns the active transfer dialog, its parent, their focus and pending operations. */
export function createTransferScreen(props: {
  ongame(id: string): void;
  requestText: RequestText;
}) {
  const downloadsView = fromStore(downloads);
  const downloadsByIdView = fromStore(downloadsById);
  const installationsView = fromStore(installations);
  const installationsByDownloadView = fromStore(installationsByDownload);
  const libraryGamesView = fromStore(libraryGames);
  const tView = fromStore(t);

  type Confirmation =
    | { kind: 'cancel-download'; downloadId: string }
    | { kind: 'remove-download'; downloadId: string }
    | { kind: 'cancel-install'; installId: string }
    | { kind: 'dismiss-install'; installId: string }
    | { kind: 'delete-files'; downloadId: string };

  let dialog = $state<LocalDialog | null>(null);
  let dialogElement = $state<HTMLElement | undefined>();
  let pageRoot: HTMLElement | undefined;
  let pageReturnFocus = '';
  let parentDialog: LocalDialog | null = null;
  let parentDialogFocus = '';
  let confirmation = $state<Confirmation | null>(null);
  let disposed = false;
  const actions = createTransferActionRunner((error) => installErrorText(error, tView.current('bp.transfers.actionError')));
  const { state: actionStateStore, run: runAction } = actions;
  const actionStateStoreView = fromStore(actionStateStore);
  const retryActions = new Map<string, () => Promise<unknown>>();

  const host: TransferHost = {
    get dialog() { return dialog; },
    get dialogElement() { return dialogElement; },
    active: () => !disposed && pageIsActive(),
    focusDialog, showDialog, closeDialog, perform, clearActionPrefix,
    requestText: (input) => props.requestText(input),
    ongame: (id) => props.ongame(id),
  };
  const add = createDownloadEntry(host);
  const install = createInstallPrompt(host);

  const failedDownloads = $derived(downloadsView.current.filter((item) => item.status === 'failed'));
  const orphanInstallations = $derived(
    [...installationsByDownloadView.current.values()]
      .filter((item) => item.downloadId && !downloadsByIdView.current.has(item.downloadId))
      .sort((a, b) => Date.parse(b.startedAt) - Date.parse(a.startedAt)),
  );
  function clearActionPrefix(prefix: string) {
    actions.clear(prefix);
    for (const key of retryActions.keys()) if (key.startsWith(prefix)) retryActions.delete(key);
  }

  function pageIsActive() {
    const slot = pageRoot?.closest<HTMLElement>('[data-bp-page]');
    return !slot || (!slot.hidden && !slot.hasAttribute('inert'));
  }

  function pageBecameInactive() {
    install.invalidate();
    add.invalidate();
    dialog = null;
    confirmation = null;
    parentDialog = null;
    parentDialogFocus = '';
    pageReturnFocus = '';
  }

  onMount(() => {
    const slot = pageRoot?.closest<HTMLElement>('[data-bp-page]');
    if (!slot) return;
    let wasActive = !slot.hidden && !slot.hasAttribute('inert');
    const observer = new MutationObserver(() => {
      const nowActive = !slot.hidden && !slot.hasAttribute('inert');
      if (wasActive && !nowActive) pageBecameInactive();
      wasActive = nowActive;
    });
    observer.observe(slot, { attributes: true, attributeFilter: ['hidden', 'inert'] });
    return () => observer.disconnect();
  });

  onDestroy(() => {
    disposed = true;
    install.invalidate();
    add.invalidate();
  });

  function actionPending(key: string) {
    return actionStateStoreView.current.pending.includes(key);
  }

  function actionError(key: string) {
    return actionStateStoreView.current.errors[key] ?? '';
  }

  async function perform(key: string, action: () => Promise<unknown>) {
    retryActions.set(key, action);
    const ok = await runAction(key, action);
    if (ok) retryActions.delete(key);
    return ok;
  }

  async function retryAction(key: string) {
    const action = retryActions.get(key);
    if (action) await perform(key, action);
  }

  function currentFocusKey() {
    return (document.activeElement as HTMLElement | null)?.dataset?.bpFocus ?? '';
  }

  async function focusDialog() {
    await tick();
    const controls = dialogElement?.querySelectorAll<HTMLButtonElement>('[data-bp-focus]:not(:disabled)') ?? [];
    const defaultControl = dialogElement?.querySelector<HTMLButtonElement>('[data-bp-default]:not(:disabled)');
    focusControl(defaultControl ?? controls[0]);
  }

  async function showDialog(next: LocalDialog, replace = false) {
    if (!dialog) {
      pageReturnFocus = currentFocusKey();
      parentDialog = null;
      parentDialogFocus = '';
    } else if (!replace) {
      parentDialog = dialog;
      parentDialogFocus = currentFocusKey();
    }
    dialog = next;
    await focusDialog();
  }

  async function closeDialog() {
    if (dialog === 'confirm' && confirmation && actionPending(confirmationActionKey(confirmation))) return;
    if (dialog === 'confirm' && parentDialog) {
      const next = parentDialog;
      const focus = parentDialogFocus;
      dialog = next;
      parentDialog = null;
      parentDialogFocus = '';
      confirmation = null;
      await focusDialog();
      const target = [...(dialogElement?.querySelectorAll<HTMLButtonElement>('[data-bp-focus]') ?? [])]
        .find((node) => node.dataset.bpFocus === focus && !node.disabled);
      if (target) focusControl(target);
      return;
    }

    if (dialog === 'install') install.invalidate();
    if (dialog === 'metadata' || dialog === 'files') add.discardPendingTorrent();
    dialog = null;
    confirmation = null;
    parentDialog = null;
    parentDialogFocus = '';
    const focus = pageReturnFocus;
    pageReturnFocus = '';
    await tick();
    const target = [...document.querySelectorAll<HTMLButtonElement>('[data-bp-focus]')]
      .find((node) => node.dataset.bpFocus === focus && !node.disabled && !node.closest('[inert]'));
    if (target) focusControl(target);
  }

  function handleCommand(command: BigPictureCommand): boolean {
    if (command !== 'back' || !dialog) return false;
    void closeDialog();
    return true;
  }

  function askConfirmation(value: Confirmation) {
    confirmation = value;
    void showDialog('confirm');
  }

  async function leaveConfirmation() {
    await closeDialog();
  }

  async function confirmDangerousAction() {
    if (!confirmation) return;
    const current = confirmation;
    const dismissedDownloadId = current.kind === 'dismiss-install'
      ? installationsView.current.find((item) => item.id === current.installId)?.downloadId ?? ''
      : '';
    let key = '';
    let action: () => Promise<unknown>;
    switch (current.kind) {
      case 'cancel-download':
        key = actionKey('download', current.downloadId, 'cancel');
        action = () => cancelDownload(current.downloadId);
        break;
      case 'remove-download':
        key = actionKey('download', current.downloadId, 'remove');
        action = () => removeDownload(current.downloadId);
        break;
      case 'cancel-install':
        key = actionKey('install', current.installId, 'cancel');
        action = () => cancelInstall(current.installId);
        break;
      case 'dismiss-install':
        key = actionKey('install', current.installId, 'dismiss');
        action = () => dismissInstall(current.installId);
        break;
      case 'delete-files':
        key = actionKey('install', current.downloadId, 'delete-files');
        action = () => deleteDownloadData(current.downloadId);
        break;
    }

    if (!await perform(key, action)) return;
    if (disposed || !pageIsActive()) {
      confirmation = null;
      dialog = null;
      parentDialog = null;
      parentDialogFocus = '';
      pageReturnFocus = '';
      return;
    }
    // An attempt whose download is gone leaves nothing to install from: its dialog closes.
    if (current.kind === 'dismiss-install' && !downloadsByIdView.current.has(dismissedDownloadId)) {
      parentDialog = null;
      await closeDialog();
      return;
    }
    confirmation = null;
    if (current.kind === 'cancel-install' || current.kind === 'dismiss-install' || current.kind === 'delete-files') {
      const next = parentDialog ?? 'install';
      dialog = next;
      parentDialog = null;
      parentDialogFocus = '';
      if (current.kind === 'dismiss-install' && dismissedDownloadId) {
        await install.inspectForInstall(dismissedDownloadId, current.installId);
      } else if (current.kind === 'delete-files') {
        install.cleanupResolved = true;
      }
      await focusDialog();
      return;
    }
    await closeDialog();
  }

  function confirmationActionKey(value: Confirmation) {
    if (value.kind === 'cancel-download') return actionKey('download', value.downloadId, 'cancel');
    if (value.kind === 'remove-download') return actionKey('download', value.downloadId, 'remove');
    if (value.kind === 'cancel-install') return actionKey('install', value.installId, 'cancel');
    if (value.kind === 'dismiss-install') return actionKey('install', value.installId, 'dismiss');
    return actionKey('install', value.downloadId, 'delete-files');
  }

  async function openDownloadFolder(item: DownloadRecord) {
    const key = actionKey('download', item.id, 'open-folder');
    await perform(key, () => openFolder(item.destination));
  }

  function routeCompletedInstall(installation: Installation) {
    const game = libraryGamesView.current.find((item) => item.id === installation.gameId);
    if (game) props.ongame(game.id);
    else if (installation.gameId) props.ongame(installation.gameId);
  }

  // Go sends download:reordered after every step and the store follows it: no list is read here, as a
  // read would overwrite removes and adds that land while it is in flight.
  function queueAction(item: DownloadRecord, direction: 'up' | 'down') {
    const key = actionKey('download', item.id, `move-${direction}`);
    const action = direction === 'up' ? 'moveUp' : 'moveDown';
    void perform(key, async () => {
      const outcome = await requestDownloadAction(item.id, action, { toast: false });
      if (!outcome.ok) throw outcome.error;
    });
  }

  // As the desktop rows say it: a failed install with its reason, a cancelled or interrupted one as
  // stopped, never as an error.
  function failedInstallText(installation: Installation) {
    return tView.current('downloads.done.failed', { error: installErrorText(installation.error) });
  }

  function stoppedInstallText(installation: Installation) {
    return installation.status === 'cancelled' ? tView.current('downloads.done.cancelled') : tView.current('downloads.done.interrupted');
  }

  function requestCancelDownload(item: DownloadRecord) {
    askConfirmation({ kind: 'cancel-download', downloadId: item.id });
  }

  function requestRemoveDownload(item: DownloadRecord) {
    askConfirmation({ kind: 'remove-download', downloadId: item.id });
  }
  return {
    add, install, handleCommand,
    get dialog() { return dialog; },
    get dialogElement() { return dialogElement; },
    set dialogElement(value) { dialogElement = value; },
    get pageRoot() { return pageRoot; },
    set pageRoot(value) { pageRoot = value; },
    get confirmation() { return confirmation; },
    get failedDownloads() { return failedDownloads; },
    get orphanInstallations() { return orphanInstallations; },
    actionPending, actionError, perform, retryAction,
    closeDialog, askConfirmation, leaveConfirmation, confirmDangerousAction,
    openDownloadFolder, routeCompletedInstall, queueAction, failedInstallText,
    stoppedInstallText, requestCancelDownload, requestRemoveDownload,
  };
}

export type TransferScreen = ReturnType<typeof createTransferScreen>;
