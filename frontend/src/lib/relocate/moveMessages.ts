import { errorCode, msg } from '../i18n';
import { errorCodes } from '../i18n/errors';
import type { MessageKey } from '../i18n';

export const REASONS: Record<string, MessageKey> = {
  'relocate.game_running': 'transfers.moveErrGameRunning',
  'relocate.rollback_available': 'transfers.moveErrRollbackAvailable',
  'relocate.updating': 'transfers.moveErrUpdating',
  'relocate.installing': 'transfers.moveErrInstalling',
  'relocate.downloading': 'transfers.moveErrDownloading',
  'relocate.already_running': 'transfers.moveErrAlreadyRunning',
  'relocate.same_location': 'transfers.moveErrSameLocation',
  'relocate.target_not_empty': 'transfers.moveErrTargetNotEmpty',
  'relocate.target_inside_source': 'transfers.moveErrTargetInsideSource',
  'relocate.source_inside_target': 'transfers.moveErrSourceInsideTarget',
  'relocate.target_is_drive_root': 'transfers.moveErrTargetIsDriveRoot',
  'relocate.invalid_path': 'transfers.moveErrInvalidPath',
  'relocate.no_target': 'transfers.moveErrNoTarget',
  'relocate.no_source': 'transfers.moveErrNoSource',
  'relocate.free_space_unknown': 'transfers.moveErrFreeSpaceUnknown',
  'relocate.not_enough_space': 'transfers.moveErrNotEnoughSpace',
  'relocate.verify_failed': 'transfers.moveErrVerifyFailed',
  'relocate.no_install_dir': 'transfers.moveErrNoInstallDir',
  'relocate.job_not_found': 'transfers.moveErrJobNotFound',
  'relocate.game_not_found': 'transfers.moveErrGameNotFound',
  'relocate.ambiguous_recovery': 'transfers.moveErrAmbiguousRecovery',
  'relocate.dialog_unavailable': 'transfers.moveErrDialogUnavailable',
  'relocate.shutting_down': 'transfers.moveErrShuttingDown',
  'relocate.not_ready': 'transfers.moveErrNotReady',
  'relocate.external_game': 'transfers.moveErrExternalGame',
  'relocate.source_changed': 'transfers.moveErrSourceChanged',
  'relocate.source_unverifiable': 'transfers.moveErrSourceUnverifiable',
  'relocate.source_damaged': 'transfers.moveErrSourceDamaged',
  'relocate.game_removed': 'transfers.moveErrGameRemoved',
  'relocate.folder_shared': 'transfers.moveErrFolderShared',
  'relocate.game_removing': 'transfers.moveErrGameRemoving',
  'relocate.staging_left': 'transfers.moveErrStagingLeft',
  'relocate.moved_on': 'transfers.moveErrMovedOn',
  'relocate.library_moved_on': 'transfers.moveErrLibraryMovedOn',
  'relocate.downloads_unavailable': 'transfers.moveErrDownloadsUnavailable',
  'relocate.retry_failed': 'transfers.moveErrRetryFailed',
  'relocate.retries_exhausted': 'transfers.moveErrRetriesExhausted',
  'library.executable_outside': 'transfers.moveErrExecutableOutside',
  'library.folder_busy': 'library.folder_busy',
  'library.relocating': 'transfers.moveErrRelocating',
  'library.state_unreadable': 'library.state_unreadable',
  // A library move hands the downloads folder to internal/download Repoint; the codes are that package's.
  'download.unavailable': 'errInstall.downloadUnavailable',
  'download.repoint_no_path': 'transfers.moveErrInvalidPath',
  'download.repoint_same_path': 'transfers.moveErrDownloadsSamePath',
  'download.repoint_nested': 'transfers.moveErrDownloadsNested',
  'download.repoint_active': 'transfers.moveErrDownloadsBusy',
  'download.repoint_verify_failed': 'transfers.moveErrVerifyFailed',
  'download.repoint_not_dir': 'transfers.moveErrDownloadsNotFolder',
  'download.repoint_non_regular': 'transfers.moveErrDownloadsUnsupportedFile',
  'download.repoint_old_root_left': 'transfers.moveErrDownloadsOldFolderLeft',
  'download.repoint_target_not_dir': 'transfers.moveErrDownloadsTargetIsFile',
};

export function moveErrorText(err: unknown, fallback: string = msg('transfers.moveErrFallback')): string {
  const code = errorCode(err);
  const key = REASONS[code];
  if (!key) return fallback;
  if (code === 'relocate.retries_exhausted') {
    const reason = errorCodes(err).slice(1).find((cause) => cause !== code && REASONS[cause]);
    if (reason) return msg(key) + ' · ' + msg(REASONS[reason]);
  }
  return msg(key);
}
