import { describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';
import { msg } from '../i18n';
import type { CloudConflict, CloudGameStatus, CloudState, CloudStatus } from '../services/cloudsaves';
import type { LibraryGame } from '../services/library';
import type { Notification } from './notifications';

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn(() => vi.fn()) },
  Call: { ByID: vi.fn() },
  CancellablePromise: class {},
}));
vi.mock('../services/backend', () => ({ inWails: false }));

vi.mock('../services/downloads', () => ({
  cancelDownload: vi.fn(),
  forceStartDownload: vi.fn(),
  listDownloads: vi.fn(),
  moveDownloadDown: vi.fn(),
  moveDownloadUp: vi.fn(),
  pauseDownload: vi.fn(),
  removeDownload: vi.fn(),
  resumeDownload: vi.fn(),
}));

vi.mock('../services/install', () => ({
  listInstallations: vi.fn(),
}));

vi.mock('../services/sources', () => ({
  addSource: vi.fn(),
  addSourceFile: vi.fn(),
  listSources: vi.fn(),
  refreshAllSources: vi.fn(),
  refreshSource: vi.fn(),
  removeSource: vi.fn(),
  setSourceEnabled: vi.fn(),
}));

vi.mock('../services/updates', () => ({
  buildManifest: vi.fn(),
  cancelUpdate: vi.fn(),
  listUpdates: vi.fn(),
  prepareUpdatePlan: vi.fn(),
  repairGame: vi.fn(),
  rollbackUpdate: vi.fn(),
  startUpdate: vi.fn(),
  verifyGame: vi.fn(),
}));

vi.mock('../services/selfupdate', () => ({
  applyUpdate: vi.fn(),
  checkForUpdate: vi.fn(),
  dismissUpdate: vi.fn(),
  downloadUpdate: vi.fn(),
  getOutcome: vi.fn(),
  getStatus: vi.fn(),
  getReleaseNotes: vi.fn(),
  acknowledgeReleaseNotes: vi.fn(),
  emptyReleaseNotes: () => ({ currentVersion: '', unseen: [], history: [] }),
  noRollback: () => ({ available: false, version: '', reason: '', reasonCode: 'selfupdate.rollback_none' }),
}));

// Первый import графа уведомлений идёт через общий сервер трансформации vite и под нагрузкой
// полного прогона упирался в 5 с таймаута теста; на сборе файла таймаута нет.
await import('./notifications');

const READ_KEY = 'typhon.notifications.read';

function makeStorage(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial));
  return {
    getItem: (key: string) => (data.has(key) ? (data.get(key) as string) : null),
    setItem: (key: string, value: string) => {
      data.set(key, value);
    },
    removeItem: (key: string) => {
      data.delete(key);
    },
  };
}

type Storage = ReturnType<typeof makeStorage>;

function status(overrides: Partial<Record<string, unknown>> = {}) {
  return { state: 'idle', currentVersion: '1.0.0', ...overrides };
}

async function load(storage: Storage | undefined) {
  vi.resetModules();
  if (storage) {
    (globalThis as Record<string, unknown>).localStorage = storage;
  } else {
    delete (globalThis as Record<string, unknown>).localStorage;
  }
  const { sources } = await import('./sources');
  const { selfUpdateStatus } = await import('./selfupdate');
  const notifications = await import('./notifications');
  return { sources, selfUpdateStatus, notifications };
}

