import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';
import type { Download } from '../services/downloads';

const handlers: Record<string, (event: { data: unknown }) => void> = {};

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: (event: { data: unknown }) => void) => {
      handlers[name] = cb;
      return () => {
        if (handlers[name] === cb) delete handlers[name];
      };
    }),
  },
}));

const backend = vi.hoisted(() => ({ inWails: true }));
vi.mock('../services/backend', () => backend);
vi.mock('../install/installErrors', () => ({ installErrorText: vi.fn((err: unknown) => String(err)) }));
vi.mock('../i18n', () => ({ msg: vi.fn((key: string) => key) }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));
vi.mock('../services/downloads', () => ({ listDownloads: vi.fn() }));

function makeDownload(id: string): Download {
  return { id, name: id, status: 'queued', files: [], origin: {} } as unknown as Download;
}

function deferred<T>() {
  let resolve: (value: T) => void = () => {};
  let reject: (err: unknown) => void = () => {};
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

async function fresh() {
  vi.resetModules();
  for (const key of Object.keys(handlers)) delete handlers[key];
  const services = await import('../services/downloads');
  const store = await import('./downloads');
  return { store, list: vi.mocked(services.listDownloads).mockReset() };
}

beforeEach(() => {
  vi.clearAllMocks();
  backend.inWails = true;
});

describe('the downloads list’s first read', () => {
  it('releases all event listeners when the window closes', async () => {
    const { store, list } = await fresh();
    list.mockResolvedValueOnce([]);
    const dispose = await store.initDownloads();
    expect(Object.keys(handlers).length).toBeGreaterThan(0);
    dispose();
    expect(Object.keys(handlers)).toHaveLength(0);
  });

  it('drops a stale snapshot and its listeners as soon as the window closes', async () => {
    const { store, list } = await fresh();
    const pending = deferred<Download[]>();
    list.mockReturnValueOnce(pending.promise).mockResolvedValueOnce([makeDownload('new')]);
    const window = new AbortController();
    const old = store.initDownloads(window.signal);
    expect(Object.keys(handlers).length).toBeGreaterThan(0);
    window.abort();
    expect(Object.keys(handlers)).toHaveLength(0);
    const dispose = await store.initDownloads();
    pending.resolve([makeDownload('stale')]);
    (await old)();
    expect(get(store.downloads).map((item) => item.id)).toEqual(['new']);
    expect(Object.keys(handlers).length).toBeGreaterThan(0);
    dispose();
  });

  it('counts as loaded only once the first list has arrived', async () => {
    const { store, list } = await fresh();
    const first = deferred<Download[]>();
    list.mockReturnValueOnce(first.promise);

    const init = store.initDownloads();
    expect(get(store.downloadsLoaded)).toBe(false);
    expect(get(store.downloadsLoadError)).toBeNull();

    first.resolve([makeDownload('a')]);
    await init;
    expect(get(store.downloadsLoaded)).toBe(true);
    expect(get(store.downloadsLoadError)).toBeNull();
    expect(get(store.downloads).map((d) => d.id)).toEqual(['a']);
  });

  it('a failed first read is kept as state, not thrown: not loaded, the error kept', async () => {
    const { store, list } = await fresh();
    const failure = new Error('typhon:download.state_unread: bad json');
    list.mockRejectedValueOnce(failure);

    await expect(store.initDownloads()).resolves.toBeTypeOf('function');

    expect(get(store.downloadsLoaded)).toBe(false);
    expect(get(store.downloadsLoadError)).toBe(failure);
  });

  it('a reload that succeeds loads the list, clears the error and answers true', async () => {
    const { store, list } = await fresh();
    list.mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce([makeDownload('a')]);
    await store.initDownloads();

    await expect(store.reloadDownloads()).resolves.toBe(true);

    expect(get(store.downloadsLoaded)).toBe(true);
    expect(get(store.downloadsLoadError)).toBeNull();
    expect(get(store.downloads).map((d) => d.id)).toEqual(['a']);
  });

  it('a reload that fails again keeps the failure, with its new error, and answers false', async () => {
    const { store, list } = await fresh();
    const again = new Error('boom again');
    list.mockRejectedValueOnce(new Error('boom')).mockRejectedValueOnce(again);
    await store.initDownloads();

    await expect(store.reloadDownloads()).resolves.toBe(false);

    expect(get(store.downloadsLoaded)).toBe(false);
    expect(get(store.downloadsLoadError)).toBe(again);
  });

  it('keeps what events brought before a failed first read, and what they bring after it', async () => {
    const { store, list } = await fresh();
    const first = deferred<Download[]>();
    list.mockReturnValueOnce(first.promise);

    const init = store.initDownloads();
    await Promise.resolve();
    handlers['download:added']({ data: makeDownload('early') });
    first.reject(new Error('boom'));
    await init;
    handlers['download:added']({ data: makeDownload('late') });

    expect(get(store.downloads).map((d) => d.id)).toEqual(['early', 'late']);
    expect(get(store.downloadsLoaded)).toBe(false);
  });

  it('a reload answered after an event asks again, so the list is at least as new as the event', async () => {
    const { store, list } = await fresh();
    const reread = deferred<Download[]>();
    list.mockRejectedValueOnce(new Error('boom')).mockReturnValueOnce(reread.promise).mockResolvedValueOnce([makeDownload('a'), makeDownload('b')]);
    await store.initDownloads();

    const reload = store.reloadDownloads();
    handlers['download:added']({ data: makeDownload('b') });
    reread.resolve([makeDownload('a')]);

    await expect(reload).resolves.toBe(true);
    expect(list).toHaveBeenCalledTimes(3);
    expect(get(store.downloads).map((d) => d.id)).toEqual(['a', 'b']);
  });

  it.each(['startup', 'retry'])('keeps changes during the second %s read without polling again', async (mode) => {
    const { store, list } = await fresh();
    if (mode === 'retry') {
      list.mockRejectedValueOnce(new Error('unavailable'));
      await store.initDownloads();
      list.mockClear();
    }
    const second = deferred<Download[]>();
    const requested = deferred<void>();
    list.mockResolvedValueOnce([]).mockImplementationOnce(() => {
      requested.resolve();
      return second.promise;
    });
    const loading = mode === 'startup' ? store.initDownloads() : store.reloadDownloads();
    handlers['download:added']({ data: makeDownload('gone') });
    await requested.promise;

    handlers['download:removed']({ data: { id: 'gone' } });
    handlers['download:added']({ data: makeDownload('new') });
    handlers['download:progress']({ data: { id: 'active', status: 'downloading', progress: 0.7 } });
    handlers['download:progress']({ data: { id: 'done', status: 'downloading', progress: 0.9 } });
    handlers['download:completed']({ data: { ...makeDownload('done'), status: 'completed', progress: 1 } });
    handlers['download:reordered']({ data: { ids: ['new', 'b', 'a', 'done', 'active'] } });
    second.resolve(['gone', 'a', 'b', 'active', 'done'].map(makeDownload));
    await loading;

    expect(list).toHaveBeenCalledTimes(2);
    expect(get(store.downloads).map((d) => d.id)).toEqual(['new', 'b', 'a', 'done', 'active']);
    expect(get(store.completed)).toMatchObject([{ id: 'done', progress: 1 }]);
    expect(get(store.active)).toMatchObject([{ id: 'active', name: 'active', progress: 0.7 }]);
  });

  it('ignores a slow retry from a previous visit after another retry has loaded the queue', async () => {
    const { store, list } = await fresh();
    const first = deferred<Download[]>();
    list.mockRejectedValueOnce(new Error('unavailable')).mockReturnValueOnce(first.promise).mockResolvedValueOnce([makeDownload('new')]);
    await store.initDownloads();
    const oldRetry = store.reloadDownloads();
    await expect(store.reloadDownloads()).resolves.toBe(true);
    first.resolve([makeDownload('stale')]);
    await oldRetry;
    expect(get(store.downloads).map((d) => d.id)).toEqual(['new']);
  });

  it('outside Wails the empty list counts as read', async () => {
    backend.inWails = false;
    const { store, list } = await fresh();
    list.mockResolvedValueOnce([]);

    await store.initDownloads();

    expect(get(store.downloadsLoaded)).toBe(true);
  });
});
