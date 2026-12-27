import { Manager } from '../../../bindings/typhon/internal/download';
import { clockTime, weekday } from '../utils/format';
import { desktopCall } from './bridge';

export type PlayDownloadMode = 'off' | 'pause' | 'limit';

export interface ScheduleState {
  blocked: boolean;
  nextOpenAt: string;
}

export interface PlayThrottle {
  active: boolean;
  mode: PlayDownloadMode;
  downloadLimit: number;
  uploadLimit: number;
  schedule?: ScheduleState | null;
}

export const idlePlayThrottle: PlayThrottle = { active: false, mode: 'off', downloadLimit: 0, uploadLimit: 0 };

export const defaultPlayDownloadLimit = 5 * 1024 * 1024;
export const defaultPlayUploadLimit = 1024 * 1024;

export function fetchPlayThrottle(): Promise<PlayThrottle> {
  return desktopCall(
    async () => (await Manager.PlayThrottle()) as unknown as PlayThrottle,
    async () => idlePlayThrottle,
  );
}

export type PlayThrottleBanner =
  | { kind: 'pause' }
  | { kind: 'limit'; downloadLimit: number; uploadLimit: number }
  | { kind: 'schedule'; nextOpenAt: string; game: boolean };

export function playThrottleBanner(state: PlayThrottle): PlayThrottleBanner | null {
  const game = state.active && (state.mode === 'pause' || state.mode === 'limit');
  if (state.schedule?.blocked) return { kind: 'schedule', nextOpenAt: state.schedule.nextOpenAt, game };
  if (!state.active) return null;
  if (state.mode === 'pause') return { kind: 'pause' };
  if (state.mode === 'limit') {
    return { kind: 'limit', downloadLimit: state.downloadLimit, uploadLimit: state.uploadLimit };
  }
  return null;
}

export function scheduleOpenLabel(nextOpenAt: string, now: Date = new Date()): string {
  if (!nextOpenAt) return '';
  const at = new Date(nextOpenAt);
  if (Number.isNaN(at.getTime())) return '';
  const sameDay =
    at.getFullYear() === now.getFullYear() && at.getMonth() === now.getMonth() && at.getDate() === now.getDate();
  return sameDay ? clockTime(at) : `${weekday(at)} ${clockTime(at)}`;
}
