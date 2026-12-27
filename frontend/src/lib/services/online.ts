import { Service as OnlineService } from '../../../bindings/typhon/internal/online';
import { desktopCall, desktopEffect } from './bridge';

export const PRESENCE_STATUSES = ['online', 'away', 'busy', 'invisible'] as const;

export type PresenceStatus = (typeof PRESENCE_STATUSES)[number];

export const DEFAULT_PRESENCE: PresenceStatus = 'online';

export function toPresenceStatus(value: string): PresenceStatus {
  return (PRESENCE_STATUSES as readonly string[]).includes(value) ? (value as PresenceStatus) : DEFAULT_PRESENCE;
}

export function status(): Promise<PresenceStatus> {
  return desktopCall(async () => toPresenceStatus(await OnlineService.Status()), async () => DEFAULT_PRESENCE);
}

export function setStatus(next: PresenceStatus): Promise<void> {
  return desktopEffect(() => OnlineService.SetStatus(next));
}

export function kick(): Promise<void> {
  return desktopEffect(() => OnlineService.Kick());
}
