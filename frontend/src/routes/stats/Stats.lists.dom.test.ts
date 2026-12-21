import { screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/playlog', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/playlog')>()),
  getStats: vi.fn(),
  getSessions: vi.fn(),
  onPlaylogRecorded: vi.fn(() => () => {}),
}));
vi.mock('../../lib/services/achievements', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/achievements')>()),
  recentUnlocks: vi.fn(),
}));
vi.mock('../../lib/stores/router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/stores/router')>()),
  navigate: vi.fn(),
}));

import { msg } from '../../lib/i18n';
import { recentUnlocks, type RecentUnlock } from '../../lib/services/achievements';
import type { LibraryGame } from '../../lib/services/library';
import {
  getSessions,
  getStats,
  onPlaylogRecorded,
  type PlayedSession,
  type SessionList,
  type Stats as StatsData,
  type StatsPeriod,
} from '../../lib/services/playlog';
import { achievementsStamp } from '../../lib/stores/achievements';
import { libraryGames } from '../../lib/stores/library';
import { navigate } from '../../lib/stores/router';
import { renderDom } from '../../lib/testing/dom';
import { clockTime, playtime, relativeDate } from '../../lib/utils/format';
import Stats from './Stats.svelte';
import StatsUnlocks from './StatsUnlocks.svelte';

const stats = (period: StatsPeriod = 'week'): StatsData => ({
  period,
  from: '2026-11-05',
  to: '2026-11-11',
  totalSeconds: 3600,
  sessions: 1,
  days: [],
  top: [{ gameId: 'g1', title: 'Hades', seconds: 3600, sessions: 1 }],
  longest: null,
});

/** A session that started `minutesAgo` before 2026-11-11 20:00 local time and lasted `seconds`. */
function session(gameId: string, title: string, minutesAgo: number, seconds = 1800): PlayedSession {
  const start = new Date(2026, 10, 11, 20, 0, 0);
  start.setMinutes(start.getMinutes() - minutesAgo);
  const end = new Date(start.getTime() + seconds * 1000);
  const date = `${start.getFullYear()}-${`${start.getMonth() + 1}`.padStart(2, '0')}-${`${start.getDate()}`.padStart(2, '0')}`;
  return { gameId, title, date, startedAt: start.toISOString(), endedAt: end.toISOString(), seconds };
}

function list(sessions: PlayedSession[], extra: Partial<SessionList> = {}): SessionList {
  return { period: 'week', from: '2026-11-05', to: '2026-11-11', count: sessions.length, sessions, olderNotKept: false, ...extra };
}

const unlock = (gameId: string, title: string, key: string, name: string, at: string, icon = ''): RecentUnlock => ({
  gameId,
  title,
  key,
  name,
  icon,
  unlockedAt: at,
});

const sessionsRegion = () => screen.getByTestId('stats-sessions');
const unlocksRegion = () => screen.getByTestId('stats-unlocks');
const rowsOf = (region: HTMLElement) => within(region).queryAllByRole('listitem');
const text = (element: Element) => element.textContent?.replace(/\s+/g, ' ').trim() ?? '';

let recorded: (() => void) | undefined;

beforeEach(() => {
  vi.mocked(getStats).mockReset();
  vi.mocked(getStats).mockResolvedValue(stats());
  vi.mocked(getSessions).mockReset();
  vi.mocked(recentUnlocks).mockReset();
  vi.mocked(recentUnlocks).mockResolvedValue([]);
  vi.mocked(onPlaylogRecorded).mockImplementation((handler) => {
    recorded = handler;
    return () => {
      recorded = undefined;
    };
  });
  libraryGames.set([{ id: 'g1', title: 'Hades' } as LibraryGame, { id: 'g2', title: 'Celeste' } as LibraryGame]);
});

afterEach(() => {
  libraryGames.set([]);
  achievementsStamp.set({});
  recorded = undefined;
});

