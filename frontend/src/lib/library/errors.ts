import { errorCode, hasMessage, msg, type MessageKey } from '../i18n';

export function libraryErrorText(err: unknown, fallback: string): string {
  const code = errorCode(err);
  return hasMessage(code) ? msg(code) : fallback;
}

// The emulator reasons that are whole sentences (they say what to do); the rest of these domains'
// are reasons that do not say what failed. errors.test.ts holds this list to the Russian words.
const SENTENCES = new Set([
  'emulators.already_running',
  'emulators.bios_dir_unknown',
  'emulators.bios_missing',
  'emulators.pkg_installing',
  'emulators.pkg_invalid',
]);

// The domains whose Go reasons are clauses: the library and the emulators, and the settings, the
// screenshots, the overlay, the achievements and the external-library import, whose every reason
// names only what is wrong.
const CLAUSE_DOMAINS = /^(library|emulators|settings|screenshots|overlay|achievements|extlib)\./;

/** Whether Go's reason for a code is a clause, which alone does not say what failed. */
export function isClauseCode(code: string): boolean {
  return CLAUSE_DOMAINS.test(code) && !SENTENCES.has(code);
}

const same = (a: string, b: string) => a.trim().replace(/\.$/, '').toLocaleLowerCase() === b.trim().replace(/\.$/, '').toLocaleLowerCase();

// Words that read on after a colon: they open lower-case and hold no colon and no sentence end of their own.
export const readsOn = (reason: string) => /^\p{Ll}/u.test(reason) && !reason.includes(':') && !/[.!?]\s/.test(reason.trim());

// Go's words for these codes only say again what the listed actions say ("не удалось запустить игру" after
// "Не удалось запустить «Okami»"): after one of them the action is said alone. A table rather than a
// comparison of words: "Could not start the game" says "Could not launch "Okami"" again with no word in
// common, and a reason that shares words with its action may still say why. errors.composed.test.ts finds
// the pairs that need a row.
const RESTATES: Record<string, readonly MessageKey[]> = {
  'library.launch_failed': ['games.errorPlayFailed', 'games.errorPlayFailedFor', 'bp.game.launchFailed'],
  'settings.library_create_failed': ['modals.librarySetupCreateFailed'],
  'watchlist.save_failed': ['games.watchFailed', 'games.watchFailedFor', 'games.unwatchFailed', 'games.unwatchFailedFor'],
};

// An action's words in the current language, with any placeholder standing for whatever was put in it.
function pattern(key: MessageKey): RegExp {
  const words = msg(key).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`^${words.replace(/\\\{\w+\\\}/g, '.+')}$`, 'su');
}

/** Whether Go's words for `code` only say `action` again (the table above). */
export function restates(code: string, action: string): boolean {
  return (RESTATES[code] ?? []).some((key) => pattern(key).test(action.trim()));
}

/** Go's words for a code are a clause, lower case in Russian: said alone or after a full stop they open a sentence. */
export function sentence(words: string): string {
  return words.charAt(0).toLocaleUpperCase() + words.slice(1);
}

/** `reason` said after `action` by the rule `actionErrorText` gives a clause (also for a row named before its reason). */
export function composed(action: string, reason: string): string {
  if (same(reason, action)) return action;
  if (readsOn(reason)) return msg('common.failedReason', { action: action.replace(/\.$/, ''), reason });
  return msg('common.failedReasonSentence', { action: action.replace(/\.$/, ''), reason: sentence(reason) });
}

/**
 * A failure of `action` in words, by code: a sentence code alone, and a code with no words falls to
 * the action. A clause code's reason is said after the action in the form its words in the current
 * language take: after a colon when they open lower-case and hold no colon or sentence end of their
 * own ("{action}: {reason}"), else as their own sentence ("{action}. {Reason}"); a reason that says
 * what the action says is said once.
 */
export function actionErrorText(err: unknown, action: string): string {
  const code = errorCode(err);
  if (!hasMessage(code) || restates(code, action)) return action;
  const reason = msg(code);
  if (!isClauseCode(code)) return reason;
  return composed(action, reason);
}

/**
 * A failure that arrives after its dialog is gone, in words that name its target: the action (one
 * that names the emulator or the game) is always said, followed by any code's reason in the form
 * `actionErrorText` gives a clause, a whole sentence included; a code with no words falls to the
 * action.
 */
export function lateErrorText(err: unknown, action: string): string {
  const code = errorCode(err);
  return hasMessage(code) && !restates(code, action) ? composed(action, msg(code)) : action;
}

/**
 * A late failure of an action on one game: the action names the game when its title is known, else the
 * plain action is said (never a name left empty); the reason follows as `lateErrorText` says it.
 */
export function lateGameErrorText(err: unknown, title: string | null | undefined, forKey: MessageKey, plainKey: MessageKey): string {
  const name = title?.trim();
  return lateErrorText(err, name ? msg(forKey, { title: name }) : msg(plainKey));
}