describe('обновление лаунчера в списке уведомлений', () => {
  it('доступная версия — уведомление первое в списке, id содержит версию', async () => {
    const { sources, selfUpdateStatus, notifications } = await load(makeStorage());
    sources.set([{ id: 's1', name: 'Источник', lastError: 'упал' } as never]);
    selfUpdateStatus.set(status({ state: 'available', availableVersion: '1.2.3' }) as never);

    const items = get(notifications.notifications);
    expect(items[0].id).toBe('launcher-update:1.2.3');
    expect(items[0].text).toContain('1.2.3');
    expect(items[0].route).toBe('settings');
  });

  it('готово к установке — своя запись, не совпадает с записью о доступности', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(status({ state: 'ready', availableVersion: '1.3.0' }) as never);

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('launcher-update'));
    expect(items).toHaveLength(1);
    expect(items[0].id).toBe('launcher-update-ready:1.3.0');
    expect(items[0].text).toContain('готова к установке');
  });

  it('ошибка обновления — своя запись, id отличается от записи о доступности', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(status({ state: 'available', availableVersion: '1.3.0', error: 'dial tcp: connection refused' }) as never);

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('launcher-update'));
    expect(items).toHaveLength(1);
    expect(items[0].id).toMatch(/^launcher-update-error:1\.3\.0:/);
    expect(items[0].id).not.toBe('launcher-update:1.3.0');
    expect(items[0].text).toBe('Не удалось связаться с сервером обновлений. Проверьте интернет.');
  });

  it('несработавший откат бесшовного обновления — словами кода, а не фразой ОС из ошибки', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(
      status({ state: 'ready', availableVersion: '1.3.0', error: 'selfupdate: exited\nrename C:\\x: Access is denied.', errorCode: 'handoff_undo_failed' }) as never,
    );

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('launcher-update'));
    expect(items).toHaveLength(1);
    expect(items[0].id).toMatch(/^launcher-update-error:1\.3\.0:/);
    const { msg } = await import('../i18n');
    expect(items[0].text).toContain(msg('state.selfupdateHandoffUndoFailed'));
  });

  it('состояние failed без текста ошибки даёт запись с запасным текстом', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(status({ state: 'failed' }) as never);

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('launcher-update'));
    expect(items).toHaveLength(1);
    expect(items[0].text).toBe('Не удалось проверить обновления');
  });

  it('без ошибки, доступности и готовности — записи нет', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(status({ state: 'checking' }) as never);

    expect(get(notifications.notifications).some((n) => n.id.startsWith('launcher-update'))).toBe(false);
  });
});

describe('заявки в друзья', () => {
  function request(id: string) {
    return { id, username: id, displayName: id, avatarUrl: '', createdAt: '', mutualCount: 0, commonCount: 0 };
  }

  it('входящие заявки дают уведомление с маршрутом friends', async () => {
    const { notifications } = await load(makeStorage());
    const { friendsPage } = await import('./social');
    friendsPage.set({ friends: [], incoming: [request('a'), request('b')], outgoing: [] });

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('friends:'));
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ id: 'friends:incoming:2', route: 'friends', terminal: false });
  });

  it('прочитанное уведомление возвращается, когда заявок стало больше', async () => {
    const { notifications } = await load(makeStorage());
    const { friendsPage } = await import('./social');
    friendsPage.set({ friends: [], incoming: [request('a')], outgoing: [] });
    notifications.markAllRead();
    expect(get(notifications.notifications).some((n) => n.id.startsWith('friends:'))).toBe(false);

    friendsPage.set({ friends: [], incoming: [request('a'), request('b')], outgoing: [] });

    const items = get(notifications.notifications).filter((n) => n.id.startsWith('friends:'));
    expect(items).toHaveLength(1);
    expect(items[0].id).toBe('friends:incoming:2');
  });

  it('прочитанное уведомление не возвращается, когда заявок стало меньше', async () => {
    const { notifications } = await load(makeStorage());
    const { friendsPage } = await import('./social');
    friendsPage.set({ friends: [], incoming: [request('a'), request('b'), request('c')], outgoing: [] });
    notifications.markAllRead();

    friendsPage.set({ friends: [], incoming: [request('a'), request('b')], outgoing: [] });

    expect(get(notifications.notifications).some((n) => n.id.startsWith('friends:'))).toBe(false);
  });

  it('без входящих заявок уведомления нет', async () => {
    const { notifications } = await load(makeStorage());
    expect(get(notifications.notifications).some((n) => n.id.startsWith('friends:'))).toBe(false);
  });
});

