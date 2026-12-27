import { msg } from '../i18n';
import type { MoveJob, MoveStage } from '../services/relocate';
import { bytesSize, progressPercent } from '../utils/format';

// The move journal can outlive a language change. Translate its folder
// identifiers and keep game titles exactly as the player saved them.
export function moveTitle(job: Pick<MoveJob, 'scope' | 'gameId' | 'title'>): string {
  if (job.scope !== 'library') return job.title;
  switch (job.gameId) {
    case '@downloads':
      return msg('settings.generalLibraryFolderDownloads');
    case '@screenshots':
      return msg('settings.generalLibraryFolderScreenshots');
    case '@settings':
    case '':
    case undefined:
      return '';
    default:
      return job.title;
  }
}

export function stageLabel(stage: MoveStage): string {
  switch (stage) {
    case 'prepare':
      return msg('transfers.moveStagePrepare');
    case 'copy':
      return msg('transfers.moveStageCopy');
    case 'verify':
      return msg('transfers.moveStageVerify');
    case 'commit':
      return msg('transfers.moveStageCommit');
    case 'repoint':
      return msg('transfers.moveStageRepoint');
    case 'cleanup':
      return msg('transfers.moveStageCleanup');
    case 'done':
      return msg('common.done');
    case 'failed':
      return msg('transfers.moveStageFailed');
    case 'cancelled':
      return msg('transfers.moveStageCancelled');
    default:
      return stage;
  }
}

export function movePercent(job: Pick<MoveJob, 'copiedBytes' | 'totalBytes'>): number {
  if (job.totalBytes <= 0) return 0;
  return progressPercent(job.copiedBytes / job.totalBytes);
}

export function moveSummary(job: Pick<MoveJob, 'stage' | 'phase' | 'copiedBytes' | 'totalBytes'>): string {
  const stage = stageLabel(job.stage);
  if (job.stage === 'copy' && job.totalBytes > 0) {
    return msg('transfers.moveCopyProgress', {
      stage,
      percent: movePercent(job),
      copied: bytesSize(job.copiedBytes),
      total: bytesSize(job.totalBytes),
    });
  }
  return stage;
}
