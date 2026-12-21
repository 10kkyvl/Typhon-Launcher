import * as AppEvents from '../../../bindings/events';
import { writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { inWails } from '../services/backend';
import { msg, type MessageKey } from '../i18n';
import { toast } from './toasts';

export interface DegradedStatus {
  degraded: boolean;
  message: string;
  // An older Go sends no code; an uncoded failure sends ''.
  code?: string;
}

const NOTICES: Record<string, MessageKey> = {
  'download.state_unread': 'state.downloadsListUnread',
  'download.save_failed': 'state.downloadsListSaveFailed',
};

// A code with words says what the launcher does about it. A failed save keeps its
// cause in the words (a full disk, a folder that cannot be written): the player
// can act on it. An unread list does not: its cause is a parse error.
function noticeText(status: DegradedStatus): string {
  const key = status.code && Object.hasOwn(NOTICES, status.code) ? NOTICES[status.code] : 'state.stateSaveFailed';
  return msg(key, { message: status.message });
}

// Каждая подсистема сообщает о неудачной записи своего состояния отдельным
// событием: бэкенд откатывает память и остаётся жить, а пользователь узнаёт
// об этом только отсюда.
const EVENTS = [
  AppEvents.DownloadDegraded,
  AppEvents.UpdateDegraded,
  AppEvents.SourceDegraded,
  AppEvents.PlaylogDegraded,
  AppEvents.MoveDegraded,
] as const;

export type DegradedEvent = (typeof EVENTS)[number];

export const degraded = writable<Record<string, string>>({});

// Событие приходит на каждую неудачную запись, а не только на смену
// состояния: при заполненном диске это поток. Тост показывается один раз на
// подсистему, пока она не восстановится.
export function applyDegraded(name: DegradedEvent, status: DegradedStatus): boolean {
  let notify = false;
  degraded.update((current) => {
    const wasDegraded = name in current;
    if (!status.degraded) {
      if (!wasDegraded) return current;
      const next = { ...current };
      delete next[name];
      return next;
    }
    notify = !wasDegraded;
    return { ...current, [name]: status.message };
  });
  return notify;
}

export function initDegradedNotices() {
  if (!inWails) return () => {};
  const offs = EVENTS.map((name) =>
    Events.On(name, (event) => {
      const status = event.data;
      if (!status) return;
      if (applyDegraded(name, status)) {
        toast(noticeText(status), 'danger');
      }
    }),
  );
  return () => {
    for (const off of offs) off();
  };
}
