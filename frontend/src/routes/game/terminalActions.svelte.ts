import { onDestroy, untrack } from 'svelte';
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
  onDestroy(() => { asking = null; });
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

  const removeError = (err: unknown) => installErrorText(err, msg('games.detailRemoveDownloadError'));
  const discardError = (err: unknown) => installErrorText(err, msg('games.detailDiscardDownloadError'));

  async function confirm() {
    const question = asking;
    const download = askingDownload;
    if (!question || !download) return;
    const id = download.id;
    try {
      if (question.kind === 'remove') await removeDownload(id);
      // Cancel only purges incomplete files. A completed download needs DeleteData.
      else if (cancelFreesDisk(download.status)) await cancelDownload(id);
      else await deleteDownloadData(id);
      leaveWithoutCard();
    } catch (err) {
      // The open dialog can show the failure and retry. If it vanished meanwhile,
      // keep the error visible without attaching it to a later question.
      if (asking === question && askingDownload) throw err;
      toast(question.kind === 'remove' ? removeError(err) : discardError(err), 'danger');
    }
  }

  return {
    get download() { return terminalDownload; },
    get installId() { return installModalDownloadId; },
    get installOpen() { return installModalOpen; },
    set installOpen(value: boolean) { installModalOpen = value; },
    get prompt() { return askingPrompt; },
    confirm,
    get errorText() { return asking?.kind === 'remove' ? removeError : discardError; },
    ask(kind: Question) {
      if (terminalDownload) asking = { id: terminalDownload.id, kind };
    },
    close() { asking = null; },
    retry: retryTerminalDownload,
    install: installFromTerminalDownload,
  };
}
