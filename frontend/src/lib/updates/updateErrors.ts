import { errorCode, msg, type MessageKey } from '../i18n';
import { errorCodes, errorDetail } from '../i18n/errors';
import { REASONS as INSTALL_REASONS } from '../install/installErrors';

const REASONS: Record<string, MessageKey> = {
  'updates.not_tracked': 'errUpdates.updatesNotTracked',
  'updates.no_install_dir': 'errUpdates.updatesNoInstallDir',
  'updates.no_plan': 'errUpdates.updatesNoPlan',
  'updates.game_running': 'errUpdates.updatesGameRunning',
  'updates.game_moving': 'ui.gameMovingBeforeUpdate',
  'updates.move_pending': 'errUpdates.movePending',
  'updates.busy': 'errUpdates.updatesBusy',
  'updates.no_rollback': 'errUpdates.updatesNoRollback',
  'updates.no_identity': 'errUpdates.updatesNoIdentity',
  'updates.no_downloads': 'errUpdates.updatesNoDownloads',
  'updates.no_installer': 'errUpdates.updatesNoInstaller',
  'updates.no_library': 'errUpdates.updatesNoLibrary',
  'updates.update_failed': 'errUpdates.updatesUpdateFailed',
  'updates.download_failed': 'errUpdates.updatesDownloadFailed',
  'updates.install_failed': 'errUpdates.updatesInstallFailed',
  'updates.staging_empty': 'errUpdates.updatesStagingEmpty',
  'updates.no_launch_target': 'errUpdates.updatesNoLaunchTarget',
  'updates.put_back_failed': 'errUpdates.updatesPutBackFailed',
  'updates.manifest_unsaved': 'errUpdates.updatesManifestUnsaved',
  'updates.verify_failed': 'errUpdates.updatesVerifyFailed',
  'updates.interrupted': 'errUpdates.updatesInterrupted',
  'updates.patch_step': 'errUpdates.updatesPatchStep',
  'updates.patch_interrupted': 'errUpdates.updatesPatchInterrupted',
  'updates.registration_pending': 'errUpdates.updatesRegistrationPending',
  'updates.swap_failed': 'errUpdates.updatesSwapFailed',
  'updates.carry_over_failed': 'errUpdates.updatesCarryOverFailed',
  'updates.carry_over_limit': 'errUpdates.updatesCarryOverLimit',
  'updates.prefetch_unavailable': 'errUpdates.updatesPrefetchUnavailable',
  'updates.no_free_space_for_backup': 'errUpdates.updatesNoFreeSpaceForBackup',
  'updates.download_stalled': 'errUpdates.updatesDownloadStalled',
  'updates.no_target': 'errUpdates.updatesNoTarget',
  'updates.repair_unavailable': 'errUpdates.updatesRepairUnavailable',
  'updates.state_unsaved': 'errUpdates.updatesStateUnsaved',
  'updates.verify_state_unsaved': 'errUpdates.updatesVerifyStateUnsaved',
  'updates.download_deleting': 'errUpdates.updatesDownloadDeleting',
  'updates.download_in_use': 'errUpdates.updatesDownloadInUse',
  'library.state_unreadable': 'library.state_unreadable',
};

// An update or a repair adds its download through the download service, whose refusal comes back
// unwrapped (internal/download/tasks.go): it is said with the download table's words.
function reasonOf(code: string): MessageKey | undefined {
  return REASONS[code] ?? (code.startsWith('download.') ? INSTALL_REASONS[code] : undefined);
}

export function updateErrorText(raw: unknown, fallback: string = msg('errUpdates.fallback')): string {
  const code = errorCode(raw);
  const key = reasonOf(code);
  if (!key) return fallback;

  // Go joins a failed restore before the original failure and a failed save
  // after it. Show only known reasons, never filesystem or tracker details.
  const step = code === 'updates.patch_step';
  const versions = step ? errorDetail(raw) : '';
  const label = /^[\p{L}\p{N}._+ -]{1,64} → [\p{L}\p{N}._+ -]{1,64}$/u.test(versions)
    ? msg(key) + ' ' + versions
    : msg(key);
  const reasons = new Set([label]);
  const nested = errorCodes(raw).slice(1);
  const restore = code === 'updates.put_back_failed' || (step && nested[0] === 'updates.put_back_failed');
  for (const [index, detail] of nested.entries()) {
    if (!restore && !(step && index === 0) && detail !== 'updates.verify_state_unsaved' && detail !== 'updates.state_unsaved') continue;
    const cause = reasonOf(detail);
    if (cause) reasons.add(msg(cause));
  }
  return [...reasons].join(' · ');
}
