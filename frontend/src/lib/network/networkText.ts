import { errorCode, hasMessage, msg } from '../i18n';
import { REASONS } from '../install/installErrors';
import { actionErrorText } from '../library/errors';
import type { NetworkState } from '../services/network';

function capitalized(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function rawCodeText(code: string): string {
  const key = REASONS[code];
  if (key) return msg(key);
  if (code.startsWith('settings.') && hasMessage(code)) return msg(code);
  return '';
}

export function networkCodeText(code: string): string {
  const text = rawCodeText(code);
  return text ? capitalized(text) : '';
}

export function networkErrorText(err: unknown, fallback: string = msg('settings.networkFallbackError')): string {
  return networkCodeText(errorCode(err)) || fallback;
}

/**
 * A failed network action said in a toast or after an apply: the download table's words alone (they say
 * what failed, or are sentences), any other worded code by `actionErrorText` (Go's settings clause after
 * the action); a code with no words falls to the action.
 */
export function networkActionErrorText(err: unknown, action: string): string {
  const key = REASONS[errorCode(err)];
  return key ? capitalized(msg(key)) : actionErrorText(err, action);
}

export function networkReasonText(state: NetworkState): string {
  return networkCodeText(state.code);
}

export function networkWarningText(state: NetworkState | null): string {
  return state && state.state === 'ok' && state.warning ? networkCodeText(state.warning) : '';
}

export function networkChecking(state: NetworkState | null): boolean {
  return state !== null && state.state === 'down' && state.code === 'download.network_checking';
}

export function networkIsDown(state: NetworkState | null): boolean {
  return state !== null && state.mode !== 'direct' && state.state === 'down' && !networkChecking(state);
}

export function networkDownTitle(state: NetworkState): string {
  return state.mode === 'proxy' ? msg('ui.networkBannerProxy') : msg('ui.networkBannerInterface');
}
