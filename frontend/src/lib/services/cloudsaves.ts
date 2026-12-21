import { AppEvents, on } from '../events';
import { Service as CloudsavesService } from '../../../bindings/typhon/internal/cloudsaves';
import { desktopListener, requireDesktop } from './bridge';

export type CloudState = 'synced' | 'pending' | 'conflict' | 'failed' | 'skipped';

export interface CloudConflict {
  localDigest: string;
  localUpdatedAt: string;
  localSize: number;
  remoteDigest: string;
  remoteUpdatedAt: string;
  remoteSize: number;
  remoteDevice: string;
}

export interface CloudGameStatus {
  gameId: string;
  state: CloudState;
  code: string;
  message: string;
  at: string;
  syncedAt: string;
  conflict?: CloudConflict;
}

export interface CloudStatus {
  enabled: boolean;
  signedIn: boolean;
  usedBytes: number;
  quotaBytes: number;
  maxBytes: number;
  error: string;
  pending?: boolean;
  games: CloudGameStatus[];
}

export interface CloudEvent {
  accountId?: string;
  gameId: string;
  status: CloudState;
  code: string;
  message: string;
  usedBytes: number;
  quotaBytes: number;
}

export async function loadCloudStatus(): Promise<CloudStatus> {
  requireDesktop();
  const status = (await CloudsavesService.Status()) as unknown as CloudStatus;
  return { ...status, games: status.games ?? [] };
}

export async function cloudSyncNow(gameId: string): Promise<void> {
  requireDesktop();
  await CloudsavesService.SyncNow(gameId);
}

export async function cloudResolveConflict(gameId: string, keepLocal: boolean): Promise<void> {
  requireDesktop();
  await CloudsavesService.ResolveConflict(gameId, keepLocal);
}

export async function cloudAllowLaunchOnce(gameId: string): Promise<void> {
  requireDesktop();
  await CloudsavesService.AllowLaunchOnce(gameId);
}

export async function cloudPullRemote(gameId: string): Promise<void> {
  requireDesktop();
  await CloudsavesService.PullRemote(gameId);
}

export async function cloudDeleteRemote(gameId: string): Promise<void> {
  requireDesktop();
  await CloudsavesService.DeleteRemote(gameId);
}

export async function cloudForget(): Promise<void> {
  requireDesktop();
  await CloudsavesService.Forget();
}

export function onCloudEvent(handler: (event: CloudEvent) => void): () => void {
  return desktopListener(() => {
    return on(AppEvents.SavesCloud, (event) => {
      const { status } = event.data;
      if (status) handler({ ...event.data, status });
    });
  });
}
