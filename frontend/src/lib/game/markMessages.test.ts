import { describe, expect, it } from 'vitest';
import { msg } from '../i18n';
import { lateMarkError, markError } from './markMessages';

describe('markError', () => {
  it('says the favourites limit for its code', () => {
    expect(markError(new Error('typhon:library.too_many_favorites: favorites limit reached'), 'запасной текст')).toBe('Не больше 6 любимых игр');
  });

  it('reads the code, not the prose: a renamed message changes nothing', () => {
    expect(markError(new Error('typhon:library.too_many_favorites: достигнут лимит избранного'), 'запасной текст')).toBe(msg('games.markFavoritesLimit'));
    expect(markError(new Error('favorites limit reached'), 'запасной текст')).toBe('запасной текст');
  });

  // The toast is the only place that says what failed: a clause of the library follows the action.
  it('says a library clause after the action', () => {
    const action = msg('games.errorFavoriteFailed');
    expect(markError(new Error('typhon:library.game_not_found: gone'), action)).toBe(msg('common.failedReason', { action, reason: msg('library.game_not_found') }));
  });

  it("says another domain's sentence alone", () => {
    expect(markError(new Error('typhon:wrappers.running: busy'), 'запасной текст')).toBe(msg('wrappers.running'));
  });

  it('falls back for a code without text', () => {
    expect(markError(new Error('typhon:library.no_such_code_here: boom'), 'запасной текст')).toBe('запасной текст');
  });

  it('falls back for an unrecognized error', () => {
    expect(markError(new Error('something else'), 'запасной текст')).toBe('запасной текст');
  });

  it('falls back for a non-Error value', () => {
    expect(markError('boom', 'запасной текст')).toBe('запасной текст');
  });
});

describe('lateMarkError', () => {
  const action = () => msg('games.favoriteAddFailedFor', { title: 'Okami' });

  it('says the favourites limit after the action that names the game', () => {
    expect(lateMarkError(new Error('typhon:library.too_many_favorites: limit'), action())).toBe(
      msg('common.failedReasonSentence', { action: action(), reason: msg('games.markFavoritesLimit') }),
    );
  });

  it('says any other reason after it, and the action alone for no code', () => {
    expect(lateMarkError(new Error('typhon:library.game_not_found: gone'), action())).toBe(
      msg('common.failedReason', { action: action(), reason: msg('library.game_not_found') }),
    );
    expect(lateMarkError(new Error('boom'), action())).toBe(action());
  });
});
