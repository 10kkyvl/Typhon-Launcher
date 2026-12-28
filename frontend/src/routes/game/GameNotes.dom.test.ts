import { screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { notesLimit, setNotes } from '../../lib/services/library';
import { toasts } from '../../lib/stores/toasts';
import { renderDom } from '../../lib/testing/dom';
import GameNotesHarness from '../../lib/testing/GameNotesHarness.svelte';
import { description } from '../../lib/testing/hints';
import GameNotes from './GameNotes.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/library')>()),
  notesLimit: vi.fn(),
  setNotes: vi.fn(),
}));

beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.mocked(notesLimit).mockResolvedValue(5);
  vi.mocked(setNotes).mockResolvedValue(undefined);
});

afterEach(() => {
  vi.mocked(notesLimit).mockReset();
  vi.mocked(setNotes).mockReset();
  toasts.set([]);
  vi.restoreAllMocks();
});

describe('GameNotes: a save that fails', () => {
  it('says why as an alert by the field, and the field is described by it', async () => {
    vi.useFakeTimers();
    vi.mocked(setNotes).mockRejectedValue(new Error('disk full'));
    const { user } = renderDom(GameNotes, { gameId: 'g1', stored: '' });
    await vi.advanceTimersByTimeAsync(0);
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'abc');
    await vi.advanceTimersByTimeAsync(2000);

    const alert = screen.getByRole('alert');
    expect(alert.textContent?.trim()).toBe(msg('games.notesSaveError'));
    expect(description(field)).toContain(msg('games.notesSaveError'));
    expect(field.getAttribute('aria-invalid')).not.toBe('true');
  });

  it("says Go's reason after the save that failed, never the reason alone", async () => {
    vi.useFakeTimers();
    vi.mocked(setNotes).mockRejectedValue(new Error('typhon:library.notes_invalid: bad runes'));
    const { user } = renderDom(GameNotes, { gameId: 'g1', stored: '' });
    await vi.advanceTimersByTimeAsync(0);

    await user.type(screen.getByRole('textbox', { name: msg('games.notesHeading') }), 'abc');
    await vi.advanceTimersByTimeAsync(2000);

    expect(screen.getByRole('alert').textContent?.trim()).toBe(
      msg('common.failedReason', { action: msg('games.notesSaveError'), reason: msg('library.notes_invalid') }),
    );
  });

  it('a save that fails after the page moved to another game says what failed in its toast, then the reason', async () => {
    vi.mocked(setNotes).mockRejectedValue(new Error('typhon:library.state_unreadable: read'));
    const { user, rerender } = renderDom(GameNotesHarness, { game: { id: 'game-a', notes: '' }, keyed: false });
    await user.type(screen.getByRole('textbox', { name: msg('games.notesHeading') }), 'A-txt');

    await rerender({ game: { id: 'game-b', notes: '' }, keyed: false });

    await vi.waitFor(() =>
      expect(get(toasts).map((item) => item.message)).toEqual([
        msg('common.failedReason', { action: msg('games.notesSaveError'), reason: msg('library.state_unreadable') }),
      ]),
    );
  });
});