describe('markAllRead', () => {
  it('убирает все текущие уведомления из списка', async () => {
    const { sources, notifications } = await load(makeStorage());
    sources.set([
      { id: 's1', name: 'A', lastError: 'x' } as never,
      { id: 's2', name: 'B', lastError: 'y' } as never,
    ]);
    expect(get(notifications.notifications)).toHaveLength(2);

    notifications.markAllRead();

    expect(get(notifications.notifications)).toHaveLength(0);
  });

  it('после markAllRead новое уведомление с другим id появляется', async () => {
    const { sources, notifications } = await load(makeStorage());
    sources.set([{ id: 's1', name: 'A', lastError: 'x' } as never]);
    notifications.markAllRead();
    expect(get(notifications.notifications)).toHaveLength(0);

    sources.set([
      { id: 's1', name: 'A', lastError: 'x' } as never,
      { id: 's2', name: 'B', lastError: 'y' } as never,
    ]);

    const items = get(notifications.notifications);
    expect(items).toHaveLength(1);
    expect(items[0].id).toMatch(/^source:s2:/);
  });

  it('прочитанная ошибка источника снова показывается, когда текст ошибки изменился', async () => {
    const { sources, notifications } = await load(makeStorage());
    sources.set([{ id: 's1', name: 'A', lastError: 'таймаут' } as never]);
    notifications.markAllRead();
    expect(get(notifications.notifications)).toHaveLength(0);

    sources.set([{ id: 's1', name: 'A', lastError: 'typhon:sources.feed_bad_status: сервер вернул статус 401' } as never]);

    const items = get(notifications.notifications);
    expect(items).toHaveLength(1);
    expect(items[0].text).toBe('Сервер источника вернул ошибку HTTP 401');
  });

  it('прочитанная ошибка обновления игры снова показывается, когда причина сбоя изменилась', async () => {
    const { notifications } = await load(makeStorage());
    const { updates } = await import('./updates');
    updates.set([{ gameId: 'g1', title: 'Игра', error: 'нет места' } as never]);
    notifications.markAllRead();
    expect(get(notifications.notifications)).toHaveLength(0);

    updates.set([{ gameId: 'g1', title: 'Игра', error: 'typhon:updates.download_failed: скачивание оборвалось' } as never]);

    const items = get(notifications.notifications);
    expect(items).toHaveLength(1);
    expect(items[0].text).toContain('не удалось скачать данные обновления');
  });

  it('прочитанное для версии X уведомление о лаунчере снова показывается для версии Y', async () => {
    const { selfUpdateStatus, notifications } = await load(makeStorage());
    selfUpdateStatus.set(status({ state: 'available', availableVersion: '1.0.1' }) as never);
    notifications.markAllRead();
    expect(get(notifications.notifications)).toHaveLength(0);

    selfUpdateStatus.set(status({ state: 'available', availableVersion: '1.0.2' }) as never);

    const items = get(notifications.notifications);
    expect(items).toHaveLength(1);
    expect(items[0].id).toBe('launcher-update:1.0.2');
  });
});

describe('прочитанные id и localStorage', () => {
  it('keeps a read source error across a restart and a failed first list until the source recovers', async () => {
    const storage = makeStorage();
    const source = { id: 's1', name: 'A', lastError: 'offline' } as never;
    const first = await load(storage);
    first.sources.set([source]);
    first.notifications.markAllRead();

    const next = await load(storage);
    const { initSources, reloadSources } = await import('./sources');
    const { listSources } = await import('../services/sources');
    vi.mocked(listSources).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([source]);
    const dispose = await initSources();
    expect(await reloadSources()).toBe(true);
    expect(get(next.notifications.notifications)).toEqual([]);
    next.sources.set([]);
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual([]);
    next.sources.set([source]);
    expect(get(next.notifications.notifications)).toHaveLength(1);
    dispose();
  });

  it('cleans up stale source reads as soon as a complete empty list arrives', async () => {
    const storage = makeStorage({ [READ_KEY]: JSON.stringify(['source:s1:f196s']) });
    await load(storage);
    const { initSources } = await import('./sources');
    const { listSources } = await import('../services/sources');
    vi.mocked(listSources).mockResolvedValueOnce([]);
    const dispose = await initSources();
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual([]);
    dispose();
  });

  it('вычищаются, когда уведомление исчезает из живого списка', async () => {
    const storage = makeStorage();
    const { sources, notifications } = await load(storage);
    (await import('./sources')).sourcesLoaded.set(true);
    sources.set([{ id: 's1', name: 'A', lastError: 'x' } as never]);
    notifications.markAllRead();
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toHaveLength(1);

    sources.set([]);

    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual([]);
  });

  it('битый JSON в localStorage не роняет модуль и считается «ничего не прочитано»', async () => {
    const storage = makeStorage({ [READ_KEY]: '{ не json' });
    const { sources, notifications } = await load(storage);
    sources.set([{ id: 's1', name: 'A', lastError: 'x' } as never]);

    expect(get(notifications.notifications)).toHaveLength(1);
  });

  it('отсутствие localStorage не роняет модуль', async () => {
    const { sources, notifications } = await load(undefined);
    sources.set([{ id: 's1', name: 'A', lastError: 'x' } as never]);

    expect(() => notifications.markAllRead()).not.toThrow();
    expect(get(notifications.notifications)).toHaveLength(0);
  });
});


it('retranslates live notifications without resurrecting read errors', async () => {
  const { sources, selfUpdateStatus, notifications } = await load(makeStorage());
  const { applyLanguage } = await import('../i18n');
  sources.set([{ id: 's1', name: 'User source', lastError: 'typhon:sources.feed_invalid_json: подробности' } as never]);
  selfUpdateStatus.set(status({ state: 'failed' }) as never);
  const stop = notifications.notifications.subscribe(() => {});
  try {
    const ids = get(notifications.notifications).map((item) => item.id);
    applyLanguage('en');
    const english = get(notifications.notifications);
    expect(english.map((item) => item.id)).toEqual(ids);
    expect(english.map((item) => item.text).join(' ')).not.toMatch(/[А-Яа-яЁё]|typhon:/);
    expect(english.find((item) => item.id.startsWith('source:'))?.text).toBe('The feed is not valid JSON');
    notifications.markAllRead();
    applyLanguage('ru');
    expect(get(notifications.notifications)).toEqual([]);
  } finally { stop(); applyLanguage('ru'); }
});