describe('Stats: the sessions of the period', () => {
  it('lists them newest first under a heading per day with the day’s total, each with its game, clock times and length', async () => {
    const today = [session('g1', 'Hades', 60, 3600), session('g2', 'Celeste', 240, 1200)];
    const yesterday = [session('gone', 'Old Game', 24 * 60, 600)];
    vi.mocked(getSessions).mockResolvedValue(list([...today, ...yesterday]));
    renderDom(Stats);

    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(3));
    const days = within(region).getAllByRole('heading', { level: 3 });
    expect(days).toHaveLength(2);
    expect(days[0].textContent).toContain(playtime(4800));
    expect(days[1].textContent).toContain(playtime(600));
    expect(within(days[0].parentElement as HTMLElement).getAllByRole('listitem')).toHaveLength(2);

    const rows = rowsOf(region);
    expect(text(rows[0])).toContain('Hades');
    expect(text(rows[0])).toContain(
      msg('stats.sessionTime', { start: clockTime(new Date(today[0].startedAt)), end: clockTime(new Date(today[0].endedAt)) }),
    );
    expect(text(rows[0])).toContain(playtime(3600));
    expect(text(rows[1])).toContain('Celeste');
    expect(text(rows[2])).toContain('Old Game');
    expect(vi.mocked(getSessions).mock.calls).toEqual([['week']]);
  });

  it('names the total as the full duration of sessions started on that day, including an overnight play', async () => {
    const overnight = session('g1', 'Hades', 21 * 60, 7200);
    vi.mocked(getSessions).mockResolvedValue(list([overnight]));
    renderDom(Stats);
    const region = sessionsRegion();
    const heading = await within(region).findByRole('heading', { level: 3 });
    const summary = msg('stats.sessionsStartedTotal', { time: playtime(7200) });
    expect(within(heading).getByText(summary).getAttribute('aria-hidden')).toBeNull();
    expect(within(region).getByRole('heading', { name: (label) => label.includes(summary), level: 3 })).toBe(heading);
    expect(rowsOf(region)).toHaveLength(1);
    expect(text(rowsOf(region)[0])).toContain(playtime(7200));
  });

  it('a title opens the game’s page; a game gone from the library is plain text by the title Go kept', async () => {
    vi.mocked(navigate).mockReset();
    vi.mocked(getSessions).mockResolvedValue(list([session('g1', 'Hades', 60), session('gone', 'Old Game', 120), session('lost', '', 180)]));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(3));

    await user.click(within(region).getByRole('button', { name: 'Hades' }));
    expect(navigate).toHaveBeenCalledWith('game', { id: 'g1' });
    const [, gone, lost] = rowsOf(region);
    expect(gone.querySelectorAll('button')).toHaveLength(0);
    expect(text(gone)).toContain('Old Game');
    expect(text(lost)).toContain(msg('stats.deletedGame'));
  });

  it('heads the section with the period’s count of sessions, not the rows shown', async () => {
    const sessions = Array.from({ length: 25 }, (_, index) => session('g1', 'Hades', index * 30, 600));
    vi.mocked(getSessions).mockResolvedValue(list(sessions, { count: 31, olderNotKept: true, period: 'year' }));
    renderDom(Stats);

    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
    expect(within(region).getByRole('heading', { level: 2 }).textContent?.replace(/\s+/g, ' ').trim()).toBe(`${msg('stats.sessionsTitle')} 31`);
  });

  it('says in one line that older sessions are not kept when the period reaches past them', async () => {
    vi.mocked(getSessions).mockResolvedValueOnce(list([session('g1', 'Hades', 60)])).mockResolvedValueOnce(
      list([session('g1', 'Hades', 60)], { period: 'year', count: 9, olderNotKept: true }),
    );
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    expect(within(region).queryByText(msg('stats.sessionsOlderNotKept'))).toBeNull();

    await user.click(screen.getByRole('radio', { name: msg('stats.periodYear') }));

    expect(await within(region).findByText(msg('stats.sessionsOlderNotKept'))).toBeTruthy();
  });

  it('a period whose sessions are all older than the kept ones says so, not that nothing was played', async () => {
    vi.mocked(getSessions).mockResolvedValue(list([], { period: 'year', count: 4, olderNotKept: true }));
    renderDom(Stats);
    const region = sessionsRegion();

    expect(await within(region).findByText(msg('stats.sessionsOlderNotKept'))).toBeTruthy();
    expect(within(region).queryByText(msg('stats.sessionsEmpty'))).toBeNull();
  });

  it('shows its own spinner while it loads', async () => {
    vi.mocked(getSessions).mockReturnValue(new Promise(() => {}));
    renderDom(Stats);

    const status = await within(sessionsRegion()).findByRole('status');
    expect(status.textContent).toContain(msg('stats.sessionsLoading'));
  });

  it('says in words when the period had no sessions', async () => {
    vi.mocked(getSessions).mockResolvedValue(list([]));
    renderDom(Stats);

    expect(await within(sessionsRegion()).findByText(msg('stats.sessionsEmpty'))).toBeTruthy();
    expect(rowsOf(sessionsRegion())).toHaveLength(0);
  });

  it('a failure says so in the section and offers Retry; the figures and the achievements stay', async () => {
    vi.mocked(getSessions).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(list([session('g1', 'Hades', 60)]));
    vi.mocked(recentUnlocks).mockResolvedValue([unlock('g1', 'Hades', 'A', 'Alpha', new Date().toISOString())]);
    const { user } = renderDom(Stats);
    const region = sessionsRegion();

    const alert = await within(region).findByRole('alert');
    expect(alert.textContent).toContain(msg('stats.sessionsError'));
    expect(await screen.findByText(msg('stats.totalLabel'))).toBeTruthy();
    await vi.waitFor(() => expect(rowsOf(unlocksRegion())).toHaveLength(1));

    await user.click(within(region).getByRole('button', { name: msg('stats.retry') }));

    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    expect(within(region).queryByRole('alert')).toBeNull();
  });

  it('a retry that fails again keeps the notice and says the failure again', async () => {
    vi.mocked(getSessions).mockRejectedValue(new Error('offline'));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    const retry = await within(region).findByRole('button', { name: msg('stats.retry') });
    const alert = within(region).getByRole('alert');
    const before = alert.firstElementChild;
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(retry.hasAttribute('aria-busy')).toBe(false));
    expect(retry.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    await vi.waitFor(() => expect(alert.firstElementChild).not.toBe(before));
    expect(alert.textContent).toContain(msg('stats.sessionsError'));
    expect(getSessions).toHaveBeenCalledTimes(2);
  });

  it('a slow answer for the previous period does not replace the current one', async () => {
    let weekAnswer!: (value: SessionList) => void;
    vi.mocked(getStats).mockResolvedValueOnce(stats('week')).mockResolvedValueOnce(stats('month'));
    vi.mocked(getSessions)
      .mockReturnValueOnce(new Promise((resolve) => (weekAnswer = resolve)))
      .mockResolvedValueOnce(list([session('g2', 'Celeste', 60)], { period: 'month' }));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();

    await user.click(screen.getByRole('radio', { name: msg('stats.periodMonth') }));
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    weekAnswer(list([session('g1', 'Hades', 60), session('g1', 'Hades', 120)]));
    await Promise.resolve();
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(rowsOf(region)).toHaveLength(1);
    expect(text(rowsOf(region)[0])).toContain('Celeste');
    expect(vi.mocked(getSessions).mock.calls).toEqual([['week'], ['month']]);
  });

  it('reads the shown period again when a session is recorded, with its count', async () => {
    vi.mocked(getStats).mockResolvedValue(stats('week'));
    vi.mocked(getSessions)
      .mockResolvedValueOnce(list([session('g1', 'Hades', 60)]))
      .mockResolvedValueOnce(list([session('g2', 'Celeste', 10), session('g1', 'Hades', 60)]));
    renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));

    recorded?.();

    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(2));
    expect(text(rowsOf(region)[0])).toContain('Celeste');
    expect(within(region).getByRole('heading', { level: 2 }).textContent?.replace(/\s+/g, ' ').trim()).toBe(`${msg('stats.sessionsTitle')} 2`);
    expect(vi.mocked(getSessions).mock.calls).toEqual([['week'], ['week']]);
  });

  it('shows a portion at a time; Show more keeps the focus and adds the next rows in order', async () => {
    const sessions = Array.from({ length: 45 }, (_, index) => session(index % 2 ? 'g1' : 'g2', index % 2 ? 'Hades' : 'Celeste', index * 20, 600));
    vi.mocked(getSessions).mockResolvedValue(list(sessions));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
    const startOf = (row: HTMLElement) => text(row);
    const firstTwenty = rowsOf(region).map(startOf);

    const more = within(region).getByRole('button', { name: msg('stats.sessionsMore') });
    more.focus();
    await user.keyboard('{Enter}');

    expect(rowsOf(region)).toHaveLength(40);
    expect(rowsOf(region).slice(0, 20).map(startOf)).toEqual(firstTwenty);
    expect(document.activeElement).toBe(more);
    const order = [...region.querySelectorAll<HTMLElement>('button')].filter((element) => element.tabIndex >= 0);
    expect(order.at(-1)).toBe(more);

    await user.keyboard('{Enter}');

    expect(rowsOf(region)).toHaveLength(45);
    expect(within(region).queryByRole('button', { name: msg('stats.sessionsMore') })).toBeNull();
    const fortyFirst = rowsOf(region)[40];
    await vi.waitFor(() => expect(fortyFirst.contains(document.activeElement)).toBe(true));
    expect(document.activeElement?.tagName).toBe('BUTTON');
  });

  it('the last Show more hands its focus past a first new row that leads nowhere, to the next game that does', async () => {
    const sessions = Array.from({ length: 25 }, (_, index) =>
      index === 20 ? session('gone', 'Old Game', index * 20, 600) : session('g1', 'Hades', index * 20, 600),
    );
    vi.mocked(getSessions).mockResolvedValue(list(sessions));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
    within(region).getByRole('button', { name: msg('stats.sessionsMore') }).focus();

    await user.keyboard('{Enter}');

    expect(rowsOf(region)).toHaveLength(25);
    const next = rowsOf(region)[21];
    await vi.waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(next.contains(document.activeElement)).toBe(true);
    expect(document.activeElement?.textContent?.trim()).toBe('Hades');
  });

  it('the last Show more whose new rows lead nowhere keeps the focus in the section, on its heading', async () => {
    const sessions = Array.from({ length: 22 }, (_, index) =>
      index >= 20 ? session('gone', 'Old Game', index * 20, 600) : session('g1', 'Hades', index * 20, 600),
    );
    vi.mocked(getSessions).mockResolvedValue(list(sessions));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
    within(region).getByRole('button', { name: msg('stats.sessionsMore') }).focus();

    await user.keyboard('{Enter}');

    expect(rowsOf(region)).toHaveLength(22);
    await vi.waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement).toBe(within(region).getByRole('heading', { level: 2 }));
  });

  it('a change of period starts again from the first portion', async () => {
    const sessions = Array.from({ length: 30 }, (_, index) => session('g1', 'Hades', index * 20, 600));
    vi.mocked(getSessions).mockResolvedValue(list(sessions));
    const { user } = renderDom(Stats);
    const region = sessionsRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
    await user.click(within(region).getByRole('button', { name: msg('stats.sessionsMore') }));
    expect(rowsOf(region)).toHaveLength(30);

    await user.click(screen.getByRole('radio', { name: msg('stats.periodMonth') }));

    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(20));
  });

  it('lets go of the recorded-session subscription when the page closes', async () => {
    vi.mocked(getSessions).mockResolvedValue(list([]));
    const { unmount } = renderDom(Stats);
    await within(sessionsRegion()).findByText(msg('stats.sessionsEmpty'));
    expect(recorded).toBeDefined();

    unmount();

    expect(recorded).toBeUndefined();
  });
});

