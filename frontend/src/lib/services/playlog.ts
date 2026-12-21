import * as AppEvents from '../../../bindings/events';
import { Events } from '@wailsio/runtime';
import { Service as PlaylogService } from '../../../bindings/typhon/internal/playlog';
import type {
  DayTotal,
  GameTotal,
  LongestSession,
  PeriodSessions,
  PlayedSession,
  Stats,
} from '../../../bindings/typhon/internal/playlog';
import { inWails } from './backend';

export type { DayTotal, GameTotal, LongestSession, PeriodSessions, PlayedSession, Stats };

export interface SessionList extends PeriodSessions {
  sessions: PlayedSession[];
}

export type StatsPeriod = 'week' | 'month' | 'year';

export const STATS_PERIODS: readonly StatsPeriod[] = ['week', 'month', 'year'];

const unavailable = () => new Error('unavailable in browser');

export async function getStats(period: StatsPeriod): Promise<Stats> {
  if (!inWails) throw unavailable();
  return (await PlaylogService.Stats(period)) as Stats;
}

export async function getSessions(period: StatsPeriod): Promise<SessionList> {
  if (!inWails) throw unavailable();
  const list = await PlaylogService.Sessions(period);
  return { ...list, sessions: list.sessions ?? [] };
}

export function onPlaylogRecorded(handler: () => void): () => void {
  if (!inWails) return () => {};
  return Events.On(AppEvents.PlaylogRecorded, () => handler());
}
