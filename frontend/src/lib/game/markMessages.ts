import { errorCode, msg } from '../i18n';
import { actionErrorText, composed, lateErrorText } from '../library/errors';

const LIMIT = 'library.too_many_favorites';

/** A failed mark said where it was asked for: the favourites limit in its own sentence, any other code as `actionErrorText` says it after `action`. */
export function markError(err: unknown, action: string): string {
  return errorCode(err) === LIMIT ? msg('games.markFavoritesLimit') : actionErrorText(err, action);
}

/** A failed mark said after the menu that asked has closed: `action` names the game and comes first, the limit's sentence too. */
export function lateMarkError(err: unknown, action: string): string {
  return errorCode(err) === LIMIT ? composed(action, msg('games.markFavoritesLimit')) : lateErrorText(err, action);
}
