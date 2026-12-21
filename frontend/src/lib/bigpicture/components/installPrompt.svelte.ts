import { confirmExecutable, inspectDownload, isControlled, isExternal, retryInstall, retryInstallInteractive, startInstall, type InstallMode, type PlanInfo } from '../../services/install';
import { addGame, selectExecutable } from '../../services/library';
import { openGameFolder, selectFolder } from '../../services/settings';
import { downloadsById } from '../../stores/downloads';
import { installations, installationsByDownload, upsertInstallation } from '../../stores/install';
import { settings } from '../../stores/settings';
import { t } from '../../i18n';
import { transferJourneyStage } from '../transfers';
import { actionKey, type TransferHost } from './transferHost';
import { fromStore } from 'svelte/store';

/** Install planning, executable selection and the lifetime of an inspection. */
export function createInstallPrompt(host: TransferHost) {
  const downloadsByIdView = fromStore(downloadsById);
  const installationsView = fromStore(installations);
  const installationsByDownloadView = fromStore(installationsByDownload);
  const settingsView = fromStore(settings);
  const tView = fromStore(t);

  let installDownloadId = $state('');
  let installId = $state('');
  let installRequest = 0;
  let planInfo = $state<PlanInfo | null>(null);
  let installDestination = $state('');
  let installMode = $state<InstallMode | ''>('');
  let chosenExecutable = $state('');
  let cleanupResolved = $state(false);
  const selectedInstallation = $derived(installId ? installationsView.current.find((item) => item.id === installId) : undefined);
  const selectedDownload = $derived(installDownloadId ? downloadsByIdView.current.get(installDownloadId) : undefined);
  const selectedStage = $derived(
    transferJourneyStage(selectedDownload?.status, selectedInstallation?.status, selectedInstallation?.gameId),
  );
  const installPlan = $derived(planInfo?.plan);
  const controlledPlan = $derived(installPlan ? isControlled(installPlan.type) : false);
  const externalPlan = $derived(installPlan ? isExternal(installPlan.type) : false);
  const portablePlan = $derived(installPlan?.type === 'portable');
  const silentPlan = $derived(installPlan?.silent ?? false);
  const notEnoughSpace = $derived(
    !!planInfo && planInfo.requiredBytes > 0 && planInfo.freeBytes > 0 && planInfo.freeBytes < planInfo.requiredBytes,
  );
  const startReason = $derived(
    notEnoughSpace ? tView.current('bp.transfers.notEnoughSpace')
    : (controlledPlan || silentPlan) && !installDestination.trim() ? tView.current('modals.installChooseFolder')
    : '',
  );
  const seedingNow = $derived(!!selectedInstallation && (downloadsByIdView.current.get(selectedInstallation.downloadId)?.seeding ?? false));
  const askCleanup = $derived(settingsView.current?.installCleanupPolicy === 'ask');
  const externalWait = $derived(
    !!selectedInstallation && isExternal(selectedInstallation.type) && !selectedInstallation.silent &&
      ['pending', 'preparing', 'installing'].includes(selectedInstallation.status),
  );
  const candidatePaths = $derived.by(() => {
    const paths = (selectedInstallation?.candidates ?? []).map((candidate) => candidate.path);
    if (chosenExecutable && !paths.includes(chosenExecutable)) paths.push(chosenExecutable);
    return paths;
  });

  function isCurrentInstallView(downloadId: string, request = installRequest) {
    return host.active() && host.dialog === 'install' && installDownloadId === downloadId && request === installRequest;
  }
  async function pickInstallFolder() {
    if (!installDownloadId) return;
    const downloadId = installDownloadId;
    const request = installRequest;
    const key = actionKey('install', downloadId, 'folder');
    await host.perform(key, async () => {
      const path = await selectFolder(tView.current('modals.installChooseFolder'));
      if (path && isCurrentInstallView(downloadId, request)) installDestination = path;
    });
  }

  async function editInstallFolder() {
    const downloadId = installDownloadId;
    const request = installRequest;
    const value = await host.requestText({
      title: tView.current('bp.transfers.installDestination'),
      initialValue: installDestination,
      maxLength: 2048,
    });
    if (value !== null && isCurrentInstallView(downloadId, request)) installDestination = value.trim();
  }

  // `dismissed`: an attempt the player has just dismissed. Go removes it with an event that may come
  // after its answer, and the dialog must not take it up again meanwhile and lose it then.
  async function inspectForInstall(downloadId: string, dismissed = '') {
    const key = actionKey('install', downloadId, 'inspect');
    const request = ++installRequest;
    const currentRequest = () => host.active() && host.dialog === 'install' && installDownloadId === downloadId && request === installRequest;
    planInfo = null;
    installId = '';
    const existing = installationsByDownloadView.current.get(downloadId);
    if (existing && existing.id !== dismissed) {
      installId = existing.id;
      chosenExecutable = existing.executable || existing.candidates?.[0]?.path || '';
      if (currentRequest()) await host.focusDialog();
      return;
    }
    const queued = downloadsByIdView.current.get(downloadId);
    if (queued?.origin?.platform) {
      const platform = queued.origin.platform;
      await host.perform(key, async () => {
        const item = await startInstall(downloadId, {
          platform,
          title: queued.origin.title || queued.name,
          cover: queued.origin.cover ?? '',
        });
        upsertInstallation(item);
        if (currentRequest()) installId = item.id;
      });
      if (currentRequest()) await host.focusDialog();
      return;
    }
    await host.perform(key, async () => {
      let info: PlanInfo;
      try {
        info = await inspectDownload(downloadId);
      } catch (error) {
        if (!currentRequest()) return;
        throw error;
      }
      if (!currentRequest()) return;
      planInfo = info;
      installDestination = info.plan.destination;
      installMode = info.mode === 'move' && !info.seeding ? 'move' : 'copy';
      chosenExecutable = '';
      cleanupResolved = false;
    });
    if (currentRequest()) await host.focusDialog();
  }

  async function openInstall(downloadId: string) {
    host.clearActionPrefix('install:');
    installRequest++;
    installDownloadId = downloadId;
    installId = '';
    planInfo = null;
    chosenExecutable = '';
    cleanupResolved = false;
    await host.showDialog('install');
    await inspectForInstall(downloadId);
    if (host.dialog === 'install' && host.active()) await host.focusDialog();
  }

  async function startInstallFromPlan() {
    if (!planInfo || !installPlan || !installDownloadId || startReason) return;
    const current = planInfo;
    const plan = current.plan;
    const request = installRequest;
    const key = actionKey('install', current.downloadId, 'start');
    await host.perform(key, async () => {
      const item = await startInstall(current.downloadId, {
        destination: controlledPlan || silentPlan ? installDestination : '',
        mode: portablePlan ? (current.seeding ? 'copy' : installMode) : '',
        type: plan.type,
        installerPath: plan.installerPath,
      });
      upsertInstallation(item);
      if (isCurrentInstallView(current.downloadId, request)) {
        installId = item.id;
        planInfo = null;
      }
    });
  }

  async function openInstallSource() {
    if (!installPlan?.sourcePath) return;
    const key = actionKey('install', installDownloadId, 'open-source');
    await host.perform(key, () => openGameFolder(installPlan!.sourcePath, installPlan!.installerPath || ''));
  }

  // A plan of a type Typhon does not know offers the desktop's choices: an installer to run or the
  // game's executable to add, each picked in the system dialog or typed on the on-screen keyboard,
  // which is the way a gamepad reaches them.
  function typedPath(title: string, folder: string) {
    return async () => (await host.requestText({ title, initialValue: folder, maxLength: 4096 }))?.trim() || '';
  }

  async function chooseInstaller(typed = false) {
    if (!planInfo) return;
    const current = planInfo;
    const request = installRequest;
    const title = tView.current('modals.installChooseInstaller');
    const pick = typed ? typedPath(title, current.plan.sourcePath) : () => selectExecutable(title);
    const key = actionKey('install', current.downloadId, 'choose-installer');
    const started = await host.perform(key, async () => {
      const path = await pick();
      if (!path || !isCurrentInstallView(current.downloadId, request)) return;
      const item = await startInstall(current.downloadId, { type: 'exe_installer', installerPath: path });
      upsertInstallation(item);
      if (isCurrentInstallView(current.downloadId, request)) {
        installId = item.id;
        planInfo = null;
      }
    });
    if (started && installId && isCurrentInstallView(current.downloadId, request)) await host.focusDialog();
  }

  async function chooseGameExecutable(typed = false) {
    if (!planInfo) return;
    const current = planInfo;
    const request = installRequest;
    const isCurrent = () => host.active() && host.dialog === 'install' && request === installRequest && installDownloadId === current.downloadId;
    const title = tView.current('modals.installChooseGameExecutable');
    const pick = typed ? typedPath(title, current.plan.sourcePath) : () => selectExecutable(title);
    const key = actionKey('install', current.downloadId, 'add-game');
    await host.perform(key, async () => {
      const path = await pick();
      if (!path || !isCurrent()) return;
      const game = await addGame(path, current.name);
      if (isCurrent()) host.ongame(game.id);
    });
  }

  async function chooseManualExecutable() {
    const downloadId = installDownloadId;
    const request = installRequest;
    const key = actionKey('install', downloadId, 'choose-executable');
    await host.perform(key, async () => {
      const path = await selectExecutable(tView.current('modals.installChooseGameExecutable'));
      if (path && isCurrentInstallView(downloadId, request)) chosenExecutable = path;
    });
  }

  async function enterExecutablePath() {
    const downloadId = installDownloadId;
    const request = installRequest;
    const value = await host.requestText({
      title: tView.current('bp.transfers.enterExecutablePath'),
      initialValue: chosenExecutable,
      maxLength: 4096,
    });
    if (value !== null && isCurrentInstallView(downloadId, request) && value.trim()) {
      chosenExecutable = value.trim();
    }
  }

  async function confirmExecutableChoice() {
    if (!selectedInstallation || !chosenExecutable) return;
    const item = selectedInstallation;
    const key = actionKey('install', item.id, 'confirm-executable');
    await host.perform(key, () => confirmExecutable(item.id, chosenExecutable));
  }

  async function retryInstallation() {
    if (!selectedInstallation) return;
    const item = selectedInstallation;
    const key = actionKey('install', item.id, 'retry');
    await host.perform(key, () => retryInstall(item.id));
  }

  async function retryInstallationManually() {
    if (!selectedInstallation) return;
    const item = selectedInstallation;
    const key = actionKey('install', item.id, 'retry');
    await host.perform(key, () => retryInstallInteractive(item.id));
  }

  return {
    invalidate() { installRequest++; },
    get installDownloadId() { return installDownloadId; },
    get planInfo() { return planInfo; },
    get installDestination() { return installDestination; },
    get installMode() { return installMode; },
    set installMode(value) { installMode = value; },
    get chosenExecutable() { return chosenExecutable; },
    set chosenExecutable(value) { chosenExecutable = value; },
    get cleanupResolved() { return cleanupResolved; },
    set cleanupResolved(value) { cleanupResolved = value; },
    get selectedInstallation() { return selectedInstallation; },
    get selectedDownload() { return selectedDownload; },
    get selectedStage() { return selectedStage; },
    get installPlan() { return installPlan; },
    get controlledPlan() { return controlledPlan; },
    get externalPlan() { return externalPlan; },
    get portablePlan() { return portablePlan; },
    get silentPlan() { return silentPlan; },
    get startReason() { return startReason; },
    get notEnoughSpace() { return notEnoughSpace; },
    get seedingNow() { return seedingNow; },
    get askCleanup() { return askCleanup; },
    get externalWait() { return externalWait; },
    get candidatePaths() { return candidatePaths; },
    pickInstallFolder, editInstallFolder, inspectForInstall, openInstall,
    startInstallFromPlan, openInstallSource, chooseInstaller, chooseGameExecutable,
    chooseManualExecutable, enterExecutablePath, confirmExecutableChoice, retryInstallation,
    retryInstallationManually,
  };
}
