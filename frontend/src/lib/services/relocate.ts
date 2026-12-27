import { get } from 'svelte/store';
import { locale } from '../i18n/locale';
import { Service as RelocateService } from '../../../bindings/typhon/internal/relocate';
import { desktopCall, requireDesktop } from './bridge';

export type MoveScope = 'game' | 'library';

export type MoveStage =
  | 'prepare'
  | 'copy'
  | 'verify'
  | 'commit'
  | 'repoint'
  | 'cleanup'
  | 'done'
  | 'failed'
  | 'cancelled';

export interface MoveJob {
  id: string;
  scope: MoveScope;
  stage: MoveStage;
  gameId?: string;
  title: string;
  source: string;
  target: string;
  staging: string;
  renamed: boolean;
  totalBytes: number;
  copiedBytes: number;
  phase: string;
  currentFile: string;
  queue?: string[] | null;
  startedAt: string;
  updatedAt: string;
  error?: string;
  /** The stage a failed move stopped at. */
  failedAt?: MoveStage;
  recoveryAttempts?: number;
  /** The game left the library mid-move: the copy at `target` or `staging` is kept and belongs to no card. */
  orphaned?: boolean;
  /** The stage the move had reached when its game left the library; at `cleanup` the old `source` folder is one of its copies. */
  orphanedAt?: MoveStage;
}

export function listMoves(): Promise<MoveJob[]> {
  return desktopCall(async () => ((await RelocateService.List()) ?? []) as unknown as MoveJob[], async () => []);
}

export async function moveGame(gameId: string, parent: string): Promise<MoveJob> {
  requireDesktop();
  return (await RelocateService.MoveGame(gameId, parent)) as unknown as MoveJob;
}

export async function moveGameTarget(gameId: string, parent: string): Promise<string> {
  requireDesktop();
  return await RelocateService.MoveGameTarget(gameId, parent);
}

export async function moveLibrary(parent: string): Promise<MoveJob> {
  requireDesktop();
  return (await RelocateService.MoveLibrary(parent)) as unknown as MoveJob;
}

export async function cancelMove(jobId: string): Promise<void> {
  requireDesktop();
  await RelocateService.Cancel(jobId);
}

export function selectMoveTargetFolder(): Promise<string> {
  return desktopCall(async () => await RelocateService.SelectTargetFolder(get(locale)), async () => '');
}
