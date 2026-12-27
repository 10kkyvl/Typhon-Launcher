import { get } from 'svelte/store';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AppInfo } from '../services/system';

const handlers = new Map<string, () => void>();
const off = vi.fn();
let maximised: Promise<boolean>;
let fullscreenNow: Promise<boolean>;
let info: Promise<AppInfo>;
let wails = true;

const windowApi = {
  Minimise: vi.fn(async () => {}),
  ToggleMaximise: vi.fn(async () => {}),
  Close: vi.fn(async () => {}),
  IsMaximised: vi.fn(() => maximised),
  ToggleFullscreen: vi.fn(async () => {}),
  IsFullscreen: vi.fn(() => fullscreenNow),
};

vi.mock('@wailsio/runtime', async () => ({
  Events: {
    Types: (await import('../testing/windowEventTypes')).Types,
    On: vi.fn((name: string, cb: () => void) => {
      handlers.set(name, cb);
      return off;
    }),
  },
  Window: windowApi,
}));
vi.mock('../services/backend', () => ({
  get inWails() {
    return wails;
  },
}));
vi.mock('../services/system', () => ({ appInfo: vi.fn(() => info) }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));

async function load() {
  vi.resetModules();
  handlers.clear();
  const store = await import('./window');
  const { toast } = await import('./toasts');
  const { msg } = await import('../i18n');
  return { store, toast: vi.mocked(toast), msg };
}

function fire(name: string) {
  const handler = handlers.get(name);
  expect(handler, name).toBeDefined();
  handler?.();
}

const appInfoFor = (platform: string) => ({ platform }) as AppInfo;

beforeEach(() => {
  vi.clearAllMocks();
  wails = true;
  fullscreenNow = Promise.resolve(false);
  maximised = Promise.resolve(false);
  info = Promise.resolve(appInfoFor('windows'));
});

describe('window platform', () => {
  it('ignores app info returned after page teardown', async () => {
    const { store } = await load();
    const owner = new AbortController();
    const ready = store.initPlatform(owner.signal);
    owner.abort();
    await ready;
    expect(get(store.platform)).toBe('unknown');
  });

  it.each(['windows', 'linux', 'darwin', 'browser'])('takes %s from the app info', async (platform) => {
    info = Promise.resolve(appInfoFor(platform));
    const { store } = await load();
    await store.initPlatform();
    expect(get(store.platform)).toBe(platform);
  });

  it('keeps the window buttons when the platform lookup fails', async () => {
    info = Promise.reject(new Error('binding down'));
    const { store } = await load();
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    await expect(store.initPlatform()).resolves.toBeUndefined();
    expect(get(store.windowControls)).toBe('buttons');
    expect(error).toHaveBeenCalled();
    error.mockRestore();
  });

  it('draws the buttons unless the window reports native controls', async () => {
    for (const platform of ['windows', 'linux', 'darwin', 'browser']) {
      info = Promise.resolve(appInfoFor(platform));
      const { store } = await load();
      await store.initPlatform();
      expect(get(store.windowControls), platform).toBe('buttons');
    }
  });

  it.each(['darwin', 'windows', 'linux', 'browser'])('honours the native controls flag only on macOS (%s)', async (platform) => {
    info = Promise.resolve({ ...appInfoFor(platform), nativeWindowControls: true });
    const { store } = await load();
    await store.initPlatform();
    expect(get(store.windowControls)).toBe(platform === 'darwin' ? 'native' : 'buttons');
  });

  it('leaves room for the native controls only on macOS when they are switched on', async () => {
    const { store } = await load();
    expect(store.windowControlsFor('darwin', true)).toBe('native');
    expect(store.windowControlsFor('windows', true)).toBe('buttons');
    expect(store.windowControlsFor('linux', true)).toBe('buttons');
    expect(store.windowControlsFor('browser', true)).toBe('buttons');
    expect(store.windowControlsFor('darwin', false)).toBe('buttons');
  });
});

