import { AppEvents, on } from '../events';
import { Service as PlaylogService } from '../../../bindings/typhon/internal/playlog';
import type {
  DayTotal,
  GameTotal,
  LongestSession,
  PeriodSessions,
  PlayedSession,
  Stats,
} from '../../../bindings/typhon/internal/playlog';
import { desktopListener, requireDesktop } from './bridge';

export type { DayTotal, GameTotal, LongestSession, PeriodSessions, PlayedSession, Stats };

export interface SessionList extends PeriodSessions {
  sessions: PlayedSession[];
}

export type StatsPeriod = 'week' | 'month' | 'year';

export const STATS_PERIODS: readonly StatsPeriod[] = ['week', 'month', 'year'];

export async function getStats(period: StatsPeriod): Promise<Stats> {
  requireDesktop();
  return (await PlaylogService.Stats(period)) as Stats;
}

export async function getSessions(period: StatsPeriod): Promise<SessionList> {
  requireDesktop();
  const list = await PlaylogService.Sessions(period);
  return { ...list, sessions: list.sessions ?? [] };
}

export function onPlaylogRecorded(handler: () => void): () => void {
  return desktopListener(() => on(AppEvents.PlaylogRecorded, () => handler()));
}
