import { describe, it, expect, beforeAll, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';

const { handlers, toast } = vi.hoisted(() => ({
  handlers: new Map<string, (event: { data: unknown }) => void>(),
  toast: vi.fn(),
}));

vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('./toasts', () => ({ toast }));
vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: (name: string, handler: (event: { data: unknown }) => void) => {
      handlers.set(name, handler);
      return () => handlers.delete(name);
    },
  },
}));

const { applyDegraded, degraded, initDegradedNotices } = await import('./degraded');
const { locale } = await import('../i18n');

describe('applyDegraded', () => {
  beforeEach(() => degraded.set({}));

  it('уведомляет один раз на подсистему, пока она не восстановится', () => {
    expect(applyDegraded('download:degraded', { degraded: true, message: 'disk full' })).toBe(true);
    expect(applyDegraded('download:degraded', { degraded: true, message: 'disk full' })).toBe(false);
    expect(get(degraded)).toEqual({ 'download:degraded': 'disk full' });
  });

  it('уведомляет о каждой подсистеме отдельно', () => {
    expect(applyDegraded('download:degraded', { degraded: true, message: 'a' })).toBe(true);
    expect(applyDegraded('update:degraded', { degraded: true, message: 'b' })).toBe(true);
    expect(get(degraded)).toEqual({ 'download:degraded': 'a', 'update:degraded': 'b' });
  });

  it('снимает запись при восстановлении и уведомляет снова после него', () => {
    applyDegraded('move:degraded', { degraded: true, message: 'a' });
    expect(applyDegraded('move:degraded', { degraded: false, message: '' })).toBe(false);
    expect(get(degraded)).toEqual({});
    expect(applyDegraded('move:degraded', { degraded: true, message: 'a' })).toBe(true);
  });
});

it('removes every notice listener when the window closes', () => {
  const stop = initDegradedNotices();
  expect(handlers.has('download:degraded')).toBe(true);
  stop();
  expect(handlers.size).toBe(0);
});

describe('the degraded toast', () => {
  beforeAll(() => initDegradedNotices());
  beforeEach(() => {
    degraded.set({});
    toast.mockClear();
  });
  afterEach(() => locale.set('ru'));

  function send(name: string, data: unknown) {
    const handler = handlers.get(name);
    if (!handler) throw new Error(`nothing listens to ${name}`);
    handler({ data });
  }

  it.each([
    [
      'ru',
      'download.state_unread',
      'Не удалось прочитать список загрузок. Чтобы не затереть файл, лаунчер не сохраняет изменения в загрузках до перезапуска.',
    ],
    [
      'ru',
      'download.save_failed',
      'Не удалось сохранить список загрузок: open downloads.json: no space left on device. Пока запись не пройдёт, изменения в загрузках не сохраняются.',
    ],
    [
      'en',
      'download.state_unread',
      'Could not read the list of downloads. So as not to overwrite the file, the launcher saves no changes to downloads until it restarts.',
    ],
    [
      'en',
      'download.save_failed',
      'Could not save the list of downloads: open downloads.json: no space left on device. Until a save goes through, changes to downloads are not kept.',
    ],
  ] as const)('in %s words %s by its code, with the cause only where the player can act on it', (language, code, words) => {
    locale.set(language);
    send('download:degraded', { degraded: true, message: 'open downloads.json: no space left on device', code });
    expect(toast).toHaveBeenCalledTimes(1);
    expect(toast).toHaveBeenCalledWith(words, 'danger');
  });

  it.each([
    ['without a code', { degraded: true, message: 'disk full' }],
    ['with an empty code', { degraded: true, message: 'disk full', code: '' }],
    ['with a code it has no words for', { degraded: true, message: 'disk full', code: 'library.state_unreadable' }],
  ])('shows the cause as before for a payload %s', (_, payload) => {
    send('update:degraded', payload);
    expect(toast).toHaveBeenCalledWith('Не удалось сохранить состояние на диск: disk full', 'danger');
  });

  it('keeps the technical cause in the store for a coded payload', () => {
    send('download:degraded', { degraded: true, message: 'mkdir: not a directory', code: 'download.save_failed' });
    expect(get(degraded)).toEqual({ 'download:degraded': 'mkdir: not a directory' });
  });
});
