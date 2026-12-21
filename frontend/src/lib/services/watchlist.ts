import { Service as WatchlistService } from '../../../bindings/typhon/internal/watchlist';
import type { Alert, Entry, Status } from '../../../bindings/typhon/internal/watchlist';
import { desktopCall, requireDesktop } from './bridge';

export type { Alert, Entry, Status };

const emptyStatus: Status = { degraded: false, message: '' };

export function listWatched(): Promise<Entry[]> {
  return desktopCall(async () => ((await WatchlistService.List()) ?? []) as unknown as Entry[], async () => []);
}

export function listAlerts(): Promise<Alert[]> {
  return desktopCall(async () => ((await WatchlistService.Alerts()) ?? []) as unknown as Alert[], async () => []);
}

export function getWatchlistStatus(): Promise<Status> {
  return desktopCall(async () => (await WatchlistService.StatusOf()) as unknown as Status, async () => emptyStatus);
}

export async function watchGame(gameId: string): Promise<Entry> {
  requireDesktop();
  return (await WatchlistService.Watch(gameId)) as unknown as Entry;
}

export async function unwatchGame(gameId: string): Promise<void> {
  requireDesktop();
  await WatchlistService.Unwatch(gameId);
}

export async function dismissWatchAlert(id: string): Promise<void> {
  requireDesktop();
  await WatchlistService.DismissAlert(id);
}

export async function dismissWatchAlerts(gameId: string): Promise<void> {
  requireDesktop();
  await WatchlistService.DismissAlerts(gameId);
}