describe('window maximised state', () => {
  it('reads the state once at startup', async () => {
    maximised = Promise.resolve(true);
    const { store } = await load();
    store.initWindowState();
    await vi.waitFor(() => expect(get(store.windowMaximised)).toBe(true));
    expect(windowApi.IsMaximised).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['windows:WindowMaximise', 'windows:WindowRestore'],
    ['windows:WindowMaximise', 'windows:WindowUnMaximise'],
    ['mac:WindowMaximise', 'mac:WindowUnMaximise'],
    ['common:WindowMaximise', 'common:WindowUnMaximise'],
    ['common:WindowMaximise', 'common:WindowRestore'],
  ])('follows %s and %s without asking the window again', async (on, offEvent) => {
    const { store } = await load();
    store.initWindowState();
    await vi.waitFor(() => expect(windowApi.IsMaximised).toHaveBeenCalledTimes(1));
    fire(on);
    expect(get(store.windowMaximised)).toBe(true);
    fire(offEvent);
    expect(get(store.windowMaximised)).toBe(false);
    expect(windowApi.IsMaximised).toHaveBeenCalledTimes(1);
  });

  it('asks the window again after it leaves fullscreen', async () => {
    const { store } = await load();
    store.initWindowState();
    await vi.waitFor(() => expect(windowApi.IsMaximised).toHaveBeenCalledTimes(1));
    maximised = Promise.resolve(true);
    fire('windows:WindowUnFullscreen');
    await vi.waitFor(() => expect(get(store.windowMaximised)).toBe(true));
    maximised = Promise.resolve(false);
    fire('mac:WindowDidExitFullScreen');
    await vi.waitFor(() => expect(get(store.windowMaximised)).toBe(false));
  });

  it('does not let a late startup read override a newer event', async () => {
    let answer: (value: boolean) => void = () => {};
    maximised = new Promise((resolve) => (answer = resolve));
    const { store } = await load();
    store.initWindowState();
    fire('windows:WindowMaximise');
    answer(false);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(get(store.windowMaximised)).toBe(true);
  });

  it('logs a failed read and keeps the last known state', async () => {
    maximised = Promise.reject(new Error('gone'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = await load();
    store.initWindowState();
    await vi.waitFor(() => expect(error).toHaveBeenCalled());
    expect(get(store.windowMaximised)).toBe(false);
    error.mockRestore();
  });

  it('unsubscribes every event it listens to', async () => {
    const { store } = await load();
    const dispose = store.initWindowState();
    const subscribed = handlers.size;
    expect(subscribed).toBeGreaterThan(0);
    dispose();
    expect(off).toHaveBeenCalledTimes(subscribed);
  });

  it('listens to nothing outside the desktop app', async () => {
    wails = false;
    const { store } = await load();
    store.initWindowState();
    expect(handlers.size).toBe(0);
    expect(windowApi.IsMaximised).not.toHaveBeenCalled();
  });
});

describe('window fullscreen state', () => {
  it.each(['darwin', 'windows'])('keeps Escape in a fullscreen macOS page (%s)', async (platform) => {
    info = Promise.resolve(appInfoFor(platform));
    const { store } = await load();
    await store.initPlatform();
    const page = new EventTarget();
    const otherHandler = vi.fn();
    const key = (overrides = {}) => {
      const event = Object.assign(new Event('keydown', { cancelable: true }), { key: 'Escape', ...overrides });
      page.dispatchEvent(event);
      return event.defaultPrevented;
    };
    vi.stubGlobal('window', page);
    try {
      const dispose = store.initWindowState();
      page.addEventListener('keydown', otherHandler);
      expect(key()).toBe(false);
      fire('common:WindowFullscreen');
      expect(key()).toBe(platform === 'darwin');
      expect(otherHandler).toHaveBeenCalledTimes(2);
      expect(key({ key: 'Enter' })).toBe(false);
      expect(key({ isComposing: true })).toBe(false);
      expect(key({ keyCode: 229 })).toBe(false);
      fire('common:WindowUnFullscreen');
      expect(key()).toBe(false);
      fire('common:WindowFullscreen');
      dispose();
      expect(key()).toBe(false);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it.each([
    ['mac:WindowDidEnterFullScreen', 'mac:WindowDidExitFullScreen'],
    ['common:WindowFullscreen', 'common:WindowUnFullscreen'],
    ['windows:WindowFullscreen', 'windows:WindowUnFullscreen'],
  ])('follows %s and %s', async (entered, left) => {
    const { store } = await load();
    store.initWindowState();
    expect(get(store.windowFullscreen)).toBe(false);
    fire(entered);
    expect(get(store.windowFullscreen)).toBe(true);
    fire(left);
    expect(get(store.windowFullscreen)).toBe(false);
  });

  // A page reloaded inside a fullscreen window gets no event for a state it already has.
  it('reads a window that is already fullscreen when the page starts', async () => {
    fullscreenNow = Promise.resolve(true);
    const { store } = await load();
    store.initWindowState();
    await vi.waitFor(() => expect(get(store.windowFullscreen)).toBe(true));
  });

  it('does not let a late startup read override a fullscreen event', async () => {
    let answer: (value: boolean) => void = () => {};
    fullscreenNow = new Promise((resolve) => (answer = resolve));
    const { store } = await load();
    store.initWindowState();
    fire('mac:WindowDidEnterFullScreen');
    answer(false);
    await Promise.resolve();
    await Promise.resolve();
    expect(get(store.windowFullscreen)).toBe(true);
  });

  // macOS queues the toggle and animates: a second press during the animation would undo the first.
  it('sends one toggle for two presses and takes the next one after the window has turned', async () => {
    const { store } = await load();
    store.initWindowState();
    await store.runWindowAction('toggleFullscreen');
    await store.runWindowAction('toggleFullscreen');
    expect(windowApi.ToggleFullscreen).toHaveBeenCalledTimes(1);

    fire('mac:WindowDidEnterFullScreen');
    await store.runWindowAction('toggleFullscreen');
    expect(windowApi.ToggleFullscreen).toHaveBeenCalledTimes(2);
  });

  it('takes a press again when the window never said it turned', async () => {
    vi.useFakeTimers();
    try {
      const { store } = await load();
      await store.runWindowAction('toggleFullscreen');
      await vi.advanceTimersByTimeAsync(store.FULLSCREEN_TURN_MS);
      await store.runWindowAction('toggleFullscreen');
      expect(windowApi.ToggleFullscreen).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it('takes a press again after a toggle that failed', async () => {
    windowApi.ToggleFullscreen.mockRejectedValueOnce(new Error('denied'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store } = await load();
    await store.runWindowAction('toggleFullscreen');
    await store.runWindowAction('toggleFullscreen');
    expect(windowApi.ToggleFullscreen).toHaveBeenCalledTimes(2);
    error.mockRestore();
  });

  it('gives the caption’s middle button to fullscreen on macOS and to maximise elsewhere', async () => {
    for (const [platform, grow] of [['darwin', 'fullscreen'], ['windows', 'maximise'], ['linux', 'maximise'], ['browser', 'maximise']]) {
      info = Promise.resolve(appInfoFor(platform));
      const { store } = await load();
      await store.initPlatform();
      expect(get(store.windowGrow), platform).toBe(grow);
    }
  });

  it('keeps maximise until the platform is known', async () => {
    const { store } = await load();
    expect(get(store.windowGrow)).toBe('maximise');
  });
});

describe('window actions', () => {
  it('toggles maximise on a double-click of the caption but not of a caption button', async () => {
    const { store } = await load();
    const caption = { closest: () => null };
    const button = { closest: (selector: string) => (selector === '.no-drag' ? {} : null) };

    store.captionDoubleClick(button as unknown as EventTarget);
    expect(windowApi.ToggleMaximise).not.toHaveBeenCalled();

    store.captionDoubleClick(caption as unknown as EventTarget);
    expect(windowApi.ToggleMaximise).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['minimise', windowApi.Minimise],
    ['toggleMaximise', windowApi.ToggleMaximise],
    ['close', windowApi.Close],
  ] as const)('%s calls the window', async (action, call) => {
    const { store, toast } = await load();
    await store.runWindowAction(action);
    expect(call).toHaveBeenCalledTimes(1);
    expect(toast).not.toHaveBeenCalled();
  });

  it('answers with the desktop-only toast in a browser', async () => {
    wails = false;
    const { store, toast, msg } = await load();
    await store.runWindowAction('close');
    expect(windowApi.Close).not.toHaveBeenCalled();
    expect(toast).toHaveBeenCalledWith(msg('ui.desktopOnly'));
  });

  it('shows an error toast when the window call rejects', async () => {
    windowApi.Minimise.mockRejectedValueOnce(new Error('denied'));
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { store, toast, msg } = await load();
    await expect(store.runWindowAction('minimise')).resolves.toBeUndefined();
    expect(toast).toHaveBeenCalledWith(msg('ui.windowActionFailed'), 'danger');
    expect(error).toHaveBeenCalled();
    error.mockRestore();
  });
});