describe('GameNotes: a note over the limit', () => {
  it('is a shared-look field that says it is invalid and is described by its counter', async () => {
    const { user } = renderDom(GameNotes, { gameId: 'g1', stored: '' });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });
    expect(field.classList.contains('input')).toBe(true);
    await vi.waitFor(() => expect(description(field)).toBe(msg('games.notesCounter', { count: 0, limit: 5 })));
    expect(field.getAttribute('aria-invalid')).not.toBe('true');

    await user.type(field, 'abcdef');

    expect(field.getAttribute('aria-invalid')).toBe('true');
    expect(description(field)).toContain(msg('games.notesCounter', { count: 6, limit: 5 }));
  });

  it('never says "Saved" while over the limit, and says once that it is too long and not saved', async () => {
    vi.useFakeTimers();
    const { user } = renderDom(GameNotes, { gameId: 'g1', stored: '' });
    await vi.advanceTimersByTimeAsync(0);
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    // Typed faster than the autosave delay: "abcde" is queued before the sixth letter crosses the limit.
    await user.type(field, 'abcdef');
    await vi.advanceTimersByTimeAsync(2000);

    expect(document.body.textContent).not.toContain(msg('games.notesSaved'));
    expect(setNotes).not.toHaveBeenCalled();
    const alerts = screen.getAllByRole('alert');
    expect(alerts.map((alert) => alert.textContent?.trim())).toEqual([msg('games.notesTooLong')]);
    expect(description(field)).toContain(msg('games.notesTooLong'));

    await user.type(field, 'g');
    await vi.advanceTimersByTimeAsync(2000);
    expect(screen.getAllByRole('alert')).toEqual(alerts);
    expect(document.body.textContent).not.toContain(msg('games.notesSaved'));
  });

  it('sends nothing past the limit, and saves on the next input once back under it', async () => {
    vi.useFakeTimers();
    const { user } = renderDom(GameNotes, { gameId: 'g1', stored: '' });
    await vi.advanceTimersByTimeAsync(0);
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });
    await user.type(field, 'abc');
    await vi.advanceTimersByTimeAsync(2000);
    expect(vi.mocked(setNotes).mock.calls).toEqual([['g1', 'abc']]);

    await user.type(field, 'def');
    await vi.advanceTimersByTimeAsync(2000);
    field.blur();
    await vi.advanceTimersByTimeAsync(2000);
    expect(vi.mocked(setNotes).mock.calls.every(([, text]) => [...text].length <= 5)).toBe(true);

    field.focus();
    await user.keyboard('{Backspace}{Backspace}');
    await vi.advanceTimersByTimeAsync(2000);
    expect(vi.mocked(setNotes).mock.lastCall).toEqual(['g1', 'abcd']);
  });
});

// The page creates the block again for each game (`{#key}`) and keeps itself mounted: a save that
// runs after the block went (a flush on destroy, a retry of a failed save) still belongs to the game
// the text was typed for, never to the game the page shows now.
describe('GameNotes: a save that outlives its block', () => {
  type Game = { id: string; notes: string } | null;
  const gameA = { id: 'game-a', notes: '' } as Game;
  const gameB = { id: 'game-b', notes: 'B-old' } as Game;

  it('never retries an older failed note over a newer save when leaving the game', async () => {
    vi.useFakeTimers();
    const first = Promise.withResolvers<void>();
    vi.mocked(setNotes).mockReturnValueOnce(first.promise);
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'a');
    await vi.advanceTimersByTimeAsync(1000);
    await user.type(field, 'b');
    field.blur();
    expect(setNotes).toHaveBeenCalledTimes(1);
    first.reject(new Error('disk full'));
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByRole('status').textContent?.trim()).toBe(msg('games.notesSaved'));

    await rerender({ game: gameB });
    await vi.advanceTimersByTimeAsync(0);
    expect(vi.mocked(setNotes).mock.calls).toEqual([['game-a', 'a'], ['game-a', 'ab']]);
  });

  it('shows Saved only after the current text has been saved', async () => {
    vi.useFakeTimers();
    const first = Promise.withResolvers<void>();
    vi.mocked(setNotes).mockReturnValueOnce(first.promise);
    const { user } = renderDom(GameNotesHarness, { game: gameA });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'a');
    await vi.advanceTimersByTimeAsync(1000);
    await user.type(field, 'b');
    first.resolve();
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByRole('status').textContent).not.toContain(msg('games.notesSaved'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(setNotes).toHaveBeenLastCalledWith('game-a', 'ab');
    expect(screen.getByRole('status').textContent?.trim()).toBe(msg('games.notesSaved'));
  });

  it('a failed save retried when the page moves to another game is written to the first game', async () => {
    vi.mocked(setNotes).mockRejectedValueOnce(new Error('typhon:library.save_failed: disk full'));
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'A-txt');
    field.blur();
    await vi.waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());

    await rerender({ game: gameB });
    await vi.waitFor(() => expect(setNotes).toHaveBeenCalledTimes(2));

    expect(vi.mocked(setNotes).mock.calls).toEqual([
      ['game-a', 'A-txt'],
      ['game-a', 'A-txt'],
    ]);
  });

  it('text typed and not yet saved when the page moves on is saved to the game it was typed for', async () => {
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'A-txt');
    await rerender({ game: gameB });

    await vi.waitFor(() => expect(setNotes).toHaveBeenCalled());
    expect(vi.mocked(setNotes).mock.calls).toEqual([['game-a', 'A-txt']]);
  });

  it('text not yet saved when the page leaves the game is saved to that game without an error', async () => {
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA });
    const field = screen.getByRole('textbox', { name: msg('games.notesHeading') });

    await user.type(field, 'A-txt');
    await rerender({ game: null });

    await vi.waitFor(() => expect(setNotes).toHaveBeenCalled());
    expect(vi.mocked(setNotes).mock.calls).toEqual([['game-a', 'A-txt']]);
    await Promise.resolve();
    expect(get(toasts)).toEqual([]);
  });
});

