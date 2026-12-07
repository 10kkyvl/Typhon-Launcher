import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';
import { msg } from '../i18n';
import { setStatus } from '../services/library';

vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => () => {}) } }));
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/library', () => ({ setStatus: vi.fn() }));
vi.mock('../services/achievements', () => ({ fetchAchievements: vi.fn(), onAchievementsUnlocked: vi.fn(() => () => {}) }));

import { PLAYING_HINT_DELAY_MS, cancelPlayingHint, schedulePlayingHint } from './completionHints';
import { libraryGames } from './library';
import { toasts } from './toasts';

function seed(id: string) {
  libraryGames.set([{ id, title: 'Game', status: '', playtimeSeconds: 0 }] as never);
}

describe('playing hint', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    toasts.set([]);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('does not suggest right after the start', () => {
    seed('a');
    schedulePlayingHint('a');
    vi.advanceTimersByTime(PLAYING_HINT_DELAY_MS - 1);
    expect(get(toasts)).toHaveLength(0);
  });

  it('suggests once the session lasts long enough', () => {
    seed('b');
    schedulePlayingHint('b');
    vi.advanceTimersByTime(PLAYING_HINT_DELAY_MS);
    expect(get(toasts)).toHaveLength(1);
  });

  it('never suggests when the session ended before the delay', () => {
    seed('c');
    schedulePlayingHint('c');
    vi.advanceTimersByTime(2000);
    cancelPlayingHint('c');
    vi.advanceTimersByTime(PLAYING_HINT_DELAY_MS * 2);
    expect(get(toasts)).toHaveLength(0);
  });
});

// The hint's action runs whenever the player presses it, maybe long after the game started: the toast
// names the game, then the code's reason.
describe('a hint whose status could not be set', () => {
  it('names the game, then the reason', async () => {
    vi.useFakeTimers();
    toasts.set([]);
    seed('d');
    vi.mocked(setStatus).mockRejectedValueOnce(new Error('typhon:library.game_not_found: gone'));
    schedulePlayingHint('d');
    vi.advanceTimersByTime(PLAYING_HINT_DELAY_MS);
    vi.useRealTimers();
    const [hint] = get(toasts);

    hint.action?.run();

    const said = msg('common.failedReason', { action: msg('modals.gameStatusFailedFor', { title: 'Game' }), reason: msg('library.game_not_found') });
    await vi.waitFor(() => expect(get(toasts).map((item) => [item.message, item.kind])).toContainEqual([said, 'danger']));
  });

  // The player may press the hint after the game left the library: the toast never names an empty title.
  it('says the plain action, then the reason, once the game is gone from the library', async () => {
    vi.useFakeTimers();
    toasts.set([]);
    seed('e');
    vi.mocked(setStatus).mockRejectedValueOnce(new Error('typhon:library.game_not_found: gone'));
    schedulePlayingHint('e');
    vi.advanceTimersByTime(PLAYING_HINT_DELAY_MS);
    vi.useRealTimers();
    const [hint] = get(toasts);
    libraryGames.set([]);

    hint.action?.run();

    const said = msg('common.failedReason', { action: msg('modals.gameStatusUpdateFailed'), reason: msg('library.game_not_found') });
    await vi.waitFor(() => expect(get(toasts).map((item) => [item.message, item.kind])).toContainEqual([said, 'danger']));
  });
});
