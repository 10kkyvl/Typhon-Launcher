<script lang="ts">
  import { ArrowDown, ArrowLeft, ArrowUp, Check, CircleCheck, Download, FolderOpen, Gamepad2, Pause, Play, RefreshCw, Trash2, X } from '@lucide/svelte';
  import ProgressBar from '../../components/ProgressBar.svelte';
  import type { BigPictureCommand } from '../input';
  import type { RequestText } from '../contracts';
  import { downloadCommand } from '../downloadCommand';
  import { canRetryInstall, installErrorText } from '../../install/installErrors';
  import { installIndeterminate, installTotalUnknown } from '../../install/progress';
  import { active, completed, queue, statusLabels } from '../../stores/downloads';
  import { installStatusLabels, installationsByDownload } from '../../stores/install';
  import { bytesSize, etaLabel, progressPercent, speedBytes } from '../../utils/format';
  import { t } from '../../i18n';
  import { transferJourneyStage } from '../transfers';
  import { actionKey } from './transferHost';
  import { createTransferScreen } from './transferScreen.svelte';
  import TransferDialogs from './TransferDialogs.svelte';

  let { onback, ongame, requestText }: {
    onback: () => void;
    ongame: (id: string) => void;
    requestText: RequestText;
  } = $props();

  const page = createTransferScreen({
    ongame: (id) => ongame(id),
    requestText: (input) => requestText(input),
  });

  export function handleCommand(command: BigPictureCommand): boolean {
    return page.handleCommand(command);
  }
</script>