describe('ответы поддержки в списке уведомлений', () => {
  it('непрочитанные ответы дают запись, которая ведёт в раздел поддержки', async () => {
    const { notifications } = await load(makeStorage());
    const { unreadReplies } = await import('./support');
    unreadReplies.set(2);

    const items = get(notifications.notifications).filter((item) => item.route === 'support');
    expect(items).toHaveLength(1);
    expect(items[0].id).toBe('support-unread:2');
    expect(items[0].text).toBe('Новых ответов: 2');
  });

  it('без непрочитанных ответов записи нет', async () => {
    const { notifications } = await load(makeStorage());
    const { unreadReplies } = await import('./support');
    unreadReplies.set(0);

    expect(get(notifications.notifications).filter((item) => item.route === 'support')).toEqual([]);
  });

  it('прочитанная запись возвращается, когда ответов стало больше', async () => {
    const { notifications } = await load(makeStorage());
    const { unreadReplies } = await import('./support');
    unreadReplies.set(1);
    notifications.markAllRead();
    expect(get(notifications.notifications).filter((item) => item.route === 'support')).toEqual([]);

    unreadReplies.set(2);
    expect(get(notifications.notifications).filter((item) => item.route === 'support')).toHaveLength(1);
  });
});

describe('раздачи отслеживаемых игр в списке уведомлений', () => {
  const alert = {
    id: 'a1',
    gameId: 'g1',
    title: 'Игра',
    releaseId: 'r1',
    releaseTitle: 'Игра v1.2',
    version: '1.2',
    sourceId: 's1',
    at: '2026-01-01T00:00:00Z',
  };

  it('алерт даёт уведомление, ведущее на страницу игры', async () => {
    const { notifications } = await load(makeStorage());
    const { watchAlerts } = await import('./watchlist');
    watchAlerts.set([alert as never]);

    const item = get(notifications.notifications).find((n) => n.id === 'watch:a1');
    expect(item?.title).toBe('Появилась раздача');
    expect(item?.text).toBe('Игра — Игра v1.2');
    expect(item?.route).toBe('game');
    expect(item?.params).toEqual({ id: 'g1' });
  });

  it('прочитанный алерт не вычищается из localStorage, пока список алертов не загружен', async () => {
    const storage = makeStorage({ [READ_KEY]: JSON.stringify(['watch:a1', 'source:gone']) });
    const { sources, notifications } = await load(storage);
    const { watchAlerts, watchAlertsLoaded } = await import('./watchlist');
    sources.set([]);
    (await import('./sources')).sourcesLoaded.set(true);

    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual(['watch:a1']);

    watchAlertsLoaded.set(true);
    watchAlerts.set([alert as never]);
    expect(get(notifications.notifications).find((n) => n.id === 'watch:a1')).toBeUndefined();

    watchAlerts.set([]);
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual([]);
  });
});

