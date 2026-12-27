<script lang="ts">
  import { ArrowDown, ArrowLeft, ArrowUp, Check, ChevronLeft, ChevronRight, Download, Heart, Play, RotateCw, Square, X } from '@lucide/svelte';
  import { bpAction } from '../button';
  import Artwork from '../../components/Artwork.svelte';
  import StoreLinks from '../../components/StoreLinks.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import ProgressBar from '../../components/ProgressBar.svelte';
  import LibrarySetup from './LibrarySetup.svelte';
  import { downloadActive } from '../../game/transfers';
  import { languageLabel } from '../../game/view';
  import { hasRequirements } from '../../game/extras';
  import { GAME_STATUSES, statusLabel } from '../../game/status';
  import { t, type MessageKey, type Params } from '../../i18n';
  import { goAccepts } from '../../downloads/actions';
  import { installActive, installStatusLabels } from '../../stores/install';
  import { settings } from '../../stores/settings';
  import { platformBadge } from '../../library/emulation';
  import type { BigPictureCommand } from '../input';
  import type { RequestText } from '../contracts';
  import { bytesSize, progressPercent, relativeDate } from '../../utils/format';
  import { installErrorText } from '../../install/installErrors';
  import { installTotalUnknown } from '../../install/progress';
  import { bigpictureCatalog } from '../../i18n/catalog/en/bigpictureCatalog';
  import { createGameScreen } from './gameScreen.svelte';

  let { id, onback, ondownloads, onlaunch, requestText }: {
    id: string;
    onback: () => void;
    ondownloads: () => void;
    onlaunch: (id: string) => Promise<boolean>;
    requestText: RequestText;
  } = $props();

  type CatalogMessage = keyof typeof bigpictureCatalog;
  const bp = (key: CatalogMessage, params?: Params) => $t(key as MessageKey, params);

  const page = createGameScreen({
    get id() { return id; },
    ondownloads: () => ondownloads(),
    onlaunch: (gameId) => onlaunch(gameId),
    requestText: (input) => requestText(input),
    bp,
  });
  const { details, prompt } = page;

  export function handleCommand(command: BigPictureCommand): boolean {
    return page.handleCommand(command);
  }
  const reasonId = $props.id();
</script>

