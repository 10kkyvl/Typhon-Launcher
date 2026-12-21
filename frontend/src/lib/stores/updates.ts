import { toUpdate, toVerifyState } from '../services/updatesWire';
import * as AppEvents from '../../../bindings/events';
import { derived, get, writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import {
  buildManifest,
  cancelUpdate as cancelRequest,
  cancelVerify,
  listUpdates,
  prepareUpdatePlan,
  repairGame,
  rollbackUpdate,
  startUpdate,
  verifyGame,
  type StepKind,
  type StrategyType,
  type Update,
  type UpdateState,
  type VerifyState,
} from '../services/updates';
import { errorCode, msg } from '../i18n';
import { sentence } from '../library/errors';
import { updateErrorText } from '../updates/updateErrors';
import { toast } from './toasts';

export const updates = writable<Update[]>([]);
export const verifications = writable<Record<string, VerifyState>>({});

export const updatesByGame = derived(updates, ($updates) => {
  const map = new Map<string, Update>();
  for (const u of $updates) map.set(u.gameId, u);
  return map;
});

export const updatesAvailable = derived(updates, ($updates) =>
  $updates.filter((u) => u.availability.available && u.state !== 'idle').length,
);

export function strategyLabels(strategy: StrategyType): string {
  const labels: Record<StrategyType, string> = {
    '': msg('state.updatesStrategyUnknown'),
    full_release: msg('state.updatesStrategyFullRelease'),
    torrent_reuse: msg('state.updatesStrategyTorrentReuse'),
    patch_chain: msg('state.updatesStrategyPatchChain'),
  };
  return labels[strategy];
}

export function stepLabels(step: StepKind): string {
  const labels: Record<StepKind, string> = {
    backup: msg('state.updatesStepBackup'),
    download: msg('common.loading'),
    recheck: msg('state.updatesStepRecheck'),
    apply_patch: msg('state.updatesStepApplyPatch'),
    extract: msg('state.updatesStepExtract'),
    install: msg('state.updatesStepInstall'),
    verify: msg('state.updatesStepVerify'),
    swap: msg('state.updatesStepSwap'),
    cleanup: msg('state.updatesStepCleanup'),
  };
  return labels[step];
}

export function updateStateLabels(state: UpdateState): string {
  const labels: Record<UpdateState, string> = {
    idle: msg('state.updatesStateIdle'),
    update_available: msg('state.updatesStateAvailable'),
    update_downloading: msg('state.updatesStateDownloading'),
    update_ready: msg('state.updatesStateReady'),
    updating: msg('state.updatesStateUpdating'),
    update_failed: msg('state.updatesStateFailed'),
    update_rollback: msg('state.updatesStateRollback'),
  };
  return labels[state];
}

function upsert(item: Update) {
  updates.update((list) => {
    const index = list.findIndex((u) => u.gameId === item.gameId);
    if (index < 0) return [...list, item];
    const next = [...list];
    next[index] = item;
    return next;
  });
}

/**
 * Games whose check or repair the player asked to stop. A stop ends with the run: on any event that
 * says the game's run no longer goes, the completed one or another (Go may fail to send the completed
 * one), or on a refusal.
 */
export const stopping = writable<Record<string, true>>({});

function settleStop(gameId: string) {
  stopping.update((map) => {
    if (!(gameId in map)) return map;
    const next = { ...map };
    delete next[gameId];
    return next;
  });
}

const MAX_VERIFY_ENTRIES = 50;

function upsertVerify(state: VerifyState) {
  if (!state.running && !state.repairing) settleStop(state.gameId);
  verifications.update((map) => {
    const next = { ...map, [state.gameId]: state };
    for (const key of Object.keys(next)) {
      if (Object.keys(next).length <= MAX_VERIFY_ENTRIES) break;
      if (key === state.gameId) continue;
      const entry = next[key];
      if (entry.running || entry.repairing) continue;
      delete next[key];
    }
    return next;
  });
}

export async function initUpdates(signal?: AbortSignal) {
  const { on, loadInto, dispose } = listenFirst(signal);
  if (inWails) {
    on(AppEvents.UpdateUpdated, (event) => upsert(toUpdate(event.data)));
    on(AppEvents.UpdateStarted, (event) => upsert(toUpdate(event.data)));
    on(AppEvents.UpdateAvailable, (event) => {
      const item = toUpdate(event.data);
      upsert(item);
      toast(
        msg(
          item.availability.kind === 'update' ? 'state.updatesUpdateAvailableTitled' : 'state.updatesReleaseAvailableTitled',
          { title: item.title },
        ),
      );
    });
    on(AppEvents.UpdateCompleted, (event) => {
      const item = toUpdate(event.data);
      upsert(item);
      toast(msg('state.updatesUpdatedToast', { title: item.title }), 'success');
    });
    on(AppEvents.UpdateFailed, (event) => {
      const item = toUpdate(event.data);
      upsert(item);
      toast(msg('state.updatesFailedToast', { title: item.title, error: updateErrorText(item.error) }), 'danger');
    });
    on(AppEvents.UpdateRollback, (event) => {
      const item = toUpdate(event.data);
      upsert(item);
      toast(msg('state.updatesRollbackToast', { title: item.title }));
    });

    for (const name of [AppEvents.VerifyStarted, AppEvents.VerifyUpdated, AppEvents.RepairStarted, AppEvents.RepairUpdated] as const) {
      on(name, (event) => upsertVerify(toVerifyState(event.data)));
    }
    on(AppEvents.VerifyCompleted, (event) => {
      const state = toVerifyState(event.data);
      upsertVerify(state);
      if (state.stopped) toast(msg('state.updatesVerifyStopped'));
    });
    // A stopped repair carries the verdict from before it, that verdict's error included: stopped is
    // read first.
    on(AppEvents.RepairCompleted, (event) => {
      const state = toVerifyState(event.data);
      upsertVerify(state);
      if (state.stopped) toast(msg('state.updatesRepairStopped'));
      else if (state.error) toast(msg('state.updatesRepairIncomplete', { error: updateErrorText(state.error) }), 'danger');
      else toast(msg('state.updatesRepairComplete'), 'success');
    });
  }
  await loadInto(listUpdates, updates.set);
  return dispose;
}

async function run(action: () => Promise<void>) {
  try {
    await action();
  } catch (err) {
    toast(sentence(updateErrorText(err)), 'danger');
  }
}

export function preparePlan(gameId: string) {
  return run(() => prepareUpdatePlan(gameId));
}

export function applyUpdate(gameId: string) {
  return run(() => startUpdate(gameId));
}

export function abortUpdate(gameId: string) {
  return run(() => cancelRequest(gameId));
}

export function restorePrevious(gameId: string) {
  return run(() => rollbackUpdate(gameId));
}

export function verify(gameId: string) {
  return run(() => verifyGame(gameId));
}

export function repair(gameId: string) {
  return run(() => repairGame(gameId));
}

/** A second press while the stop is pending asks nothing; the run's end is drawn by its event. */
export async function stopVerify(gameId: string): Promise<void> {
  if (gameId in get(stopping)) return;
  stopping.update((map) => ({ ...map, [gameId]: true }));
  try {
    await cancelVerify(gameId);
  } catch (err) {
    settleStop(gameId);
    // The run ended on its own between the frame and the press; its completed event draws the result.
    if (errorCode(err) === 'updates.not_tracked') return;
    toast(sentence(updateErrorText(err)), 'danger');
  }
}

export function createManifest(gameId: string) {
  return run(() => buildManifest(gameId));
}
