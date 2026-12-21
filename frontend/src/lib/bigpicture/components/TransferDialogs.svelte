<script lang="ts">
  import { bpAction } from '../button';
  import { Check, CircleCheck, Download, FileUp, FolderOpen, Gamepad2, Play, RefreshCw, Trash2, X } from '@lucide/svelte';
  import ProgressBar from '../../components/ProgressBar.svelte';
  import { canRetryInstall, needsInteractiveInstall } from '../../install/installErrors';
  import { installIndeterminate, installTotalUnknown } from '../../install/progress';
  import { installStatusLabels, installTypeLabels } from '../../stores/install';
  import { bytesSize, progressPercent, truncateMiddle } from '../../utils/format';
  import { t, type MessageKey } from '../../i18n';
  import { actionKey } from './transferHost';
  import type { TransferScreen } from './transferScreen.svelte';

  let { page }: { page: TransferScreen } = $props();
  const reasonId = $props.id();
</script>

{#if page.dialog}
  <div class="dialog-veil">
    <div class="bp-transfers transfer-dialog" role="dialog" aria-modal="true" aria-labelledby="transfer-dialog-title" data-bp-scope bind:this={page.dialogElement}>
      {#if page.dialog === 'metadata'}
        {@const metadataKey = page.add.addActionKey('metadata')}
        {@const torrentKey = page.add.addActionKey('choose-torrent')}
        <h2 id="transfer-dialog-title">{$t('bp.transfers.metadataTitle')}</h2>
        {#if page.actionPending(metadataKey)}
          <p class="dialog-note">{$t('bp.transfers.metadataLoading')}</p>
          <div class="bp-actions dialog-actions"><button class="bp-button" data-bp-focus="metadata:close" data-bp-default onclick={page.closeDialog}>{$t('bp.transfers.close')}</button></div>
        {:else if page.actionError(metadataKey)}
          <p class="bp-error" role="alert">{page.actionError(metadataKey)}</p>
          <div class="bp-actions dialog-actions">
            <button class="bp-button bp-primary" data-bp-focus="metadata:retry" data-bp-default onclick={page.add.retryMetadata}><RefreshCw size={20} />{$t('bp.transfers.retryAction')}</button>
            <button class="bp-button" data-bp-focus="metadata:torrent" {...bpAction(page.actionPending(torrentKey), page.add.chooseTorrentFile)}><FileUp size={20} />{$t('bp.transfers.chooseTorrent')}</button>
            <button class="bp-button" data-bp-focus="metadata:close" onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
          </div>
          {#if page.actionError(torrentKey)}
            <div class="bp-error" role="alert"><span>{page.actionError(torrentKey)}</span><button data-bp-focus="metadata:torrent-retry" onclick={() => page.retryAction(torrentKey)}>{$t('bp.transfers.retryAction')}</button></div>
          {/if}
        {:else}
          <p class="dialog-note">{$t('bp.transfers.emptyText')}</p>
          <div class="bp-actions dialog-actions">
            <button class="bp-button bp-primary" data-bp-focus="metadata:torrent" data-bp-default {...bpAction(page.actionPending(torrentKey), page.add.chooseTorrentFile)}><FileUp size={20} />{$t('bp.transfers.chooseTorrent')}</button>
            <button class="bp-button" data-bp-focus="metadata:close" onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
          </div>
          {#if page.actionError(torrentKey)}
            <div class="bp-error" role="alert"><span>{page.actionError(torrentKey)}</span><button data-bp-focus="metadata:torrent-retry" onclick={() => page.retryAction(torrentKey)}>{$t('bp.transfers.retryAction')}</button></div>
          {/if}
        {/if}
      {:else if page.dialog === 'files' && page.add.torrentInfo}
        {@const folderKey = page.add.addActionKey('download-folder')}
        {@const startKey = page.add.addActionKey('start')}
        <h2 id="transfer-dialog-title">{$t('bp.transfers.chooseFilesTitle')}</h2>
        <div class="torrent-summary"><strong>{page.add.torrentInfo.name}</strong><span>{bytesSize(page.add.torrentInfo.totalBytes)}</span></div>
        {#if page.add.restartNeeded}<p class="muted" role="status">{$t('modals.addDownloadRestartNeeded')}</p>{/if}
        <div class="destination-row">
          <div><span class="field-label">{$t('bp.transfers.destination')}</span><span class="path-value">{page.add.downloadDestination || '—'}</span></div>
          <button class="bp-button" data-bp-focus="files:folder" {...bpAction(page.actionPending(folderKey), page.add.chooseDownloadFolder)}><FolderOpen size={20} />{$t('bp.transfers.changeFolder')}</button>
          <button class="bp-button" data-bp-focus="files:path" onclick={page.add.editDownloadFolder}>{$t('bp.transfers.editPath')}</button>
        </div>
        {#if page.actionError(folderKey)}<div class="bp-error" role="alert"><span>{page.actionError(folderKey)}</span><button data-bp-focus="files:folder-retry" onclick={() => page.retryAction(folderKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
        <div class="file-list">
          <button class="file-choice all-files" role="checkbox" aria-checked={page.add.allFilesSelected} data-bp-focus="files:toggle-all" data-bp-default onclick={page.add.toggleAllFiles}>
            <span class="check-box" class:on={page.add.allFilesSelected}>{#if page.add.allFilesSelected}<Check size={18} />{/if}</span><span>{$t('bp.transfers.selectAll')}</span>
          </button>
          {#each page.add.torrentInfo.files as file, index (index)}
            <button class="file-choice" role="checkbox" aria-checked={page.add.selectedFiles[index]} data-bp-focus={`file:${index}`} onclick={() => (page.add.selectedFiles[index] = !page.add.selectedFiles[index])}>
              <span class="check-box" class:on={page.add.selectedFiles[index]}>{#if page.add.selectedFiles[index]}<Check size={18} />{/if}</span>
              <span class="file-path">{file.path}</span><span class="file-size">{bytesSize(file.size)}</span>
            </button>
          {/each}
        </div>
        <p class="muted">{$t('bp.transfers.selectedCount', { count: page.add.selectedFilesCount })} · {bytesSize(page.add.selectedFilesSize)}</p>
        <div class="option-list">
          <button class="file-choice option-choice" role="checkbox" aria-checked={page.add.autoInstall} data-bp-focus="files:auto-install" onclick={() => (page.add.autoInstall = !page.add.autoInstall)}>
            <span class="check-box" class:on={page.add.autoInstall}>{#if page.add.autoInstall}<Check size={18} />{/if}</span><span>{$t('bp.transfers.autoInstall')}<small>{$t('bp.transfers.autoInstallHint')}</small></span>
          </button>
          {#if page.add.canElevateAhead}
            <button class="file-choice option-choice" role="checkbox" aria-checked={page.add.elevateAhead} data-bp-focus="files:elevate-ahead" onclick={() => (page.add.elevateAhead = !page.add.elevateAhead)}>
              <span class="check-box" class:on={page.add.elevateAhead}>{#if page.add.elevateAhead}<Check size={18} />{/if}</span><span>{$t('bp.transfers.elevateAhead')}<small>{$t('bp.transfers.elevateAheadHint')}</small></span>
            </button>
          {/if}
        </div>
        {#if page.add.startReason}<p id={reasonId} class="bp-error" role="status">{page.add.startReason}</p>{/if}
        {#if page.actionError(startKey)}<div class="bp-error" role="alert"><span>{page.actionError(startKey)}</span>{#if !page.add.startReason}<button data-bp-focus="files:start-retry" onclick={page.add.startDownload}>{$t('bp.transfers.retryAction')}</button>{/if}</div>{/if}
        <div class="bp-actions dialog-actions">
          <button class="bp-button" data-bp-focus="files:cancel" onclick={page.closeDialog}>{$t('bp.transfers.cancel')}</button>
          <button class="bp-button bp-primary" data-bp-focus="files:start" {...bpAction(page.actionPending(startKey), page.add.startDownload, page.add.startReason, reasonId)}>
            <Download size={20} />{$t('bp.transfers.startDownload')}
          </button>
        </div>
      {:else if page.dialog === 'install'}
        {@const inspectKey = actionKey('install', page.install.installDownloadId, 'inspect')}
        {@const startKey = actionKey('install', page.install.installDownloadId, 'start')}
        {@const folderKey = actionKey('install', page.install.installDownloadId, 'folder')}
        {@const selectedInstallation = page.install.selectedInstallation}
        {@const installStage = page.install.selectedStage}
        <h2 id="transfer-dialog-title">{#if installStage === 'install-ready' && page.install.planInfo}{$t('bp.transfers.installPlanTitle')}{:else if installStage === 'install-progress'}{$t('bp.transfers.installProgressTitle')}{:else if installStage === 'choose-executable'}{$t('bp.transfers.chooseExecutable')}{:else if installStage === 'library' || installStage === 'installed'}{$t('bp.transfers.installComplete')}{:else if installStage === 'install-error'}{$t('bp.transfers.failed')}{:else}{$t('bp.transfers.installAnalyze')}{/if}</h2>

        {#if page.actionPending(inspectKey) || (!page.install.planInfo && !selectedInstallation && !page.actionError(inspectKey))}
          <p class="dialog-note">{$t('bp.transfers.installAnalyze')}</p>
          <div class="bp-actions dialog-actions"><button class="bp-button" data-bp-focus="install:close" data-bp-default onclick={page.closeDialog}>{$t('bp.transfers.close')}</button></div>
        {:else if page.actionError(inspectKey) && !page.install.planInfo && !selectedInstallation}
          <p class="bp-error" role="alert">{page.actionError(inspectKey)}</p>
          <div class="bp-actions dialog-actions">
            <button class="bp-button bp-primary" data-bp-focus="install:inspect-retry" data-bp-default onclick={() => page.install.inspectForInstall(page.install.installDownloadId)}><RefreshCw size={20} />{$t('bp.transfers.retryAction')}</button>
            <button class="bp-button" data-bp-focus="install:close" onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
          </div>
        {:else if installStage === 'install-ready' && page.install.planInfo && page.install.installPlan}
          <div class="install-rows">
            <div class="install-row"><span>{$t('bp.transfers.installSource')}</span><strong>{truncateMiddle(page.install.installPlan.sourcePath, 62)}</strong></div>
            <div class="install-row"><span>{$t('bp.transfers.installType')}</span><strong>{installTypeLabels(page.install.installPlan.type)}</strong></div>
            {#if page.install.planInfo.requiredBytes > 0}<div class="install-row"><span>{$t('bp.transfers.requiredSpace')}</span><strong class:danger-text={page.install.notEnoughSpace}>{bytesSize(page.install.planInfo.requiredBytes)}</strong></div>{/if}
            {#if page.install.planInfo.freeBytes > 0}<div class="install-row"><span>{$t('bp.transfers.freeSpace')}</span><strong class:danger-text={page.install.notEnoughSpace}>{bytesSize(page.install.planInfo.freeBytes)}</strong></div>{/if}
          </div>
          {#if page.install.startReason}<p id={reasonId} class="bp-error" role="alert">{page.install.startReason}</p>{/if}
          {#if page.install.controlledPlan || page.install.silentPlan}
            <div class="install-field">
              <span class="field-label">{$t('bp.transfers.installDestination')}</span>
              <p class="path-value">{page.install.installDestination || '—'}</p>
              <div class="bp-actions">
                <button class="bp-button" data-bp-focus="install:edit-path" onclick={page.install.editInstallFolder}>{$t('bp.transfers.editPath')}</button>
                <button class="bp-button" data-bp-focus="install:folder" {...bpAction(page.actionPending(folderKey), page.install.pickInstallFolder)}><FolderOpen size={20} />{$t('bp.transfers.changeFolder')}</button>
              </div>
              {#if page.actionError(folderKey)}<div class="bp-error" role="alert"><span>{page.actionError(folderKey)}</span><button data-bp-focus="install:folder-retry" onclick={() => page.retryAction(folderKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
            </div>
          {/if}
          {#if page.install.portablePlan}
            {#if page.install.planInfo.seeding}
              <p class="dialog-note">{$t('bp.transfers.seedingCopy')}</p>
            {:else}
              <div class="install-field"><span class="field-label">{$t('bp.transfers.installMode')}</span>
                <div class="bp-actions mode-actions">
                  <button class="bp-button" data-bp-focus="install:copy" aria-pressed={page.install.installMode === 'copy'} onclick={() => (page.install.installMode = 'copy')}>{$t('bp.transfers.copy')}</button>
                  <button class="bp-button" data-bp-focus="install:move" aria-pressed={page.install.installMode === 'move'} onclick={() => (page.install.installMode = 'move')}>{$t('bp.transfers.move')}</button>
                </div>
              </div>
            {/if}
          {/if}
          {#if page.install.externalPlan}
            <p class="dialog-note">{$t(page.install.silentPlan ? 'bp.transfers.silentNote' : 'bp.transfers.externalNote')}</p>
          {/if}
          {#if page.install.installPlan.type === 'unknown'}
            <p class="dialog-note">{$t('bp.transfers.unknownType')}</p>
            <div class="bp-actions dialog-actions vertical-actions">
              <button class="bp-button" data-bp-focus="install:source-folder" onclick={page.install.openInstallSource}><FolderOpen size={20} />{$t('bp.transfers.openSourceFolder')}</button>
              <button class="bp-button" data-bp-focus="install:pick-installer" onclick={() => page.install.chooseInstaller()}><FileUp size={20} />{$t('bp.transfers.pickInstaller')}</button>
              <button class="bp-button" data-bp-focus="install:enter-installer" onclick={() => page.install.chooseInstaller(true)}>{$t('bp.transfers.enterInstallerPath' as MessageKey)}</button>
              <button class="bp-button" data-bp-focus="install:add-executable" data-bp-default onclick={() => page.install.chooseGameExecutable()}><Gamepad2 size={20} />{$t('bp.transfers.pickGameExecutable')}</button>
              <button class="bp-button" data-bp-focus="install:enter-executable" onclick={() => page.install.chooseGameExecutable(true)}>{$t('bp.transfers.enterGameExecutablePath' as MessageKey)}</button>
            </div>
            {#each ['open-source', 'choose-installer', 'add-game'] as action}
              {@const errorKey = actionKey('install', page.install.installDownloadId, action)}
              {#if page.actionError(errorKey)}<div class="bp-error" role="alert"><span>{page.actionError(errorKey)}</span><button data-bp-focus={`retry:${errorKey}`} onclick={() => page.retryAction(errorKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
            {/each}
          {/if}
          <div class="bp-actions dialog-actions">
            <button class="bp-button" data-bp-focus="install:close-plan" onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
            {#if page.install.installPlan.type !== 'unknown'}
              <button class="bp-button bp-primary" data-bp-focus="install:start" data-bp-default {...bpAction(page.actionPending(startKey), page.install.startInstallFromPlan, page.install.startReason, reasonId)}>
                <Play size={20} />{$t(page.install.portablePlan && page.install.installMode === 'move' ? 'bp.transfers.moveAndInstall' : page.install.portablePlan ? 'bp.transfers.copyAndInstall' : page.install.installPlan.type.startsWith('archive_') ? 'bp.transfers.extractAndInstall' : page.install.silentPlan ? 'bp.transfers.installAction' : 'bp.transfers.runInstaller')}
              </button>
            {/if}
          </div>
          {#if page.actionError(startKey)}<div class="bp-error" role="alert"><span>{page.actionError(startKey)}</span>{#if !page.install.startReason}<button data-bp-focus="install:start-retry" onclick={page.install.startInstallFromPlan}>{$t('bp.transfers.retryAction')}</button>{/if}</div>{/if}
        {:else if installStage === 'install-progress' && selectedInstallation}
          {@const cancelReason = page.install.externalWait ? $t('bp.transfers.waitingExternal') : ''}
          {#if cancelReason}
            <p id={reasonId} class="dialog-note">{cancelReason}</p>
          {:else}
            <div class="install-progress">
              <div class="card-heading"><strong>{installStatusLabels(selectedInstallation.status)}</strong>{#if !installTotalUnknown(selectedInstallation)}<span>{progressPercent(selectedInstallation.progress)}%</span>{/if}</div>
              <ProgressBar value={selectedInstallation.progress * 100} indeterminate={installIndeterminate(selectedInstallation)} height={8.8} label={selectedInstallation.name} />
              {#if installTotalUnknown(selectedInstallation)}<p class="muted">{$t('bp.transfers.installWritten', { size: bytesSize(selectedInstallation.bytesDone) })}</p>{:else if selectedInstallation.status !== 'verifying'}<p class="muted">{$t('bp.transfers.installBytes', { done: bytesSize(selectedInstallation.bytesDone), total: bytesSize(selectedInstallation.bytesTotal) })}</p>{/if}
              {#if selectedInstallation.currentFile}<p class="path-value">{$t('bp.transfers.currentFile', { file: truncateMiddle(selectedInstallation.currentFile, 70) })}</p>{/if}
            </div>
          {/if}
          {#if page.actionError(actionKey('install', selectedInstallation.id, 'cancel'))}<p class="bp-error" role="alert">{page.actionError(actionKey('install', selectedInstallation.id, 'cancel'))}</p>{/if}
          <div class="bp-actions dialog-actions">
            <button class="bp-button" data-bp-focus="install:minimize" data-bp-default onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
            <button class="bp-button bp-danger" data-bp-focus="install:cancel" {...bpAction(page.actionPending(actionKey('install', selectedInstallation.id, 'cancel')), () => page.askConfirmation({ kind: 'cancel-install', installId: selectedInstallation.id }), cancelReason, reasonId)}>
              <X size={20} />{$t('bp.transfers.cancelInstall')}
            </button>
          </div>
        {:else if installStage === 'choose-executable' && selectedInstallation}
          {@const executableReason = page.install.chosenExecutable ? '' : $t('bp.transfers.chooseExecutable')}
          <p id={reasonId} class="dialog-note">{$t('bp.transfers.chooseExecutable')}</p>
          <div class="candidate-list" role="radiogroup" aria-label={$t('bp.transfers.chooseExecutable')}>
            {#each page.install.candidatePaths as path, index (path)}
              <button class="candidate" role="radio" aria-checked={page.install.chosenExecutable === path} data-bp-focus={`executable:${index}`} onclick={() => (page.install.chosenExecutable = path)}>
                <span class="radio-dot" class:on={page.install.chosenExecutable === path}></span><span>{path}</span>
              </button>
            {/each}
          </div>
          {@const chooseKey = actionKey('install', selectedInstallation.id, 'choose-executable')}
          {@const confirmKey = actionKey('install', selectedInstallation.id, 'confirm-executable')}
          {#if page.actionError(chooseKey)}<div class="bp-error" role="alert"><span>{page.actionError(chooseKey)}</span><button data-bp-focus="executable:manual-retry" onclick={() => page.retryAction(chooseKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
          {#if page.actionError(confirmKey)}<div class="bp-error" role="alert"><span>{page.actionError(confirmKey)}</span><button data-bp-focus="executable:confirm-retry" onclick={() => page.retryAction(confirmKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
          <div class="bp-actions dialog-actions">
            <button class="bp-button" data-bp-focus="executable:manual" {...bpAction(page.actionPending(chooseKey), page.install.chooseManualExecutable)}><FileUp size={20} />{$t('bp.transfers.pickManually')}</button>
            <button class="bp-button" data-bp-focus="executable:path" onclick={page.install.enterExecutablePath}>{$t('bp.transfers.enterExecutablePath')}</button>
            <button class="bp-button" data-bp-focus="executable:close" onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
            <button class="bp-button bp-primary" data-bp-focus="executable:confirm" data-bp-default {...bpAction(page.actionPending(confirmKey), page.install.confirmExecutableChoice, executableReason, reasonId)}>{$t('bp.transfers.confirmExecutable')}</button>
          </div>
        {:else if (installStage === 'library' || installStage === 'installed') && selectedInstallation}
          <div class="installed-summary">
            <span class="success-icon"><CircleCheck size={32} /></span>
            <p>{selectedInstallation.name}</p>
            <div class="install-rows">
              <div class="install-row"><span>{$t('bp.transfers.gameFolder')}</span><strong>{truncateMiddle(selectedInstallation.destination, 62)}</strong></div>
              <div class="install-row"><span>{$t('bp.transfers.gameVersion')}</span><strong>{selectedInstallation.detectedVersion || $t('bp.transfers.unknownVersion')}</strong></div>
            </div>
          </div>
          {#if page.install.askCleanup && page.install.selectedDownload && !page.install.cleanupResolved}
            <div class="cleanup-field">
              <strong>{$t('bp.transfers.cleanupTitle')}</strong><p class="dialog-note">{$t('bp.transfers.cleanupPrompt')}</p>
              {#if page.install.seedingNow}<p class="bp-error" role="alert">{$t('bp.transfers.seedingWarning')}</p>{/if}
              <div class="bp-actions">
                <button class="bp-button bp-danger" data-bp-focus="install:delete-files" onclick={() => page.askConfirmation({ kind: 'delete-files', downloadId: selectedInstallation.downloadId })}><Trash2 size={20} />{$t('bp.transfers.deleteFiles')}</button>
                <button class="bp-button" data-bp-focus="install:keep-files" data-bp-default onclick={() => (page.install.cleanupResolved = true)}>{$t('bp.transfers.keepFiles')}</button>
              </div>
            </div>
          {/if}
          {#if page.actionError(actionKey('install', selectedInstallation.downloadId, 'delete-files'))}<p class="bp-error" role="alert">{page.actionError(actionKey('install', selectedInstallation.downloadId, 'delete-files'))}</p>{/if}
          <div class="bp-actions dialog-actions">
            {#if selectedInstallation.gameId}
              <button class="bp-button bp-primary" data-bp-focus="install:open-library" data-bp-default={page.install.askCleanup && !page.install.cleanupResolved ? undefined : ''} onclick={() => page.routeCompletedInstall(selectedInstallation)}><Gamepad2 size={20} />{$t('bp.transfers.openLibrary')}</button>
            {/if}
            <button class="bp-button" data-bp-focus="install:close-done" data-bp-default={selectedInstallation.gameId ? undefined : ''} onclick={page.closeDialog}>{$t('common.done')}</button>
          </div>
        {:else if installStage === 'install-error' && selectedInstallation}
          <div class="install-error-summary">
            <strong>{selectedInstallation.name}</strong>
            {#if selectedInstallation.status === 'failed'}<p class="bp-error" role="alert">{page.failedInstallText(selectedInstallation)}</p>{:else}<p class="muted">{page.stoppedInstallText(selectedInstallation)}</p>{/if}
          </div>
          {@const retryKey = actionKey('install', selectedInstallation.id, 'retry')}
          {@const dismissKey = actionKey('install', selectedInstallation.id, 'dismiss')}
          {@const retryable = needsInteractiveInstall(selectedInstallation.error) || canRetryInstall(selectedInstallation.error)}
          {#if page.actionError(retryKey)}<div class="bp-error" role="alert"><span>{page.actionError(retryKey)}</span><button data-bp-focus="install:retry-action" onclick={() => page.retryAction(retryKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
          {#if page.actionError(dismissKey)}<div class="bp-error" role="alert"><span>{page.actionError(dismissKey)}</span><button data-bp-focus="install:dismiss-action" onclick={() => page.retryAction(dismissKey)}>{$t('bp.transfers.retryAction')}</button></div>{/if}
          <div class="bp-actions dialog-actions">
            <button class="bp-button" data-bp-focus="install:error-close" data-bp-default={!retryable || undefined} onclick={page.closeDialog}>{$t('bp.transfers.close')}</button>
            <button class="bp-button" data-bp-focus="install:dismiss" {...bpAction(page.actionPending(dismissKey), () => page.askConfirmation({ kind: 'dismiss-install', installId: selectedInstallation.id }))}>{$t('bp.transfers.dismissInstall')}</button>
            {#if retryable}
              <button class="bp-button bp-primary" data-bp-focus="install:retry" data-bp-default {...bpAction(page.actionPending(retryKey), needsInteractiveInstall(selectedInstallation.error) ? page.install.retryInstallationManually : page.install.retryInstallation)}><RefreshCw size={20} />{needsInteractiveInstall(selectedInstallation.error) ? $t('bp.transfers.installManually') : $t('bp.transfers.retryInstall')}</button>
            {/if}
          </div>
        {/if}
      {:else if page.dialog === 'confirm' && page.confirmation}
        {@const confirmKey = page.confirmation.kind === 'cancel-download'
          ? actionKey('download', page.confirmation.downloadId, 'cancel')
          : page.confirmation.kind === 'remove-download'
            ? actionKey('download', page.confirmation.downloadId, 'remove')
            : page.confirmation.kind === 'cancel-install'
              ? actionKey('install', page.confirmation.installId, 'cancel')
              : page.confirmation.kind === 'dismiss-install'
                ? actionKey('install', page.confirmation.installId, 'dismiss')
                : actionKey('install', page.confirmation.downloadId, 'delete-files')}
        <h2 id="transfer-dialog-title">{page.confirmation.kind === 'cancel-download' ? $t('bp.transfers.cancelDownloadTitle') : page.confirmation.kind === 'remove-download' ? $t('bp.transfers.removeDownloadTitle') : page.confirmation.kind === 'cancel-install' ? $t('bp.transfers.cancelInstallTitle') : page.confirmation.kind === 'dismiss-install' ? $t('bp.transfers.dismissInstallTitle') : $t('bp.transfers.deleteFilesTitle')}</h2>
        <p class="dialog-note">{page.confirmation.kind === 'cancel-download' ? $t('bp.transfers.cancelDownloadText') : page.confirmation.kind === 'remove-download' ? $t('bp.transfers.removeDownloadText') : page.confirmation.kind === 'cancel-install' ? $t('bp.transfers.cancelInstallText') : page.confirmation.kind === 'dismiss-install' ? $t('bp.transfers.dismissInstallText') : $t('bp.transfers.deleteFilesText')}</p>
        {#if page.actionError(confirmKey)}<p class="bp-error" role="alert">{page.actionError(confirmKey)}</p><button class="bp-button" data-bp-focus="confirm:retry" onclick={page.confirmDangerousAction}>{$t('bp.transfers.retryAction')}</button>{/if}
        <div class="bp-actions dialog-actions">
          <button class="bp-button" data-bp-focus="confirm:cancel" data-bp-default {...bpAction(page.actionPending(confirmKey), page.leaveConfirmation)}>{$t('bp.transfers.cancel')}</button>
          <button class="bp-button bp-danger" data-bp-focus="confirm:accept" {...bpAction(page.actionPending(confirmKey), page.confirmDangerousAction)}>{$t('bp.transfers.confirm')}</button>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .dialog-veil { position: fixed; inset: 0; z-index: var(--z-bp-dialog); display: flex; align-items: center; justify-content: center; padding: 2.2rem; background: rgba(4, 7, 12, .78); }
  .transfer-dialog { width: min(70.4rem, 100%); max-height: min(90vh, 68.2rem); overflow: auto; display: flex; flex-direction: column; gap: 1.1rem; padding: 1.65rem; border: 1px solid var(--border-strong); border-radius: 1.21rem; background: var(--surface-2); color: var(--text); box-shadow: 0 1.65rem 5.5rem rgba(0, 0, 0, .45); }
  .transfer-dialog h2 { margin: 0; font-size: 1.25em; }
  .dialog-note { margin: 0; color: var(--text-2); font-size: .9em; line-height: 1.5; }
  .dialog-actions { justify-content: flex-end; flex-wrap: wrap; margin-top: .275rem; }
  .vertical-actions { flex-direction: column; align-items: stretch; }
  .vertical-actions .bp-button { justify-content: flex-start; }
  .torrent-summary { display: flex; justify-content: space-between; align-items: baseline; gap: 1.1rem; font-size: .95em; }
  .torrent-summary strong { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .torrent-summary span { flex: none; color: var(--text-3); }
  .destination-row { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: end; gap: .66rem; }
  .destination-row > div { display: flex; flex-direction: column; gap: .275rem; min-width: 0; }
  .field-label { color: var(--text-3); font-size: .76em; }
  .path-value { display: block; margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-2); font-size: .82em; }
  .file-list { max-height: 25vh; overflow: auto; display: flex; flex-direction: column; gap: .22rem; padding: .495rem; background: var(--surface); border-radius: .825rem; }
  .file-choice { width: 100%; display: flex; align-items: center; gap: .715rem; padding: .715rem .66rem; border-radius: .495rem; color: var(--text); text-align: left; font: inherit; font-size: .82em; }
  .file-choice:hover, .candidate:hover { background: var(--hover); }
  .file-choice[aria-checked='true'] { background: var(--hover-strong); }
  .check-box { width: 1.32rem; height: 1.32rem; flex: none; display: inline-flex; align-items: center; justify-content: center; border: 1px solid var(--border-strong); border-radius: .33rem; color: var(--accent-on); }
  .check-box.on { background: var(--accent); border-color: var(--accent-bright); color: var(--accent-on); }
  .all-files { border-bottom: 1px solid var(--border); }
  .file-path { min-width: 0; flex: 1; overflow-wrap: anywhere; }
  .file-size { flex: none; color: var(--text-3); }
  .option-list { display: flex; flex-direction: column; gap: .22rem; }
  .option-choice { align-items: flex-start; }
  .option-choice > span:last-child { display: flex; flex-direction: column; gap: .22rem; }
  .option-choice small { color: var(--text-3); font-size: .9em; }

  .install-rows { display: flex; flex-direction: column; gap: .33rem; }
  .install-row { display: flex; align-items: baseline; justify-content: space-between; gap: 1.1rem; padding: .605rem 0; border-bottom: 1px solid var(--border); font-size: .84em; }
  .install-row span { flex: none; color: var(--text-3); }
  .install-row strong { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; text-align: right; }
  .install-field, .cleanup-field { display: flex; flex-direction: column; gap: .66rem; }
  .mode-actions .bp-button[aria-pressed='true'] { border-color: var(--accent-bright); background: color-mix(in srgb, var(--accent) 28%, var(--surface-3)); }
  .install-progress { display: flex; flex-direction: column; gap: .77rem; }
  .candidate-list { max-height: 35vh; overflow: auto; display: flex; flex-direction: column; gap: .275rem; padding: .44rem; border-radius: .77rem; background: var(--surface); }
  .candidate { display: flex; align-items: center; gap: .77rem; padding: .77rem; border-radius: .44rem; color: var(--text); text-align: left; font: inherit; overflow-wrap: anywhere; }
  .candidate[aria-checked='true'] { background: var(--hover-strong); }
  .radio-dot { width: 1.21rem; height: 1.21rem; flex: none; border: 1px solid var(--border-strong); border-radius: 50%; }
  .radio-dot.on { background: var(--accent-bright); box-shadow: inset 0 0 0 3px var(--surface-2); }
  .installed-summary { display: flex; flex-direction: column; gap: .88rem; }
  .installed-summary > p { margin: 0; font-size: 1.05em; font-weight: 600; }
  .success-icon { color: var(--success); }
  .install-error-summary { display: flex; flex-direction: column; gap: .77rem; }
  .install-error-summary > strong { font-size: 1em; }

  @media (max-width: 780px) {
    .destination-row { grid-template-columns: 1fr 1fr; }
    .destination-row > div { grid-column: 1 / -1; }
  }
</style>