<div class="bp-game">
  <div class="game-content" inert={Boolean(page.dialog)}>
    <header class="page-head">
      <button class="large-button secondary back-button" data-bp-focus="game:back" onclick={onback}><ArrowLeft size="2rem" />{bp('bp.game.back')}</button>
      <div class="head-tabs" role="tablist" aria-label={page.title}>
        <button class="tab" class:selected={page.activeTab === 'overview'} role="tab" aria-selected={page.activeTab === 'overview'} data-bp-focus="game:tab:overview" onclick={() => page.activeTab = 'overview'}>{bp('bp.game.tabOverview')}</button>
        {#if !details.sideloaded}<button class="tab" class:selected={page.activeTab === 'releases'} role="tab" aria-selected={page.activeTab === 'releases'} data-bp-focus="game:tab:releases" onclick={page.openReleases}>{bp('bp.game.tabReleases')}<span>{page.availableReleases.length}</span></button>{/if}
      </div>
    </header>

    {#if details.loading && !page.catalogGame && !page.localGame}
      <div class="loading-state" role="status"><Spinner size="lg" /><span>{bp('bp.game.loading')}</span></div>
    {:else if details.failed && !page.catalogGame && !page.localGame}
      <section class="bp-empty" role="alert">
        <h1>{bp('bp.game.loadFailed')}</h1>
        <button class="large-button primary" data-bp-focus="game:retry-details" data-bp-default onclick={() => void details.retryDetails()}><RotateCw size="1.8rem" />{bp('bp.game.retry')}</button>
      </section>
    {:else}
      <section class="hero" style:background-image={`linear-gradient(90deg, var(--bg) 0%, color-mix(in srgb, var(--bg) 85%, transparent) 55%, color-mix(in srgb, var(--bg) 40%, transparent) 100%), linear-gradient(0deg, var(--bg), transparent 70%), url("${page.hero}")`}>
        <div class="hero-cover"><Artwork src={page.cover} alt={page.title} label={page.title} ratio="3 / 4" width={286} radius="1.4rem" /></div>
        <div class="hero-info">
          <span class="eyebrow">{bp('bp.game.eyebrow')}</span>
          <h1>{page.title}</h1>
          {#if page.gameMeta}<p class="meta-line">{page.gameMeta}</p>{/if}
          {#if page.genres.length}<div class="genre-list">{#each page.genres.slice(0, 5) as genre (genre)}<span>{genre}</span>{/each}</div>{/if}
          <StoreLinks links={page.metadata?.storeLinks} onopen={(store) => void page.openStore(store)} focusPrefix="game:store:" />
          <div class="badges">
            {#if page.running}<span class="badge running"><span class="dot"></span>{bp('bp.game.running')}</span>
            {:else if details.installed}<span class="badge installed">{bp('bp.game.installed')}</span>
            {:else if page.localGame}<span class="badge">{bp('bp.game.notInstalled')}</span>{/if}
            {#if details.emulated && page.localGame?.emulation}<span class="badge">{platformBadge(page.localGame.emulation.platform)}</span>{/if}
            {#if page.localGame?.status}<span class="badge status">{statusLabel(page.localGame.status)}</span>{/if}
          </div>
          <div class="hero-actions">
            {#if details.installed && page.localGame}
              {#if page.running}
                <button class="large-button danger" data-bp-focus="game:play-toggle" data-bp-default onclick={() => { page.pageError = ''; page.showDialog('stop'); }}><Square size="1.8rem" fill="currentColor" />{bp('bp.game.stop')}</button>
              {:else if page.launchable}
                <button class="large-button primary" data-bp-focus="game:play-toggle" data-bp-default aria-busy={page.launchBusy || undefined} onclick={() => void page.launch()}>{#if page.launchBusy}<Spinner tone="current" />{$t('bp.starting')}{:else}<Play size="1.9rem" fill="currentColor" />{bp('bp.game.launch')}{/if}</button>
              {/if}
            {:else if page.currentInstall && installActive(page.currentInstall.status)}
              <button class="large-button primary" data-bp-focus="game:hero:continue-install" data-bp-default onclick={ondownloads}><Download size="1.9rem" />{bp('bp.game.installContinue')}</button>
            {:else if page.currentDownload?.status === 'completed'}
              <button class="large-button primary" data-bp-focus="game:hero:continue-install" data-bp-default onclick={ondownloads}><Download size="1.9rem" />{bp('bp.game.installContinue')}</button>
            {:else if page.currentDownload}
              <button class="large-button primary" data-bp-focus="game:download-status" data-bp-default onclick={ondownloads}><Download size="1.9rem" />{bp('bp.game.downloads')}</button>
            {:else}
              <button class="large-button primary" data-bp-focus="game:see-releases" data-bp-default onclick={page.openReleases}><Download size="1.9rem" />{page.heroDownloadLabel}</button>
            {/if}
            {#if !page.localGame && page.canonicalId}
              <button class="large-button secondary" data-bp-focus="game:add-library" {...bpAction(page.addingToLibrary, page.addToLibrary)}><Check size="1.8rem" />{bp('bp.game.addToLibrary')}</button>
            {/if}
            {#if page.localGame}
              <button class="large-button secondary" data-bp-focus="game:favorite" aria-pressed={Boolean(page.localGame.favorite)} {...bpAction(page.changingFavorite, () => void page.toggleFavorite())}><Heart size="1.8rem" fill={page.localGame.favorite ? 'currentColor' : 'none'} />{page.localGame.favorite ? bp('bp.game.favoriteRemove') : bp('bp.game.favoriteAdd')}</button>
              <button class="large-button secondary" data-bp-focus="game:status" onclick={() => { page.dialogError = ''; page.showDialog('status'); }}>{bp('bp.game.status')}: {statusLabel(page.localGame.status)}</button>
            {/if}
          </div>
          {#if details.installed && page.localGame && !page.running && !page.launchable}<p class="launch-note">{bp('bp.game.noExecutable')}</p>{/if}
        </div>
      </section>

      {#if details.metadataError}<div class="page-error" role="alert">{details.metadataError}</div>{/if}
      {#if page.pageError}<div class="page-error" role="alert">{page.pageError}</div>{/if}

      {#if page.currentDownload}
        <section class="state-card" aria-label={bp('bp.game.downloadStatus')}>
          <div class="state-heading">
            <div><span class="section-kicker">{bp('bp.game.downloadStatus')}</span><h2>{page.currentDownload.name}</h2></div>
            <span class="state-label">{page.downloadStatus(page.currentDownload)}</span>
          </div>
          <div class="progress-track" role="progressbar" aria-valuenow={progressPercent(page.currentDownload.progress)} aria-valuemin="0" aria-valuemax="100"><span style:width={`${progressPercent(page.currentDownload.progress)}%`}></span></div>
          <div class="progress-foot"><span>{page.formattedSize(page.currentDownload.downloaded)} / {page.formattedSize(page.currentDownload.total)}</span><span>{progressPercent(page.currentDownload.progress)}%</span></div>
          <div class="state-actions">
            {#if goAccepts(page.currentDownload.status, 'pause')}
              <button class="large-button secondary" data-bp-focus="game:download-toggle" {...bpAction(page.changingDownloadState, () => void page.setDownloadPaused(false))}>{bp('bp.game.downloadPause')}</button>
            {:else if goAccepts(page.currentDownload.status, 'resume')}
              <button class="large-button secondary" data-bp-focus="game:download-toggle" {...bpAction(page.changingDownloadState, () => void page.setDownloadPaused(true))}>{page.currentDownload.status === 'failed' ? bp('bp.game.downloadRetry') : bp('bp.game.downloadResume')}</button>
            {/if}
            {#if downloadActive(page.currentDownload.status)}
              <button class="large-button secondary" data-bp-focus="game:download-cancel" onclick={() => void page.requestCancelDownload()}>{bp('bp.game.downloadCancel')}</button>
            {:else}
              <button class="large-button primary" data-bp-focus="game:open-downloads" onclick={ondownloads}>{bp('bp.game.downloads')}</button>
            {/if}
          </div>
        </section>
      {/if}

      {#if page.currentInstall}
        <section class="state-card install-card" aria-label={page.installStatusText()}>
          <div class="state-heading"><div><span class="section-kicker">{bp('bp.game.installation')}</span><h2>{page.currentInstall.name}</h2></div><span class="state-label">{page.installStatusText()}</span></div>
          {#if installActive(page.currentInstall.status)}
            {#if installTotalUnknown(page.currentInstall)}
              <div class="progress-unknown"><ProgressBar value={0} indeterminate height={11} label={page.currentInstall.name} /></div>
            {:else}
              <div class="progress-track" role="progressbar" aria-valuenow={progressPercent(page.currentInstall.progress)} aria-valuemin="0" aria-valuemax="100"><span style:width={`${progressPercent(page.currentInstall.progress)}%`}></span></div>
            {/if}
            <div class="progress-foot"><span>{page.currentInstall.currentFile || installStatusLabels(page.currentInstall.status)}</span><span>{installTotalUnknown(page.currentInstall) ? $t('bp.transfers.installWritten', { size: bytesSize(page.currentInstall.bytesDone) }) : `${progressPercent(page.currentInstall.progress)}%`}</span></div>
          {:else if page.currentInstall.status === 'failed'}
            <p class="install-error" role="alert">{$t('downloads.done.failed', { error: installErrorText(page.currentInstall.error) })}</p>
          {/if}
          {#if page.currentInstall.status !== 'completed'}
            <div class="state-actions"><button class="large-button primary" data-bp-focus="game:install:continue" onclick={ondownloads}>{bp('bp.game.installContinue')}</button></div>
          {/if}
        </section>
      {/if}

      {#if page.activeTab === 'overview'}
        <section class="detail-layout">
          <article class="description-card">
            <h2>{bp('bp.game.description')}</h2>
            {#if page.summary}
              <p class="summary summary-preview">{page.summary}</p>
              <button class="large-button secondary description-open" data-bp-focus="game:description:open" onclick={page.openDescription}>{bp('bp.game.readDescription')}<ChevronRight size="1.8rem" /></button>
            {:else}<p class="muted">{bp('bp.game.noDescription')}</p>{/if}
          </article>
          <article class="screenshots-card">
            <h2>{bp('bp.game.screenshots')}</h2>
            {#if page.displayShots.length}
              <div class="screenshots">
                {#each page.displayShots as shot, index (shot.id)}
                  <button class="shot" data-bp-focus={`game:screenshot:${encodeURIComponent(shot.id)}`} aria-label={bp('bp.game.screenshotOpen', { number: index + 1 })} onclick={() => page.openScreenshot(index)}><Artwork src={shot.url || shot.path} alt="" width="auto" ratio="16 / 9" /></button>
                {/each}
              </div>
            {:else}<p class="muted">{bp('bp.game.noScreenshots')}</p>{/if}
          </article>
        </section>
        {#if hasRequirements(page.requirements) || page.dlc.total > 0}
          <section class="detail-extras">
            {#if hasRequirements(page.requirements)}
              <article class="description-card">
                <h2>{bp('bp.game.requirements')}</h2>
                <div class="requirement-columns">
                  {#each [{ title: bp('bp.game.requirementsMinimum'), list: page.requirements.minimum }, { title: bp('bp.game.requirementsRecommended'), list: page.requirements.recommended }] as column (column.title)}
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
            {#if page.dlc.total > 0}
              <article class="description-card">
                <h2>{bp('bp.game.dlc', { count: page.dlc.total })}</h2>
                <ul class="dlc-list">
                  {#each page.dlc.items as item (item.appId)}<li>{item.name}</li>{/each}
                </ul>
                {#if page.dlc.collapsible}
                  <button class="large-button secondary description-open" data-bp-focus="game:dlc:toggle" onclick={() => page.dlcExpanded = !page.dlcExpanded}>{page.dlcExpanded ? bp('bp.game.dlcCollapse') : bp('bp.game.dlcShowAll')}</button>
                {/if}
              </article>
            {/if}
          </section>
        {/if}
        {#if page.localGame?.notes}
          <section class="detail-extras">
            <article class="description-card">
              <h2>{bp('bp.game.notes')}</h2>
              <p class="summary">{page.localGame.notes}</p>
            </article>
          </section>
        {/if}
      {:else}
        <section class="release-section" aria-label={bp('bp.game.releases')}>
          <div class="section-title"><div><span class="section-kicker">{bp('bp.game.eyebrow')}</span><h2>{bp('bp.game.releases')}</h2></div>
            {#if details.releasesLoading}<span class="loading-inline">{bp('bp.game.releaseLoading')}</span>{/if}
          </div>
          {#if details.releasesFailed}
            <div class="notice error" role="alert"><span>{bp('bp.game.releaseFailed')}</span><button class="large-button secondary" data-bp-focus="game:retry-releases" onclick={() => void details.retryReleases()}><RotateCw size="1.7rem" />{bp('bp.game.releaseRetry')}</button></div>
          {:else if details.releasesLoading && !details.releaseGroups.length}
            <div class="loading-state compact" role="status"><Spinner size="lg" /><span>{bp('bp.game.releaseLoading')}</span></div>
          {:else if !page.availableReleases.length}
            <div class="bp-empty small"><h2>{bp('bp.game.releaseEmpty')}</h2></div>
          {:else}
            <div class="release-grid">
              {#each page.orderedReleases as group, index (group.release.id)}
                {@const release = group.release}
                {@const removed = release.availability === 'removed'}
                {#if index === page.consoleStart}<h3 class="release-group">{bp('bp.game.consoleHeading')}</h3>{/if}
                <button class="release-card" class:unavailable={removed} data-bp-focus={`game:release:${encodeURIComponent(release.id)}`} {...bpAction(prompt.pendingReleaseId === release.id, () => void page.beginDownload(release.id), removed ? bp('bp.game.releaseRemoved') : '')}>
                  <span class="release-heading"><strong>{release.version || release.rawTitle}</strong>{#if release.platform}<span class="console-chip">{platformBadge(release.platform)}</span>{/if}{#if release.new}<span class="new-badge">{$t('release.new')}</span>{/if}</span>
                  <span class="release-name">{release.rawTitle}</span>
                  {#if release.edition}<span class="release-edition">{release.edition}</span>{/if}
                  <span class="release-info"><span>{page.formattedSize(release.size)}</span>{#if release.languages?.length}<span>{languageLabel(release.languages)}</span>{/if}<span>{relativeDate(release.uploadedAt)}</span></span>
                  <span class="release-source">{group.sourceName}{#if release.repacker} · {release.repacker}{/if}{#if group.duplicates?.length}<span> · +{group.duplicates.length}</span>{/if}</span>
                  {#if removed}<span class="release-unavailable">{bp('bp.game.releaseRemoved')}</span>{:else}<span class="release-cta">{prompt.pendingReleaseId === release.id ? bp('bp.game.prepareRelease') : page.transferRunning ? bp('bp.game.installContinue') : bp('bp.game.releaseDownload')}<ChevronRight size="1.8rem" /></span>{/if}
                </button>
              {/each}
            </div>
          {/if}
        </section>
      {/if}
    {/if}
  </div>

  {#if page.dialog}
    <div class="dialog-backdrop">
      <div class="bp-dialog" class:screenshot-dialog={page.dialog === 'screenshot'} class:description-dialog={page.dialog === 'description'} role="dialog" aria-modal="true" aria-labelledby="bp-game-dialog-title" tabindex="-1" bind:this={page.dialogRoot} data-bp-scope>
        {#if page.dialog === 'download'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.downloads')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.downloadTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.downloadClose')} data-bp-focus="game:dialog:download-close" onclick={() => void page.closeDialog()}><X size="2rem" /></button></header>
          {#if prompt.downloadStep === 'preparing'}
            <div class="loading-state compact" role="status"><Spinner size="lg" /><span>{bp('bp.game.prepareRelease')}</span></div>
          {:else if prompt.downloadStep === 'prepare-error'}
            <div class="dialog-error" role="alert">{prompt.dialogError}</div>
            <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:retry-prepare" data-bp-default onclick={() => void prompt.retry()}><RotateCw size="1.8rem" />{bp('bp.game.releaseRetry')}</button><button class="large-button secondary" data-bp-focus="game:dialog:close" onclick={() => void page.closeDialog()}>{bp('bp.game.cancel')}</button></div>
          {:else if prompt.downloadStep === 'fetching'}
            <div class="loading-state compact" role="status"><Spinner size="lg" /><span>{bp('bp.game.downloadFetching')}</span></div>
          {:else if prompt.downloadStep === 'fetch-error'}
            <div class="dialog-error" role="alert">{prompt.dialogError}</div>
            <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:retry-metadata" data-bp-default onclick={() => void prompt.retry()}><RotateCw size="1.8rem" />{bp('bp.game.releaseRetry')}</button><button class="large-button secondary" data-bp-focus="game:dialog:close" onclick={() => void page.closeDialog()}>{bp('bp.game.cancel')}</button></div>
          {:else if prompt.torrent}
            <div class="torrent-summary"><strong>{prompt.torrent.name}</strong><span>{page.formattedSize(prompt.torrent.totalBytes)}</span></div>
            {#if prompt.restartNeeded}<p class="muted" role="status">{$t('modals.addDownloadRestartNeeded')}</p>{/if}
            {#if !$settings?.libraryPath}<LibrarySetup focusPrefix="game:dialog:" {requestText} next={() => page.dialogRoot?.querySelector<HTMLButtonElement>('[data-bp-focus="game:dialog:start"]:not([aria-disabled="true"])')} />{/if}
            {#if prompt.consoleDownload.platform}
              <p class="muted">{bp('bp.game.consoleNote')}</p>
              {#if prompt.dialogError}<div class="dialog-error" role="alert">{prompt.dialogError}</div>{/if}
            {:else}
            <div class="destination-card"><div><span class="field-label">{bp('bp.game.downloadDestination')}</span><span class="path">{prompt.destination || '—'}</span></div><div class="destination-actions"><button class="large-button secondary" data-bp-focus="game:dialog:destination" onclick={() => void prompt.changeDestination()}>{bp('bp.game.changeDestination')}</button><button class="large-button secondary" data-bp-focus="game:dialog:browse-destination" onclick={() => void prompt.browseDestination()}>{bp('bp.game.browseFolder')}</button></div></div>
            <div class="file-heading"><span class="field-label">{bp('bp.game.selectFiles')}</span><button class="text-button" data-bp-focus="game:dialog:select-all" onclick={prompt.toggleAllFiles}>{prompt.selectedCount === prompt.torrent.files.length ? bp('bp.game.deselectAll') : bp('bp.game.selectAll')}</button></div>
            <div class="file-list" role="group" aria-label={bp('bp.game.selectFiles')}>
              {#each prompt.torrent.files as file, index (`${index}:${file.path}`)}
                <button class="file-row" role="checkbox" aria-checked={Boolean(prompt.selectedFiles[index])} data-bp-focus={`game:dialog:file:${index}`} onclick={() => prompt.selectedFiles[index] = !prompt.selectedFiles[index]}>
                  <span class="check-box" class:on={prompt.selectedFiles[index]}>{#if prompt.selectedFiles[index]}<Check size="1.6rem" />{/if}</span><span class="file-path">{file.path}</span><span class="file-size">{page.formattedSize(file.size)}</span>
                </button>
              {/each}
            </div>
            <div class="selected-summary">{bp('bp.game.selectedFiles', { count: prompt.selectedCount, size: page.formattedSize(prompt.selectedBytes) })}</div>
            <button class="option-row" role="checkbox" aria-checked={prompt.autoInstall} data-bp-focus="game:dialog:auto-install" onclick={() => prompt.autoInstall = !prompt.autoInstall}>
              <span class="check-box" class:on={prompt.autoInstall}>{#if prompt.autoInstall}<Check size="1.6rem" />{/if}</span><span><strong>{bp('bp.game.autoInstall')}</strong><small>{bp('bp.game.autoInstallHint')}</small></span>
            </button>
            {#if prompt.canElevate}<button class="option-row nested" role="checkbox" aria-checked={prompt.elevateAhead} data-bp-focus="game:dialog:elevate" onclick={() => prompt.elevateAhead = !prompt.elevateAhead}>
              <span class="check-box" class:on={prompt.elevateAhead}>{#if prompt.elevateAhead}<Check size="1.6rem" />{/if}</span><span><strong>{bp('bp.game.elevateAhead')}</strong><small>{bp('bp.game.elevateAheadHint')}</small></span>
            </button>{/if}
            {#if prompt.elevationCheckFailed}<p class="muted">{bp('bp.game.elevationFailed')}</p>{/if}
            {#if prompt.dialogError}<div class="dialog-error" role="alert">{prompt.dialogError}</div>{/if}
            {/if}
            {@const reason = prompt.startReason ? bp(prompt.startReason) : ''}
            {#if reason}<p id={reasonId} class="dialog-error" role="status">{reason}</p>{/if}
            <div class="dialog-actions">
              <button class="large-button secondary" data-bp-focus="game:dialog:cancel" data-bp-default onclick={() => void page.closeDialog()}>{bp('bp.game.cancel')}</button>
              <button class="large-button primary" data-bp-focus="game:dialog:start" {...bpAction(prompt.startingDownload, prompt.startDownload, reason, reasonId)}>
                {prompt.startingDownload ? bp('bp.game.downloadStarting') : bp('bp.game.downloadStart')}
              </button>
            </div>
          {/if}
        {:else if page.dialog === 'screenshot'}
          {@const shot = page.displayShots.length ? page.displayShots[page.screenshotIndex % page.displayShots.length] : undefined}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.screenshots')}</span><h2 id="bp-game-dialog-title">{page.title}</h2></div><button class="icon-button" aria-label={bp('bp.game.screenshotClose')} data-bp-focus="game:dialog:screenshot-close" data-bp-default onclick={() => void page.closeDialog()}><X size="2rem" /></button></header>
          {#if shot}
            <div class="screenshot-viewer">
              <button class="large-button secondary screenshot-nav" aria-label={bp('bp.game.screenshotPrevious')} data-bp-focus="game:dialog:screenshot-previous" onclick={() => page.screenshotIndex = (page.screenshotIndex + page.displayShots.length - 1) % page.displayShots.length}><ChevronLeft size="2.5rem" /></button>
              <figure><img src={shot.url || shot.path} alt="" /><figcaption>{bp('bp.game.screenshotCounter', { current: page.screenshotIndex + 1, total: page.displayShots.length })}</figcaption></figure>
              <button class="large-button secondary screenshot-nav" aria-label={bp('bp.game.screenshotNext')} data-bp-focus="game:dialog:screenshot-next" onclick={() => page.screenshotIndex = (page.screenshotIndex + 1) % page.displayShots.length}><ChevronRight size="2.5rem" /></button>
            </div>
            <p class="viewer-hint">{bp('bp.game.screenshotNavigationHint')}</p>
          {/if}
        {:else if page.dialog === 'description'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.description')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.descriptionDialogTitle')}</h2></div></header>
          <div class="description-reader" bind:this={page.descriptionReader} role="region" aria-label={bp('bp.game.description')} aria-describedby="bp-game-description-text">
            <p id="bp-game-description-text">{page.summary}</p>
          </div>
          <div class="description-actions">
            <button class="large-button secondary" data-bp-focus="game:dialog:description-up" aria-label={bp('bp.game.descriptionScrollUp')} onclick={() => page.scrollDescription('up')}><ArrowUp size="1.8rem" />{bp('bp.game.descriptionScrollUp')}</button>
            <button class="large-button secondary" data-bp-focus="game:dialog:description-down" aria-label={bp('bp.game.descriptionScrollDown')} onclick={() => page.scrollDescription('down')}><ArrowDown size="1.8rem" />{bp('bp.game.descriptionScrollDown')}</button>
            <button class="large-button primary" data-bp-focus="game:dialog:description-close" data-bp-default onclick={() => void page.closeDialog()}><X size="1.8rem" />{bp('bp.game.descriptionClose')}</button>
          </div>
        {:else if page.dialog === 'status' && page.localGame}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.status')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.statusTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:status-close" data-bp-default onclick={() => void page.closeDialog()}><X size="2rem" /></button></header>
          <div class="status-options">
            <button class="status-option" aria-pressed={!page.localGame.status} data-bp-focus="game:dialog:status:none" {...bpAction(page.changingStatus, () => page.updateStatus(''))}>{bp('bp.game.statusNone')}</button>
            {#each GAME_STATUSES as value (value)}<button class="status-option" aria-pressed={page.localGame.status === value} data-bp-focus={`game:dialog:status:${value}`} {...bpAction(page.changingStatus, () => page.updateStatus(value))}>{bp(`bp.game.status${value[0].toUpperCase()}${value.slice(1)}` as CatalogMessage)}</button>{/each}
          </div>
          {#if page.dialogError}<div class="dialog-error" role="alert">{page.dialogError}</div>{/if}
        {:else if page.dialog === 'stop'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.stop')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.stopTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:stop-close" data-bp-default onclick={() => void page.closeDialog()}><X size="2rem" /></button></header>
          <p class="dialog-copy">{bp('bp.game.stopWarning')}</p>
          {#if page.dialogError}<div class="dialog-error" role="alert">{page.dialogError}</div>{/if}
          <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:stop-cancel" onclick={() => void page.closeDialog()}>{bp('bp.game.cancel')}</button><button class="large-button danger" data-bp-focus="game:dialog:stop-confirm" {...bpAction(page.stopping, () => void page.stop())}>{bp('bp.game.confirmStop')}</button></div>
        {:else if page.dialog === 'cancel-download'}
          <header class="dialog-head"><div><span class="section-kicker">{bp('bp.game.downloads')}</span><h2 id="bp-game-dialog-title">{bp('bp.game.cancelDownloadTitle')}</h2></div><button class="icon-button" aria-label={bp('bp.game.cancel')} data-bp-focus="game:dialog:cancel-download-close" data-bp-default onclick={() => void page.closeDialog()}><X size="2rem" /></button></header>
          <p class="dialog-copy">{bp('bp.game.cancelDownloadText')}</p>
          {#if page.dialogError}<div class="dialog-error" role="alert">{page.dialogError}</div>{/if}
          <div class="dialog-actions"><button class="large-button secondary" data-bp-focus="game:dialog:cancel-download-keep" onclick={() => void page.closeDialog()}>{bp('bp.game.cancel')}</button><button class="large-button danger" data-bp-focus="game:dialog:cancel-download-confirm" {...bpAction(page.cancelingDownload, () => void page.confirmCancelDownload())}>{bp('bp.game.confirmCancelDownload')}</button></div>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .bp-game { position: relative; min-height: 100%; color: var(--text); }
  .game-content { max-width: 160rem; margin: 0 auto; padding: 2rem clamp(2rem, 4vw, 6rem) 5rem; }
  .page-head { display: flex; align-items: center; gap: 2rem; margin-bottom: 2rem; }
  .head-tabs { display: flex; align-items: center; gap: .8rem; }
  .large-button { min-height: 5.6rem; display: inline-flex; align-items: center; justify-content: center; gap: .9rem; padding: 0 1.8rem; border: 1px solid transparent; border-radius: var(--radius-control); background: var(--surface-2); color: var(--text); font-size: 1.55rem; font-weight: 700; line-height: 1.2; text-align: center; cursor: pointer; transition: transform 120ms ease, border-color 120ms ease, background 120ms ease; }
  .large-button:hover:not([aria-disabled='true']), .tab:hover, .status-option:hover { border-color: color-mix(in srgb, var(--text) 35%, transparent); }
  .large-button.primary { background: var(--accent); color: var(--accent-on, white); }
  .large-button.secondary { border-color: var(--border); background: color-mix(in srgb, var(--surface-2) 86%, transparent); }
  .large-button.danger { background: color-mix(in srgb, var(--danger) 76%, black); color: white; }
  .large-button[aria-disabled='true']:not(:focus) { opacity: .5; cursor: default; }
  .large-button[aria-busy='true'] { cursor: progress; }
  :global([data-bp-focus]:focus-visible) { outline: 3px solid var(--accent-ring); outline-offset: 4px; }
  .back-button { min-height: 4.8rem; padding: 0 1.4rem; font-size: 1.35rem; }
  .tab { min-height: 4.8rem; display: inline-flex; align-items: center; gap: .8rem; padding: 0 1.5rem; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--surface); color: var(--text-2); font-size: 1.45rem; font-weight: 700; cursor: pointer; }
  .tab.selected { border-color: var(--accent-bright); background: color-mix(in srgb, var(--accent) 18%, var(--surface)); color: var(--text); }
  .tab span { min-width: 2.3rem; padding: .2rem .5rem; border-radius: 999px; background: var(--surface-3); color: var(--text-3); font-size: 1.2rem; text-align: center; }
  .hero { position: relative; isolation: isolate; display: grid; grid-template-columns: minmax(18rem, 26rem) minmax(0, 1fr); gap: clamp(2.4rem, 4vw, 6rem); align-items: center; min-height: 46rem; padding: clamp(2.4rem, 4vw, 5rem); overflow: hidden; border: 1px solid var(--border); border-radius: 2rem; background-color: var(--surface); background-size: cover; background-position: center; }
  .hero-cover { width: 100%; max-width: 24rem; overflow: hidden; border-radius: 1.4rem; box-shadow: 0 2rem 5rem rgba(0,0,0,.38); }
  .hero-info { display: flex; min-width: 0; flex-direction: column; align-items: flex-start; gap: 1.4rem; }
  .eyebrow, .section-kicker { color: var(--accent-text); font-size: 1.25rem; font-weight: 800; letter-spacing: .15em; text-transform: uppercase; }
  h1 { max-width: 88rem; margin: 0; font-size: clamp(3.4rem, 5vw, 7rem); line-height: 1.02; letter-spacing: -.04em; text-wrap: balance; }
  .meta-line { margin: 0; color: var(--text-2); font-size: 1.65rem; }
  .launch-note { margin: 1rem 0 0; color: var(--text-2); font-size: 1.5rem; }
  .genre-list, .badges { display: flex; flex-wrap: wrap; gap: .8rem; }
  .genre-list span, .badge { min-height: 3.2rem; display: inline-flex; align-items: center; gap: .7rem; padding: 0 1rem; border: 1px solid var(--border); border-radius: 999px; background: color-mix(in srgb, var(--surface) 75%, transparent); color: var(--text-2); font-size: 1.25rem; font-weight: 650; }
  .badge.installed { border-color: color-mix(in srgb, var(--success) 45%, var(--border)); color: var(--success); }
  .badge.running { border-color: color-mix(in srgb, var(--accent) 50%, var(--border)); color: var(--accent-text); }
  .badge.status { color: var(--text); }
  .dot { width: .8rem; height: .8rem; border-radius: 50%; background: currentColor; }
  .hero-actions { display: flex; flex-wrap: wrap; gap: 1rem; margin-top: 1rem; }
  .page-error, .dialog-error { padding: 1.2rem 1.5rem; border: 1px solid color-mix(in srgb, var(--danger) 45%, var(--border)); border-radius: 1rem; background: color-mix(in srgb, var(--danger) 10%, var(--surface)); color: var(--danger); font-size: 1.45rem; line-height: 1.4; }
  .page-error { margin-top: 1.5rem; }
  .state-card, .description-card, .screenshots-card, .release-section { margin-top: 2rem; padding: 2.2rem; border: 1px solid var(--border); border-radius: 1.6rem; background: var(--surface); }
  .state-heading, .section-title { display: flex; align-items: center; justify-content: space-between; gap: 2rem; }
  .state-heading h2, .section-title h2, .description-card h2, .screenshots-card h2 { margin: .5rem 0 0; font-size: 2.2rem; line-height: 1.2; }
  .state-label { color: var(--text-2); font-size: 1.45rem; text-align: right; }
  .progress-unknown { margin-top: 2rem; }
  .progress-track { height: 1rem; margin-top: 2rem; overflow: hidden; border-radius: 999px; background: var(--surface-3); }
  .progress-track span { display: block; height: 100%; border-radius: inherit; background: var(--accent-bright); transition: width 200ms ease; }
  .progress-foot { display: flex; justify-content: space-between; gap: 2rem; margin-top: .8rem; color: var(--text-3); font-size: 1.3rem; font-variant-numeric: tabular-nums; }
  .state-actions { display: flex; flex-wrap: wrap; gap: 1rem; margin-top: 1.5rem; }
  .install-card { border-color: color-mix(in srgb, var(--accent) 35%, var(--border)); }
  .install-error { color: var(--danger); font-size: 1.4rem; }
  .detail-layout { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(28rem, .85fr); gap: 2rem; margin-top: 2rem; }
  .description-card, .screenshots-card { min-width: 0; margin: 0; }
  .summary { margin: 1.4rem 0 0; color: var(--text-2); font-size: 1.55rem; line-height: 1.65; white-space: pre-line; }
  .summary-preview { display: -webkit-box; overflow: hidden; -webkit-box-orient: vertical; -webkit-line-clamp: 5; line-clamp: 5; }
  .description-open { margin-top: 1.5rem; }
  .detail-extras { display: grid; gap: 2rem; margin-top: 2rem; }
  .requirement-columns { display: grid; grid-template-columns: repeat(auto-fit, minmax(28rem, 1fr)); gap: 2rem; margin-top: 1.4rem; }
  .requirement-columns h3 { margin: 0 0 .8rem; color: var(--text-3); font-size: 1.4rem; font-weight: 600; }
  .requirement-list { display: flex; flex-direction: column; margin: 0; }
  .requirement-list div { display: flex; gap: 1.4rem; padding: .8rem 0; border-top: 1px solid var(--border); font-size: 1.4rem; line-height: 1.5; }
  .requirement-list dt { flex: 0 0 14rem; color: var(--text-3); }
  .requirement-list dd { flex: 1; min-width: 0; margin: 0; color: var(--text-2); overflow-wrap: anywhere; }
  .dlc-list { display: flex; flex-direction: column; gap: .6rem; margin: 1.4rem 0 0; padding: 0; list-style: none; color: var(--text-2); font-size: 1.45rem; }
  .muted { color: var(--text-3); font-size: 1.45rem; line-height: 1.5; }
  .screenshots { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; margin-top: 1.4rem; }
  .shot { display: block; overflow: hidden; width: 100%; padding: 0; aspect-ratio: 16 / 9; border: 0; border-radius: 1rem; background: var(--surface-3); cursor: pointer; }
  .bp-dialog.screenshot-dialog { width: min(148rem, 100%); height: min(92vh, 100rem); max-height: 92vh; overflow: hidden; }
  .screenshot-viewer { display: grid; min-height: 0; flex: 1; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 1.5rem; }
  .screenshot-viewer figure { display: flex; min-width: 0; height: 100%; flex-direction: column; align-items: center; justify-content: center; gap: 1rem; margin: 0; }
  .screenshot-viewer img { display: block; max-width: 100%; max-height: 72vh; object-fit: contain; }
  .screenshot-viewer figcaption, .viewer-hint { color: var(--text-3); font-size: 1.3rem; }
  .viewer-hint { margin: 0; text-align: center; }
  .screenshot-nav { width: 5.8rem; min-height: 5.8rem; padding: 0; }
  .description-dialog { width: min(88rem, 100%); }
  .description-reader { min-height: 20rem; max-height: min(58vh, 66rem); overflow: auto; padding: 2rem; border: 1px solid var(--border); border-radius: 1.2rem; background: var(--surface); color: var(--text-2); font-size: 1.65rem; line-height: 1.7; }
  .description-reader p { margin: 0; white-space: pre-line; }
  .description-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: .8rem; }
  @media (prefers-reduced-motion: reduce) { .description-reader { scroll-behavior: auto; } }
  .section-title { margin-bottom: 1.5rem; }
  .loading-inline { color: var(--text-3); font-size: 1.4rem; }
  .release-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1.2rem; }
  .release-card { min-width: 0; display: flex; flex-direction: column; align-items: flex-start; gap: .9rem; padding: 1.6rem; border: 1px solid var(--border); border-radius: 1.4rem; background: var(--surface-2); color: var(--text); text-align: left; cursor: pointer; transition: transform 120ms ease, border-color 120ms ease; }
  .release-card:hover:not([aria-disabled='true']) { border-color: var(--accent-bright); }
  .release-card.unavailable { border-style: dashed; cursor: default; }
  .release-heading { display: flex; width: 100%; align-items: center; justify-content: space-between; gap: 1rem; }
  .release-heading strong { min-width: 0; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; font-size: 1.75rem; }
  .release-group { grid-column: 1 / -1; margin: 1rem 0 0; color: var(--text-3); font-size: 1.3rem; font-weight: 700; }
  .console-chip { padding: .35rem .65rem; border-radius: 999px; background: var(--surface-3); color: var(--text-2); font-size: 1.1rem; font-weight: 800; }
  .new-badge { padding: .35rem .65rem; border-radius: 999px; background: color-mix(in srgb, var(--accent) 20%, var(--surface)); color: var(--accent-text); font-size: 1.1rem; font-weight: 800; }
  .release-name { display: -webkit-box; overflow: hidden; color: var(--text-2); font-size: 1.35rem; line-height: 1.4; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; }
  .release-edition { color: var(--text-3); font-size: 1.25rem; }
  .release-info { display: flex; flex-wrap: wrap; gap: .7rem 1.2rem; color: var(--text-3); font-size: 1.2rem; }
  .release-source { max-width: 100%; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; color: var(--text-3); font-size: 1.2rem; }
  .release-cta { display: flex; width: 100%; align-items: center; justify-content: space-between; margin-top: .3rem; padding-top: 1rem; border-top: 1px solid var(--border); color: var(--accent-text); font-size: 1.45rem; font-weight: 750; }
  .release-unavailable { color: var(--danger); font-size: 1.3rem; }
  .notice { display: flex; align-items: center; justify-content: space-between; gap: 1rem; padding: 1.4rem; border-radius: 1rem; background: var(--surface-2); color: var(--text-2); font-size: 1.4rem; }
  .notice.error { color: var(--danger); }
  .bp-empty { display: flex; min-height: 30rem; flex-direction: column; align-items: center; justify-content: center; gap: 1.5rem; padding: 3rem; border: 1px dashed var(--border); border-radius: 1.5rem; text-align: center; }
  .bp-empty h1, .bp-empty h2 { margin: 0; font-size: 2.5rem; }
  .bp-empty.small { min-height: 14rem; }
  .loading-state { display: flex; min-height: 28rem; flex-direction: column; align-items: center; justify-content: center; gap: 1.5rem; color: var(--text-2); font-size: 1.6rem; }
  .loading-state.compact { min-height: 14rem; flex-direction: row; justify-content: flex-start; }
  .dialog-backdrop { position: fixed; z-index: var(--z-bp-dialog); inset: 0; display: grid; place-items: center; padding: 2rem; background: rgba(0,0,0,.76); }
  .bp-dialog { display: flex; width: min(88rem, 100%); max-height: min(90vh, 100rem); flex-direction: column; gap: 1.5rem; overflow: auto; padding: 2.4rem; border: 1px solid var(--border); border-radius: 1.8rem; background: var(--surface-2); box-shadow: 0 3rem 8rem rgba(0,0,0,.5); }
  .dialog-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 2rem; }
  .dialog-head h2 { margin: .5rem 0 0; font-size: 2.5rem; }
  .icon-button { width: 4.8rem; height: 4.8rem; display: grid; flex: 0 0 auto; place-items: center; border: 1px solid var(--border); border-radius: 1rem; background: var(--surface-2); color: var(--text); cursor: pointer; }
  .torrent-summary { display: flex; align-items: center; justify-content: space-between; gap: 2rem; font-size: 1.45rem; }
  .torrent-summary strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .torrent-summary span { flex: 0 0 auto; color: var(--text-3); }
  .destination-card { display: flex; align-items: center; justify-content: space-between; gap: 1.4rem; padding: 1.3rem; border: 1px solid var(--border); border-radius: 1.1rem; background: var(--surface); }
  .destination-card > div { display: flex; min-width: 0; flex-direction: column; gap: .4rem; }
  .field-label { color: var(--text-3); font-size: 1.25rem; font-weight: 700; }
  .path { overflow: hidden; color: var(--text-2); font-size: 1.25rem; text-overflow: ellipsis; white-space: nowrap; }
  .destination-actions { display: flex; flex-wrap: wrap; gap: .7rem; }
  .destination-card .large-button { min-height: 4.5rem; flex: 0 0 auto; padding-inline: 1.2rem; font-size: 1.25rem; }
  .file-heading { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
  .text-button { min-height: 3.8rem; padding: 0 .8rem; background: none; color: var(--accent-text); font-size: 1.3rem; font-weight: 700; cursor: pointer; }
  .file-list { display: flex; max-height: 25rem; flex-direction: column; gap: .5rem; overflow: auto; padding: .5rem; border: 1px solid var(--border); border-radius: 1.1rem; background: var(--surface); }
  .file-row { display: flex; min-height: 4.8rem; align-items: center; gap: 1rem; padding: .5rem .8rem; border: 1px solid transparent; border-radius: .8rem; background: transparent; color: var(--text); text-align: left; cursor: pointer; }
  .file-row:hover { background: var(--surface-2); }
  .check-box { width: 2.4rem; height: 2.4rem; display: grid; flex: 0 0 auto; place-items: center; border: 1px solid var(--border); border-radius: .5rem; color: var(--accent-on, white); }
  .check-box.on { border-color: var(--accent-bright); background: var(--accent); color: var(--accent-on); }
  .file-path { min-width: 0; flex: 1; overflow: hidden; font-size: 1.25rem; text-overflow: ellipsis; white-space: nowrap; }
  .file-size { flex: 0 0 auto; color: var(--text-3); font-size: 1.2rem; font-variant-numeric: tabular-nums; }
  .selected-summary { color: var(--text-3); font-size: 1.25rem; text-align: right; }
  .option-row { display: flex; align-items: center; gap: 1rem; padding: 1rem; border: 1px solid transparent; border-radius: 1rem; background: var(--surface); color: var(--text); text-align: left; cursor: pointer; }
  .option-row.nested { margin-left: 3.4rem; }
  .option-row > span:last-child { display: flex; flex-direction: column; gap: .35rem; }
  .option-row strong { font-size: 1.35rem; }
  .option-row small { color: var(--text-3); font-size: 1.15rem; line-height: 1.4; }
  .dialog-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 1rem; margin-top: .5rem; }
  .dialog-copy { margin: 0; color: var(--text-2); font-size: 1.6rem; line-height: 1.5; }
  .status-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .8rem; }
  .status-option { min-height: 5.4rem; padding: 1rem 1.3rem; border: 1px solid var(--border); border-radius: 1rem; background: var(--surface); color: var(--text); font-size: 1.5rem; font-weight: 650; cursor: pointer; }
  .status-option[aria-pressed="true"] { border-color: var(--accent-bright); background: color-mix(in srgb, var(--accent) 16%, var(--surface)); }
  @media (max-width: 900px) { .hero { grid-template-columns: 18rem minmax(0, 1fr); min-height: 38rem; } .release-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .detail-layout { grid-template-columns: 1fr; } }
  @media (max-width: 640px) { .game-content { padding-inline: 1.3rem; } .page-head { align-items: stretch; flex-direction: column; } .hero { grid-template-columns: minmax(0, 1fr); justify-items: center; padding: 2rem; text-align: center; } .hero-cover { max-width: 18rem; } .hero-info { align-items: center; } .hero-actions { justify-content: center; } .release-grid { grid-template-columns: 1fr; } .state-heading, .destination-card { align-items: flex-start; flex-direction: column; } .state-label { text-align: left; } .dialog-backdrop { padding: .8rem; } .bp-dialog { max-height: 96vh; padding: 1.5rem; } .screenshot-dialog { width: 100%; height: 96vh; max-height: 96vh; } .screenshot-viewer { grid-template-columns: auto minmax(0, 1fr) auto; gap: .5rem; } .screenshot-nav { width: 4.2rem; min-height: 4.2rem; } .screenshot-viewer img { max-height: 72vh; } .description-reader { min-height: 16rem; max-height: 60vh; padding: 1.5rem; } .description-actions .large-button { min-width: 0; flex: 1; padding-inline: .8rem; font-size: 1.3rem; } .dialog-actions .large-button { flex: 1; } }
</style>
