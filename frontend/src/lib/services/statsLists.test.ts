import { describe, expect, it, vi } from 'vitest';

vi.mock('./backend', () => ({ inWails: true }));
vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => vi.fn()) } }));
vi.mock('../../../bindings/typhon/internal/playlog', () => ({
  Service: { Sessions: vi.fn(), Stats: vi.fn() },
}));
vi.mock('../../../bindings/typhon/internal/achievements', () => ({
  Service: { RecentUnlocks: vi.fn(), GameAchievements: vi.fn(), Rescan: vi.fn() },
}));

import { Service as AchievementsService } from '../../../bindings/typhon/internal/achievements';
import { Service as PlaylogService } from '../../../bindings/typhon/internal/playlog';
import { recentUnlocks } from './achievements';
import { getSessions } from './playlog';

type SessionsAnswer = Awaited<ReturnType<typeof PlaylogService.Sessions>>;
type UnlocksAnswer = Awaited<ReturnType<typeof AchievementsService.RecentUnlocks>>;

// Go sends a nil slice as null: the lists reach the page as arrays.
describe('the statistics lists from Go', () => {
  it('asks for the period and gives an empty session list for null', async () => {
    const answer: SessionsAnswer = { period: 'year', from: '2025-11-12', to: '2026-11-11', count: 3, sessions: null, olderNotKept: true };
    vi.mocked(PlaylogService.Sessions).mockResolvedValueOnce(answer as never);

    expect(await getSessions('year')).toEqual({ ...answer, sessions: [] });
    expect(PlaylogService.Sessions).toHaveBeenCalledWith('year');
  });

  it('asks for the limit and gives an empty unlock list for null', async () => {
    vi.mocked(AchievementsService.RecentUnlocks).mockResolvedValueOnce(null as UnlocksAnswer as never);

    expect(await recentUnlocks(8)).toEqual([]);
    expect(AchievementsService.RecentUnlocks).toHaveBeenCalledWith(8);
  });
});