<div class="bp-page bp-transfers transfers-page" inert={page.dialog !== null} bind:this={page.pageRoot}>
  <header class="bp-header transfers-header">
    <div class="heading">
      <span class="eyebrow">{$t('bp.downloads')}</span>
      <h1>{$t('bp.transfers.title')}</h1>
    </div>
    <div class="bp-actions">
      <button class="bp-button" data-bp-focus="transfers:back" onclick={onback}>
        <ArrowLeft size={22} />{$t('bp.transfers.back')}
      </button>
      <button class="bp-button bp-primary" data-bp-focus="transfers:add" data-bp-default onclick={page.add.beginAdd}>
        <Download size={22} />{$t('bp.transfers.add')}
      </button>
    </div>
  </header>

  <main class="transfer-sections">
    {#if $active.length === 0 && $queue.length === 0 && $completed.length === 0 && page.failedDownloads.length === 0 && page.orphanInstallations.length === 0}
      <section class="bp-empty transfer-empty">
        <Download size={60} strokeWidth={1.5} />
        <h2>{$t('bp.transfers.emptyTitle')}</h2>
        <p>{$t('bp.transfers.emptyText')}</p>
        <button class="bp-button bp-primary" data-bp-focus="transfers:empty-add" onclick={page.add.beginAdd}>
          <Download size={22} />{$t('bp.transfers.add')}
        </button>
      </section>
    {/if}

    {#if $active.length > 0}
      <section class="transfer-section" aria-labelledby="transfers-active-heading">
        <h2 id="transfers-active-heading">{$t('bp.transfers.active')} <span class="count">{$active.length}</span></h2>
        <div class="transfer-list" data-bp-list="active">
          {#each $active as item (item.id)}
            {@const pauseKey = actionKey('download', item.id, 'pause')}
            {@const resumeKey = actionKey('download', item.id, 'resume')}
            {@const cancelKey = actionKey('download', item.id, 'cancel')}
            <article class="bp-card transfer-card" data-bp-item={item.id}>
              <div class="card-heading">
                <h3>{item.name}</h3>
                <span class="status">{statusLabels(item.status)}</span>
              </div>
              <ProgressBar value={item.progress * 100} indeterminate={item.status === 'metadata' || item.status === 'verifying'} height={7.7} label={item.name} />
              <div class="metrics">
                <span>{$t('bp.transfers.downloaded', { done: bytesSize(item.downloaded), total: bytesSize(item.total) })}</span>
                <span>{$t('bp.transfers.network', { down: speedBytes(item.downloadSpeed), up: speedBytes(item.uploadSpeed) })}</span>
                {#if item.status === 'downloading' && item.etaSeconds >= 0}
                  <span>{$t('bp.transfers.eta', { time: etaLabel(item.etaSeconds) })}</span>
                {/if}
              </div>
              {#if item.error}<p class="bp-error" role="alert">{installErrorText(item.error)}</p>{/if}
              {#if page.actionError(pauseKey)}
                <div class="bp-error" role="alert"><span>{page.actionError(pauseKey)}</span><button data-bp-focus={`retry:${pauseKey}`} onclick={() => page.retryAction(pauseKey)}>{$t('bp.transfers.retryAction')}</button></div>
              {/if}
              {#if page.actionError(resumeKey)}
                <div class="bp-error" role="alert"><span>{page.actionError(resumeKey)}</span><button data-bp-focus={`retry:${resumeKey}`} onclick={() => page.retryAction(resumeKey)}>{$t('bp.transfers.retryAction')}</button></div>
              {/if}
              {#if page.actionError(cancelKey)}
                <div class="bp-error" role="alert"><span>{page.actionError(cancelKey)}</span><button data-bp-focus={`retry:${cancelKey}`} onclick={() => page.retryAction(cancelKey)}>{$t('bp.transfers.retryAction')}</button></div>
              {/if}
              <div class="bp-actions card-actions">
                {#if item.status === 'paused'}
                  <button class="bp-button" data-bp-focus={`download:${item.id}:toggle`} disabled={page.actionPending(resumeKey)} onclick={() => page.perform(resumeKey, () => downloadCommand(item.id, 'resume'))}>
                    <Play size={20} />{$t('bp.transfers.resume')}
                  </button>
                {:else if item.status === 'downloading'}
                  <button class="bp-button" data-bp-focus={`download:${item.id}:toggle`} disabled={page.actionPending(pauseKey)} onclick={() => page.perform(pauseKey, () => downloadCommand(item.id, 'pause'))}>
                    <Pause size={20} />{$t('bp.transfers.pause')}
                  </button>
                {/if}
                <button class="bp-button bp-danger" data-bp-focus={`download:${item.id}:cancel`} disabled={page.actionPending(cancelKey)} onclick={() => page.requestCancelDownload(item)}>
                  <X size={20} />{$t('bp.transfers.cancelDownload')}
                </button>
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}

    {#if $queue.length > 0}
      <section class="transfer-section" aria-labelledby="transfers-queue-heading">
        <h2 id="transfers-queue-heading">{$t('bp.transfers.queue')} <span class="count">{$queue.length}</span></h2>
        <div class="transfer-list" data-bp-list="queue">
          {#each $queue as item, index (item.id)}
            {@const moveUpKey = actionKey('download', item.id, 'move-up')}
            {@const moveDownKey = actionKey('download', item.id, 'move-down')}
            {@const startKey = actionKey('download', item.id, 'start-now')}
            {@const cancelKey = actionKey('download', item.id, 'cancel')}
            <article class="bp-card transfer-card compact" data-bp-item={item.id}>
              <div class="card-heading">
                <h3>{item.name}</h3>
                <span class="status">{statusLabels(item.status)}</span>
              </div>
              <p class="muted">{$t('bp.transfers.downloaded', { done: bytesSize(item.downloaded), total: bytesSize(item.total) })}</p>
              {#if page.actionError(moveUpKey)}<div class="bp-error" role="alert"><span>{page.actionError(moveUpKey)}</span><button data-bp-focus={`retry:${moveUpKey}`} onclick={() => page.retryAction(moveUpKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              {#if page.actionError(moveDownKey)}<div class="bp-error" role="alert"><span>{page.actionError(moveDownKey)}</span><button data-bp-focus={`retry:${moveDownKey}`} onclick={() => page.retryAction(moveDownKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              {#if page.actionError(startKey)}<div class="bp-error" role="alert"><span>{page.actionError(startKey)}</span><button data-bp-focus={`retry:${startKey}`} onclick={() => page.retryAction(startKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              {#if page.actionError(cancelKey)}<div class="bp-error" role="alert"><span>{page.actionError(cancelKey)}</span><button data-bp-focus={`retry:${cancelKey}`} onclick={() => page.retryAction(cancelKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              <div class="bp-actions card-actions">
                {#if index > 0}
                  <button class="bp-button icon-button" data-bp-focus={`queue:${item.id}:up`} aria-label={$t('bp.transfers.moveUp')} disabled={page.actionPending(moveUpKey)} onclick={() => page.queueAction(item, 'up')}><ArrowUp size={21} />{$t('bp.transfers.moveUp')}</button>
                {/if}
                {#if index < $queue.length - 1}
                  <button class="bp-button icon-button" data-bp-focus={`queue:${item.id}:down`} aria-label={$t('bp.transfers.moveDown')} disabled={page.actionPending(moveDownKey)} onclick={() => page.queueAction(item, 'down')}><ArrowDown size={21} />{$t('bp.transfers.moveDown')}</button>
                {/if}
                <button class="bp-button bp-primary" data-bp-focus={`queue:${item.id}:start`} disabled={page.actionPending(startKey)} onclick={() => page.perform(startKey, () => downloadCommand(item.id, 'forceStart'))}>
                  <Play size={20} />{$t('bp.transfers.startNow')}
                </button>
                <button class="bp-button bp-danger" data-bp-focus={`queue:${item.id}:cancel`} disabled={page.actionPending(cancelKey)} onclick={() => page.requestCancelDownload(item)}>
                  <X size={20} />{$t('bp.transfers.cancelDownload')}
                </button>
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}

    {#if $completed.length > 0}
      <section class="transfer-section" aria-labelledby="transfers-completed-heading">
        <h2 id="transfers-completed-heading">{$t('bp.transfers.completed')} <span class="count">{$completed.length}</span></h2>
        <div class="transfer-list" data-bp-list="completed">
          {#each $completed as item (item.id)}
            {@const installation = $installationsByDownload.get(item.id)}
            {@const stage = transferJourneyStage(item.status, installation?.status, installation?.gameId)}
            {@const removeKey = actionKey('download', item.id, 'remove')}
            {@const folderKey = actionKey('download', item.id, 'open-folder')}
            <article class="bp-card transfer-card" data-bp-item={item.id}>
              <div class="card-heading">
                <h3>{item.name}</h3>
                <span class="complete-label"><CircleCheck size={21} />{bytesSize(item.total)}</span>
              </div>
              {#if installation && stage === 'install-progress'}
                <div class="install-inline">
                  <div class="card-heading"><span>{installStatusLabels(installation.status)}</span><span>{installTotalUnknown(installation) ? $t('bp.transfers.installWritten', { size: bytesSize(installation.bytesDone) }) : `${progressPercent(installation.progress)}%`}</span></div>
                  <ProgressBar value={installation.progress * 100} indeterminate={installIndeterminate(installation)} height={7.7} label={installation.name} />
                </div>
              {:else if stage === 'library'}
                <p class="muted">{$t('bp.transfers.installComplete')}</p>
              {:else if stage === 'install-error' && installation?.status === 'failed'}
                <p class="bp-error" role="alert">{page.failedInstallText(installation)}</p>
              {:else if stage === 'install-error' && installation}
                <p class="muted">{page.stoppedInstallText(installation)}</p>
              {:else if stage === 'choose-executable'}
                <p class="muted">{$t('bp.transfers.chooseExecutable')}</p>
              {:else}
                <p class="muted">{statusLabels(item.status)}</p>
              {/if}
              {#if page.actionError(folderKey)}<div class="bp-error" role="alert"><span>{page.actionError(folderKey)}</span><button data-bp-focus={`retry:${folderKey}`} onclick={() => page.retryAction(folderKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              {#if page.actionError(removeKey)}<div class="bp-error" role="alert"><span>{page.actionError(removeKey)}</span><button data-bp-focus={`retry:${removeKey}`} onclick={() => page.retryAction(removeKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              <div class="bp-actions card-actions">
                {#if !installation}
                  <button class="bp-button bp-primary" data-bp-focus={`download:${item.id}:install`} onclick={() => page.install.openInstall(item.id)}>
                    <Download size={20} />{$t('bp.transfers.install')}
                  </button>
                {:else if stage === 'choose-executable'}
                  <button class="bp-button bp-primary" data-bp-focus={`download:${item.id}:continue-install`} onclick={() => page.install.openInstall(item.id)}>
                    <Gamepad2 size={20} />{$t('bp.transfers.continueInstall')}
                  </button>
                {:else if stage === 'install-progress'}
                  <button class="bp-button" data-bp-focus={`download:${item.id}:install-progress`} onclick={() => page.install.openInstall(item.id)}>
                    <RefreshCw size={20} />{$t('bp.transfers.installProgress')}
                  </button>
                {:else if stage === 'install-error' && canRetryInstall(installation?.error)}
                  <button class="bp-button bp-primary" data-bp-focus={`download:${item.id}:retry-install`} onclick={() => page.install.openInstall(item.id)}>
                    <RefreshCw size={20} />{$t('bp.transfers.retryInstall')}
                  </button>
                {:else if stage === 'install-error'}
                  <button class="bp-button" data-bp-focus={`download:${item.id}:open-install`} onclick={() => page.install.openInstall(item.id)}>
                    {$t('bp.transfers.installProgress')}
                  </button>
                {:else if stage === 'library' && installation?.gameId}
                  <button class="bp-button bp-primary" data-bp-focus={`download:${item.id}:open-library`} onclick={() => page.routeCompletedInstall(installation)}>
                    <Gamepad2 size={20} />{$t('bp.transfers.openLibrary')}
                  </button>
                {:else if stage === 'installed'}
                  <span class="installed-label"><Check size={20} />{$t('bp.transfers.installed')}</span>
                {/if}
                <button class="bp-button" data-bp-focus={`download:${item.id}:folder`} disabled={page.actionPending(folderKey)} onclick={() => page.openDownloadFolder(item)}>
                  <FolderOpen size={20} />{$t('bp.transfers.showFolder')}
                </button>
                <button class="bp-button bp-danger" data-bp-focus={`download:${item.id}:remove`} disabled={page.actionPending(removeKey)} onclick={() => page.requestRemoveDownload(item)}>
                  <Trash2 size={20} />{$t('bp.transfers.removeDownload')}
                </button>
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}

    {#if page.failedDownloads.length > 0}
      <section class="transfer-section" aria-labelledby="transfers-failed-heading">
        <h2 id="transfers-failed-heading">{$t('bp.transfers.failed')} <span class="count">{page.failedDownloads.length}</span></h2>
        <div class="transfer-list" data-bp-list="failed">
          {#each page.failedDownloads as item (item.id)}
            {@const resumeKey = actionKey('download', item.id, 'resume')}
            {@const cancelKey = actionKey('download', item.id, 'cancel')}
            <article class="bp-card transfer-card" data-bp-item={item.id}>
              <div class="card-heading"><h3>{item.name}</h3><span class="status danger-text">{statusLabels(item.status)}</span></div>
              <p class="bp-error" role="alert">{item.error ? installErrorText(item.error) : $t('bp.transfers.actionError')}</p>
              {#if page.actionError(resumeKey)}<div class="bp-error" role="alert"><span>{page.actionError(resumeKey)}</span><button data-bp-focus={`retry:${resumeKey}`} onclick={() => page.retryAction(resumeKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              {#if page.actionError(cancelKey)}<div class="bp-error" role="alert"><span>{page.actionError(cancelKey)}</span><button data-bp-focus={`retry:${cancelKey}`} onclick={() => page.retryAction(cancelKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
              <div class="bp-actions card-actions">
                <button class="bp-button bp-primary" data-bp-focus={`failed:${item.id}:retry`} disabled={page.actionPending(resumeKey)} onclick={() => page.perform(resumeKey, () => downloadCommand(item.id, 'resume'))}>
                  <RefreshCw size={20} />{$t('bp.transfers.retryDownload')}
                </button>
                <button class="bp-button bp-danger" data-bp-focus={`failed:${item.id}:cancel`} disabled={page.actionPending(cancelKey)} onclick={() => page.requestCancelDownload(item)}>
                  <X size={20} />{$t('bp.transfers.cancelDownload')}
                </button>
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}

    {#if page.orphanInstallations.length > 0}
      <section class="transfer-section" aria-labelledby="transfers-history-heading">
        <h2 id="transfers-history-heading">{$t('bp.transfers.installHistory')} <span class="count">{page.orphanInstallations.length}</span></h2>
        <div class="transfer-list" data-bp-list="history">
          {#each page.orphanInstallations as installation (installation.id)}
            {@const stage = transferJourneyStage(undefined, installation.status, installation.gameId)}
            <article class="bp-card transfer-card compact" data-bp-item={installation.id}>
              <div class="card-heading">
                <h3>{installation.name}</h3>
                <span class:complete-label={stage === 'library' || stage === 'installed'} class:status={stage !== 'library' && stage !== 'installed'}>
                  {stage === 'library' || stage === 'installed' ? $t('bp.transfers.installed') : installStatusLabels(installation.status)}
                </span>
              </div>
              {#if stage === 'install-progress'}
                <div class="install-inline">
                  <div class="card-heading"><span>{installStatusLabels(installation.status)}</span><span>{installTotalUnknown(installation) ? $t('bp.transfers.installWritten', { size: bytesSize(installation.bytesDone) }) : `${progressPercent(installation.progress)}%`}</span></div>
                  <ProgressBar value={installation.progress * 100} indeterminate={installIndeterminate(installation)} height={7.7} label={installation.name} />
                </div>
              {:else if stage === 'install-error' && installation.status === 'failed'}
                <p class="bp-error" role="alert">{page.failedInstallText(installation)}</p>
              {:else if stage === 'choose-executable'}
                <p class="muted">{$t('bp.transfers.chooseExecutable')}</p>
              {/if}
              <div class="bp-actions card-actions">
                <button class="bp-button" data-bp-focus={`install-history:${installation.id}:details`} onclick={() => page.install.openInstall(installation.downloadId)}>
                  <RefreshCw size={20} />{$t('bp.transfers.installProgress')}
                </button>
                {#if installation.gameId}
                  <button class="bp-button bp-primary" data-bp-focus={`install-history:${installation.id}:game`} onclick={() => page.routeCompletedInstall(installation)}>
                    <Gamepad2 size={20} />{$t('bp.transfers.openLibrary')}
                  </button>
                {/if}
              </div>
            </article>
          {/each}
        </div>
      </section>
    {/if}
  </main>
</div>

<TransferDialogs {page} />

<style>
  .transfers-page { display: flex; flex-direction: column; gap: 1.65rem; min-height: 0; }
  .transfers-header { display: flex; align-items: flex-end; justify-content: space-between; gap: 1.65rem; }
  .heading { display: flex; flex-direction: column; gap: .33rem; min-width: 0; }
  .eyebrow { color: var(--text-3); font-size: .72em; letter-spacing: .1em; text-transform: uppercase; }
  h1 { margin: 0; font-size: clamp(1.87rem, 3vw, 3.08rem); line-height: 1.1; }
  .transfer-sections { overflow: auto; min-height: 0; display: flex; flex-direction: column; gap: 1.87rem; padding: .22rem .275rem 1.98rem; }
  .transfer-section { display: flex; flex-direction: column; gap: .825rem; }
  .transfer-section h2 { display: flex; align-items: baseline; gap: .66rem; margin: 0; font-size: 1.1em; }
  .count, .status { color: var(--text-3); font-size: .83em; }
  .transfer-list { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, max(39.6rem, 18em)), 1fr)); gap: 1.1rem; }
  .transfer-card { display: flex; flex-direction: column; gap: .88rem; padding: 1.1rem 1.21rem; min-width: 0; }
  .transfer-card.compact { gap: .605rem; }
  .card-heading h3 { flex: 1 1 12em; min-width: 0; margin: 0; font-size: 1em; line-height: 1.35; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; }
  .card-heading .status, .complete-label { max-width: 100%; overflow-wrap: anywhere; }
  .metrics { display: flex; flex-wrap: wrap; gap: .385rem 1.1rem; color: var(--text-2); font-size: .78em; font-variant-numeric: tabular-nums; }
  .card-actions { flex-wrap: wrap; justify-content: flex-start; gap: .605rem; margin-top: .11rem; }
  .danger-text { color: var(--danger) !important; }
  .complete-label, .installed-label { display: inline-flex; align-items: center; gap: .44rem; color: var(--success); font-size: .84em; }
  .install-inline { display: flex; flex-direction: column; gap: .495rem; }
  .transfer-empty { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: .825rem; padding: 4.4rem 1.1rem; text-align: center; }
  .transfer-empty h2, .transfer-empty p { margin: 0; }
  .transfer-empty p { max-width: 37.4rem; color: var(--text-3); }

  @media (max-width: 780px) {
    .transfers-header { align-items: flex-start; flex-direction: column; }
  }
</style>
