import { ru, type MessageKey } from './catalog/ru';

const CODE = /typhon:([a-z0-9_]+(?:\.[a-z0-9_]+)*)/;

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err ?? '');
}

export function errorCode(err: unknown): string {
  return CODE.exec(messageOf(err))?.[1] ?? '';
}

/** All codes in Go's wrapping and errors.Join order, including later lines. */
export function errorCodes(err: unknown): string[] {
  return Array.from(messageOf(err).matchAll(new RegExp(CODE, 'g')), (match) => match[1]);
}

/** What Go put after the first code, as it is, to the end of its line (an error joined to it starts on the next); '' when none. */
export function errorDetail(err: unknown): string {
  const raw = messageOf(err);
  const found = CODE.exec(raw);
  if (!found) return '';
  const rest = raw.slice(found.index + found[0].length);
  return rest.startsWith(': ') ? rest.slice(2).split('\n')[0] : '';
}

export function hasMessage(key: string): key is MessageKey {
  return Object.prototype.hasOwnProperty.call(ru, key);
}
