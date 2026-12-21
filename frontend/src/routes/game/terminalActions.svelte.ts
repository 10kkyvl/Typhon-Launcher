import { untrack } from 'svelte';
import { discardDownloadPrompt, removeDownloadPrompt, type ConfirmPrompt } from '../../lib/confirm/prompts';
import { terminalDownload as newestTerminalDownload } from '../../lib/game/transfers';
import { cancelFreesDisk } from '../../lib/game/view';
import { msg } from '../../lib/i18n';
import { installErrorText } from '../../lib/install/installErrors';
import { cancelDownload, deleteDownloadData, removeDownload, resumeDownload, type Download } from '../../lib/services/downloads';
import { navigate } from '../../lib/stores/router';
import { toast } from '../../lib/stores/toasts';

type Question = 'remove' | 'discard';

export function createTerminalActions(page: {
  readonly downloads: readonly Download[];
  readonly installed: boolean;
  readonly hasCard: boolean;
}) {
  const terminalDownload = $derived(page.installed ? undefined : newestTerminalDownload(page.downloads));

  /**
   * The ended download a Remove or Discard asks about, by id: a newer one that ends while the dialog
   * is open becomes the page's terminal download, and the dialog must not act on it. The dialog closes
   * when its download leaves the list or runs again.
   */
  let asking = $state<{ id: string; kind: Question } | null>(null);
  const askingDownload = $derived(asking ? newestTerminalDownload(page.downloads.filter((item) => item.id === asking?.id)) : undefined);
  const askingPrompt = $derived<ConfirmPrompt | null>(
    asking && askingDownload
      ? asking.kind === 'remove' ? removeDownloadPrompt(askingDownload.name) : discardDownloadPrompt(askingDownload.name)
      : null,
  );

  $effect(() => {
    if (asking && !askingDownload) untrack(() => (asking = null));
  });
  let installModalOpen = $state(false);
  let installModalDownloadId = $state<string | null>(null);

  async function retryTerminalDownload() {
    if (!terminalDownload) return;
    try {
      await resumeDownload(terminalDownload.id);
    } catch (err) {
      toast(installErrorText(err, msg('games.detailRetryDownloadError')), 'danger');
    }
  }

  function installFromTerminalDownload() {
    if (!terminalDownload) return;
    installModalDownloadId = terminalDownload.id;
    installModalOpen = true;
  }

  function leaveWithoutCard() {
    if (!page.hasCard) navigate('library');
  }

  async function removeTerminalDownload() {
    if (!askingDownload) return;
    try {
      await removeDownload(askingDownload.id);
      leaveWithoutCard();
    } catch (err) {
      toast(installErrorText(err, msg('games.detailRemoveDownloadError')), 'danger');
    }
  }

  // Cancel purges the files only for a download that never completed:
  // manager.discard keeps a completed one, and DeleteData is the call that
  // removes its content.
  async function discardTerminalDownload() {
    if (!askingDownload) return;
    const id = askingDownload.id;
    const freesDisk = cancelFreesDisk(askingDownload.status);
    try {
      await (freesDisk ? cancelDownload(id) : deleteDownloadData(id));
      leaveWithoutCard();
    } catch (err) {
      toast(installErrorText(err, msg('games.detailDiscardDownloadError')), 'danger');
    }
  }

  return {
    get download() { return terminalDownload; },
    get installId() { return installModalDownloadId; },
    get installOpen() { return installModalOpen; },
    set installOpen(value: boolean) { installModalOpen = value; },
    get prompt() { return askingPrompt; },
    get kind() { return asking?.kind; },
    remove: removeTerminalDownload,
    discard: discardTerminalDownload,
    ask(kind: Question) {
      if (terminalDownload) asking = { id: terminalDownload.id, kind };
    },
    close() { asking = null; },
    retry: retryTerminalDownload,
    install: installFromTerminalDownload,
  };
}