// A parent may also keep the block and hand it the next game in place: what is pending goes to the
// game it was typed for, and the block then edits the next game's own text.
describe('GameNotes: the next game handed in place', () => {
  type Game = { id: string; notes: string } | null;
  const gameA = { id: 'game-a', notes: '' } as Game;
  const gameB = { id: 'game-b', notes: 'B-old' } as Game;
  const field = () => screen.getByRole('textbox', { name: msg('games.notesHeading') }) as HTMLTextAreaElement;

  it('retries a failed save to the first game, then saves what is typed to the next one', async () => {
    vi.mocked(setNotes).mockRejectedValueOnce(new Error('typhon:library.save_failed: disk full'));
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA, keyed: false });
    const area = field();
    await user.type(area, 'A-txt');
    area.blur();
    await vi.waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());

    await rerender({ game: gameB, keyed: false });
    await vi.waitFor(() => expect(setNotes).toHaveBeenCalledTimes(2));

    expect(field()).toBe(area);
    expect(area.value).toBe('B-old');
    expect(screen.queryByRole('alert')).toBeNull();
    await user.clear(area);
    await user.type(area, 'B2');
    area.blur();
    await vi.waitFor(() => expect(setNotes).toHaveBeenCalledTimes(3));

    expect(vi.mocked(setNotes).mock.calls).toEqual([
      ['game-a', 'A-txt'],
      ['game-a', 'A-txt'],
      ['game-b', 'B2'],
    ]);
  });

  it("saves text still being typed to the first game, and shows the next game's own text", async () => {
    vi.useFakeTimers();
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA, keyed: false });
    await vi.advanceTimersByTimeAsync(0);
    const area = field();
    await user.type(area, 'A-txt');

    await rerender({ game: gameB, keyed: false });
    area.blur();
    await vi.advanceTimersByTimeAsync(2000);

    expect(area.value).toBe('B-old');
    expect(vi.mocked(setNotes).mock.calls).toEqual([['game-a', 'A-txt']]);
  });

  it('a retry for the first game that fails again is a toast, not an error under the next game', async () => {
    vi.mocked(setNotes).mockRejectedValueOnce(new Error('disk full')).mockRejectedValueOnce(new Error('disk full'));
    const { user, rerender } = renderDom(GameNotesHarness, { game: gameA, keyed: false });
    const area = field();
    await user.type(area, 'A-txt');
    area.blur();
    await vi.waitFor(() => expect(screen.getByRole('alert')).toBeTruthy());

    await rerender({ game: gameB, keyed: false });

    await vi.waitFor(() => expect(get(toasts).map((item) => item.message)).toEqual([msg('games.notesSaveError')]));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(area.value).toBe('B-old');
    expect(vi.mocked(setNotes).mock.calls.every(([id]) => id === 'game-a')).toBe(true);
  });
});