describe('конфликты сохранений в списке уведомлений', () => {
  const copies = (local: string, remote: string) => ({
    localDigest: local,
    localUpdatedAt: '2026-11-10T10:00:00Z',
    localSize: 10,
    remoteDigest: remote,
    remoteUpdatedAt: '2026-11-11T10:00:00Z',
    remoteSize: 20,
    remoteDevice: 'DESK',
  });
  const game = (gameId: string, state: CloudState, conflict?: CloudConflict): CloudGameStatus => ({ gameId, state, code: '', message: '', at: '', syncedAt: '', conflict });
  const cloud = (...games: CloudGameStatus[]): CloudStatus => ({ enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games });
  const conflicts = (list: Notification[]) => list.filter((n) => n.id.startsWith('cloud-conflict:'));

  async function setup(storage = makeStorage(), libraryReady = true) {
    const { notifications } = await load(storage);
    const cloudsaves = await import('./cloudsaves');
    const library = await import('./library');
    library.libraryGames.set([{ id: 'g1', title: 'Hades' } as LibraryGame, { id: 'g2', title: 'Celeste' } as LibraryGame]);
    if (libraryReady) library.libraryLoaded.set(true);
    return { notifications, cloudsaves, library, storage };
  }

  it('каждый неулаженный конфликт — запись с названием игры, и она открывает диалог конфликта', async () => {
    const { notifications, cloudsaves } = await setup();
    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b')), game('g2', 'synced')));

    const [item, ...rest] = conflicts(get(notifications.notifications));
    expect(rest).toEqual([]);
    expect(item).toMatchObject({ id: 'cloud-conflict:g1:a:b', title: 'Hades', text: msg('ui.notifCloudConflict'), route: 'game', params: { id: 'g1' } });

    item.onOpen?.();
    expect(get(cloudsaves.cloudConflictTarget)).toEqual({ gameId: 'g1', title: 'Hades' });
  });

  it('прочитанный конфликт снова непрочитан, когда у игры новый конфликт с другими копиями', async () => {
    const { notifications, cloudsaves } = await setup();
    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));
    notifications.markAllRead();
    expect(conflicts(get(notifications.notifications))).toEqual([]);

    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));
    expect(conflicts(get(notifications.notifications))).toEqual([]);

    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('c', 'b'))));
    expect(conflicts(get(notifications.notifications)).map((n) => n.id)).toEqual(['cloud-conflict:g1:c:b']);
  });

  it('уходит, как только выбор применён, и когда игра вышла из конфликта', async () => {
    const { notifications, cloudsaves } = await setup();
    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b')), game('g2', 'conflict', copies('c', 'd'))));
    expect(conflicts(get(notifications.notifications)).map((n) => n.title)).toEqual(['Hades', 'Celeste']);

    cloudsaves.openCloudConflict('g1');
    const target = get(cloudsaves.cloudConflictTarget);
    if (!target) throw new Error('the dialog did not open');
    cloudsaves.finishCloudConflict(target);
    expect(conflicts(get(notifications.notifications)).map((n) => n.title)).toEqual(['Celeste']);

    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b')), game('g2', 'synced')));
    expect(conflicts(get(notifications.notifications))).toEqual([]);
  });

  it('пока облачные сохранения выключены или вход в облако не выполнен, конфликта в списке нет', async () => {
    const { notifications, cloudsaves } = await setup();
    cloudsaves.cloudStatus.set({ ...cloud(game('g1', 'conflict', copies('a', 'b'))), enabled: false });
    expect(conflicts(get(notifications.notifications))).toEqual([]);

    cloudsaves.cloudStatus.set({ ...cloud(game('g1', 'conflict', copies('a', 'b'))), signedIn: false });
    expect(conflicts(get(notifications.notifications))).toEqual([]);

    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));
    expect(conflicts(get(notifications.notifications)).map((n) => n.title)).toEqual(['Hades']);
  });

  for (const [what, off] of [
    ['облачные сохранения выключили и включили', { enabled: false }],
    ['вышли из аккаунта и вошли снова', { signedIn: false }],
  ] as const) {
    it(`прочитанный конфликт остаётся прочитанным, когда ${what}`, async () => {
      const { notifications, cloudsaves, storage } = await setup();
      cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));
      notifications.markAllRead();

      cloudsaves.cloudStatus.set({ ...cloud(game('g1', 'conflict', copies('a', 'b'))), ...off });
      expect(JSON.parse(storage.getItem(READ_KEY) as string)).toContain('cloud-conflict:g1:a:b');
      cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));

      expect(conflicts(get(notifications.notifications))).toEqual([]);
    });
  }

  it('игры, которой нет в библиотеке, в списке нет: диалогу нечего открыть', async () => {
    const { notifications, cloudsaves } = await setup();
    cloudsaves.cloudStatus.set(cloud(game('g9', 'conflict', copies('a', 'b'))));

    expect(conflicts(get(notifications.notifications))).toEqual([]);
  });

  it('прочитанный конфликт не вычищается, пока не загружены статус облака и библиотека', async () => {
    const storage = makeStorage({ [READ_KEY]: JSON.stringify(['cloud-conflict:g1:a:b', 'source:gone']) });
    const { notifications, cloudsaves, library } = await setup(storage, false);
    (await import('./sources')).sourcesLoaded.set(true);
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual(['cloud-conflict:g1:a:b']);

    cloudsaves.cloudStatus.set(cloud());
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual(['cloud-conflict:g1:a:b']);

    library.libraryLoaded.set(true);
    cloudsaves.cloudStatus.set(cloud(game('g1', 'conflict', copies('a', 'b'))));
    expect(conflicts(get(notifications.notifications))).toEqual([]);

    cloudsaves.cloudStatus.set(cloud(game('g1', 'synced')));
    expect(JSON.parse(storage.getItem(READ_KEY) as string)).toEqual([]);
  });
});
