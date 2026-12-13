import type { PlayedSession } from '../services/playlog';
import { parseDay } from './buckets';

/** Rows the sessions list adds per "Show more". */
export const SESSIONS_PAGE = 20;

export interface SessionDay {
  date: string;
  at: Date | null;
  /** All of the day's sessions, those not shown yet included. */
  seconds: number;
  rows: Array<{ index: number; session: PlayedSession }>;
}

/**
 * The first `shown` sessions grouped by the day Go dated them, in the order Go sent them (newest
 * first). A day's total counts every session of that day in the list, so it does not grow as more
 * rows are shown.
 */
export function sessionDays(all: PlayedSession[], shown: number): SessionDay[] {
  const totals = new Map<string, number>();
  for (const session of all) totals.set(session.date, (totals.get(session.date) ?? 0) + Math.max(0, session.seconds));
  const days: SessionDay[] = [];
  all.slice(0, Math.max(0, shown)).forEach((session, index) => {
    let day = days.at(-1);
    if (!day || day.date !== session.date) {
      day = { date: session.date, at: parseDay(session.date), seconds: totals.get(session.date) ?? 0, rows: [] };
      days.push(day);
    }
    day.rows.push({ index, session });
  });
  return days;
}