describe('Stats: the new achievements', () => {
  beforeEach(() => {
    vi.mocked(getSessions).mockResolvedValue(list([]));
  });

  it('keeps the profile shelf out of the way until there is an achievement', async () => {
    renderDom(StatsUnlocks, { compact: true });
    await vi.waitFor(() => expect(recentUnlocks).toHaveBeenCalledWith(3));
    expect(screen.queryByTestId('stats-unlocks')).toBeNull();

    vi.mocked(recentUnlocks).mockResolvedValue([unlock('g1', 'Hades', 'A', 'Escape', new Date().toISOString())]);
    achievementsStamp.set({ g1: 1 });
    const region = await screen.findByTestId('stats-unlocks');
    expect(within(region).getByRole('heading', { level: 3 }).textContent).toContain(msg('stats.unlocksTitle'));
    expect(within(region).getByText('Escape')).toBeTruthy();
  });

  it('asks for the eight latest and lists each with its icon, its name, the game and when', async () => {
    const at = new Date(Date.now() - 2 * 86400000).toISOString();
    vi.mocked(recentUnlocks).mockResolvedValue([
      unlock('g1', 'Hades', 'A', 'Escaped Tartarus', at, 'https://cdn.example/a.jpg'),
      unlock('g2', 'Celeste', 'B', '', at),
      unlock('gone', 'Old Game', 'C', 'The End', at),
      unlock('lost', '', 'D', 'Lost', at),
    ]);
    renderDom(Stats);
    const region = unlocksRegion();
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(4));

    expect(recentUnlocks).toHaveBeenCalledWith(8);
    const [named, unnamed, gone, lost] = rowsOf(region);
    expect(text(named)).toContain('Escaped Tartarus');
    expect(named.querySelector('img')?.getAttribute('src')).toBe('https://cdn.example/a.jpg');
    expect(within(named).getByRole('button', { name: 'Hades' })).toBeTruthy();
    expect(text(named)).toContain(relativeDate(at));
    expect(text(unnamed)).toContain(msg('stats.unlockUnnamed'));
    expect(within(unnamed).getByRole('button', { name: 'Celeste' })).toBeTruthy();
    expect(gone.querySelectorAll('button')).toHaveLength(0);
    expect(text(gone)).toContain('Old Game');
    expect(text(lost)).toContain(msg('stats.deletedGame'));
  });

  it('shows its own spinner while it loads', async () => {
    vi.mocked(recentUnlocks).mockReturnValue(new Promise(() => {}));
    renderDom(Stats);

    const status = await within(unlocksRegion()).findByRole('status');
    expect(status.textContent).toContain(msg('stats.unlocksLoading'));
  });

  it('says in words when nothing is unlocked yet', async () => {
    vi.mocked(recentUnlocks).mockResolvedValue([]);
    renderDom(Stats);

    expect(await within(unlocksRegion()).findByText(msg('stats.unlocksEmpty'))).toBeTruthy();
  });

  it('a failure says so in the section and offers Retry; the sessions and the figures stay', async () => {
    vi.mocked(getSessions).mockResolvedValue(list([session('g1', 'Hades', 60)]));
    vi.mocked(recentUnlocks).mockRejectedValueOnce(new Error('broken')).mockResolvedValueOnce([unlock('g1', 'Hades', 'A', 'Alpha', new Date().toISOString())]);
    const { user } = renderDom(Stats);
    const region = unlocksRegion();

    expect((await within(region).findByRole('alert')).textContent).toContain(msg('stats.unlocksError'));
    await vi.waitFor(() => expect(rowsOf(sessionsRegion())).toHaveLength(1));
    expect(screen.getByText(msg('stats.totalLabel'))).toBeTruthy();

    await user.click(within(region).getByRole('button', { name: msg('stats.retry') }));

    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    expect(within(region).queryByRole('alert')).toBeNull();
  });

  it('explains an unreadable file while listing achievements and lets the user try again', async () => {
    const err = new Error('typhon:achievements.store_broken: unexpected end of JSON input');
    vi.mocked(recentUnlocks).mockRejectedValueOnce(err).mockResolvedValueOnce([]);
    const { user } = renderDom(Stats);
    const region = unlocksRegion();
    const alert = await within(region).findByRole('alert');
    expect(alert.textContent?.trim()).toBe(msg('stats.unlocksUnreadable'));
    expect(alert.textContent).not.toContain(msg('achievements.store_broken'));
    expect(alert.textContent).not.toContain('JSON');
    await user.click(within(region).getByRole('button', { name: msg('stats.retry') }));
    expect(await within(region).findByText(msg('stats.unlocksEmpty'))).toBeTruthy();
    expect(within(region).queryByRole('alert')).toBeNull();
  });

  it('a retry that fails again keeps the notice and says the failure again', async () => {
    vi.mocked(recentUnlocks).mockRejectedValue(new Error('broken'));
    const { user } = renderDom(Stats);
    const region = unlocksRegion();
    const retry = await within(region).findByRole('button', { name: msg('stats.retry') });
    const alert = within(region).getByRole('alert');
    const before = alert.firstElementChild;
    retry.focus();

    await user.keyboard('{Enter}');

    await vi.waitFor(() => expect(retry.hasAttribute('aria-busy')).toBe(false));
    expect(retry.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    await vi.waitFor(() => expect(alert.firstElementChild).not.toBe(before));
    expect(recentUnlocks).toHaveBeenCalledTimes(2);
  });

  it('an answer overtaken by the read an unlock started does not replace it', async () => {
    let first!: (value: RecentUnlock[]) => void;
    vi.mocked(recentUnlocks)
      .mockReturnValueOnce(new Promise((resolve) => (first = resolve)))
      .mockResolvedValueOnce([unlock('g1', 'Hades', 'A', 'Alpha', new Date().toISOString())]);
    renderDom(Stats);
    const region = unlocksRegion();
    await vi.waitFor(() => expect(recentUnlocks).toHaveBeenCalledTimes(1));

    achievementsStamp.update((stamps) => ({ ...stamps, g1: (stamps.g1 ?? 0) + 1 }));
    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    first([]);
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(rowsOf(region)).toHaveLength(1);
    expect(within(region).queryByText(msg('stats.unlocksEmpty'))).toBeNull();
  });

  it('follows an unlock while the page is open, and stops listening when it closes', async () => {
    vi.mocked(recentUnlocks).mockResolvedValueOnce([]).mockResolvedValueOnce([unlock('g1', 'Hades', 'A', 'Alpha', new Date().toISOString())]);
    const { unmount } = renderDom(Stats);
    const region = unlocksRegion();
    await within(region).findByText(msg('stats.unlocksEmpty'));

    achievementsStamp.update((stamps) => ({ ...stamps, g1: (stamps.g1 ?? 0) + 1 }));

    await vi.waitFor(() => expect(rowsOf(region)).toHaveLength(1));
    expect(text(rowsOf(region)[0])).toContain('Alpha');

    unmount();
    achievementsStamp.update((stamps) => ({ ...stamps, g1: (stamps.g1 ?? 0) + 1 }));
    await Promise.resolve();
    expect(recentUnlocks).toHaveBeenCalledTimes(2);
  });

  it('the figures failing leave both lists in place', async () => {
    vi.mocked(getStats).mockReset();
    vi.mocked(getStats).mockRejectedValue(new Error('offline'));
    vi.mocked(getSessions).mockResolvedValue(list([session('g1', 'Hades', 60)]));
    vi.mocked(recentUnlocks).mockResolvedValue([unlock('g1', 'Hades', 'A', 'Alpha', new Date().toISOString())]);
    renderDom(Stats);

    expect((await screen.findAllByRole('alert')).map((alert) => alert.textContent).join(' ')).toContain(msg('stats.loadError'));
    await vi.waitFor(() => expect(rowsOf(sessionsRegion())).toHaveLength(1));
    await vi.waitFor(() => expect(rowsOf(unlocksRegion())).toHaveLength(1));
  });
});
