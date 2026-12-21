import { msg } from '../i18n';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import type { Settings } from '../services/settings';

const setProperty = vi.fn();
globalThis.document = {
  documentElement: {
    style: { setProperty, removeProperty: () => {} },
    classList: { toggle: () => {} },
  },
} as unknown as Document;

const listeners: { name: string; fn: (event: { data: unknown }) => void }[] = [];
vi.mock('@wailsio/runtime', async () => ({
  Events: {
    Types: (await import('../testing/windowEventTypes')).Types,
    On: (name: string, fn: (event: { data: unknown }) => void) => {
      const listener = { name, fn };
      listeners.push(listener);
      return () => {
        const index = listeners.indexOf(listener);
        if (index !== -1) listeners.splice(index, 1);
      };
    },
  },
}));
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('./toasts', () => ({ toast: vi.fn() }));
vi.mock('../services/window', () => ({
  setWindowMinSize: vi.fn(async () => {}),
  isWindowFullSize: vi.fn(async () => false),
  windowWorkArea: vi.fn(async () => undefined),
}));
vi.mock('../services/settings', () => ({
  getSettings: vi.fn(),
  saveSettingsPatch: vi.fn(),
  saveConsent: vi.fn(),
  setupLibrary: vi.fn(),
  proposeLibraryPath: vi.fn(),
}));

const { getSettings, saveSettingsPatch } = await import('../services/settings');
const { setWindowMinSize, isWindowFullSize, windowWorkArea } = await import('../services/window');
const { settings, initSettings, updateSettings, updateSettingsResult, updateSettingsReporting } = await import('./settings');

function makeSettings(): Settings {
  return {
    uiScale: 1,
    animationsEnabled: true,
    sourcesNoticeAccepted: true,
    anonymousUsageStats: false,
    anonymousDiagnostics: false,
    telemetryConsentVersion: 2,
  } as Settings;
}

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

let stored: Settings;

const applyPatch = async (patch: Partial<Settings>): Promise<Settings> => {
  stored = { ...stored, ...patch };
  return { ...stored };
};

beforeEach(async () => {
  stored = makeSettings();
  vi.mocked(getSettings).mockImplementation(async () => ({ ...stored }));
  vi.mocked(saveSettingsPatch).mockReset();
  vi.mocked(saveSettingsPatch).mockImplementation(applyPatch);
  listeners.length = 0;
  await initSettings({ windowFloor: true });
});

function emitUpdated(data: unknown) {
  for (const { name, fn } of listeners) if (name === 'settings:updated') fn({ data });
}

function emitWindow(name: string) {
  for (const listener of listeners) if (listener.name === name) listener.fn({ data: null });
}

it('releases every native window listener on disposal and ignores an earlier pending load', async () => {
  listeners.length = 0;
  const old = deferred<Settings>();
  vi.mocked(getSettings).mockReturnValueOnce(old.promise);
  const owner = new AbortController();
  const pending = initSettings({ windowFloor: true, signal: owner.signal });
  expect(listeners).toHaveLength(9);
  owner.abort();
  expect(listeners).toHaveLength(0);
  const dispose = await initSettings({ windowFloor: false });
  expect(listeners).toHaveLength(1);
  old.resolve({ ...stored, uiScale: 1.25 });
  (await pending)();
  expect(get(settings)?.uiScale).toBe(stored.uiScale);
  dispose();
  expect(listeners).toHaveLength(0);
});

describe('confirmed account sync', () => {
  it('does not grant consent from an optimistic patch or a settings event ahead of the reply', async () => {
    settings.set({ ...stored, accountSync: false });
    const answer = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockReturnValueOnce(answer.promise);
    const writing = updateSettingsResult({ accountSync: true });
    const initial = get(settings)?.accountSync;
    emitUpdated({ ...stored, accountSync: true, uiScale: 1.25 });
    const early = get(settings);
    answer.resolve({ ...stored, accountSync: true });
    expect(await writing).toBe(true);
    expect(initial).toBe(false);
    expect(early).toMatchObject({ accountSync: false, uiScale: 1.25 });
    expect(get(settings)).toMatchObject({ accountSync: true, uiScale: 1.25 });
  });

  it('keeps a later refusal visible when the earlier consent succeeds', async () => {
    settings.set({ ...stored, accountSync: false });
    const enabling = deferred<Settings>();
    const disabling = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockReturnValueOnce(enabling.promise).mockReturnValueOnce(disabling.promise);
    const seen: boolean[] = [];
    const stop = settings.subscribe((s) => seen.push(Boolean(s?.accountSync)));
    const first = updateSettingsResult({ accountSync: true });
    const last = updateSettingsResult({ accountSync: false });
    enabling.resolve({ ...stored, accountSync: true });
    await first;
    emitUpdated({ ...stored, accountSync: true });
    disabling.resolve({ ...stored, accountSync: false });
    expect(await last).toBe(true);
    stop();
    expect(seen).not.toContain(true);
    expect(get(settings)?.accountSync).toBe(false);
  });

  it('keeps revocation immediate and restores the confirmed choice if saving it fails', async () => {
    settings.set({ ...stored, accountSync: true });
    const failure = new Error('disk');
    const report = vi.fn();
    vi.mocked(saveSettingsPatch).mockRejectedValueOnce(failure);
    const writing = updateSettingsReporting({ accountSync: false }, report);
    expect(get(settings)?.accountSync).toBe(false);
    expect(await writing).toBe(false);
    expect(report).toHaveBeenCalledWith(failure);
    expect(get(settings)?.accountSync).toBe(true);
  });
});

describe('confirmed accent', () => {
  it('follows a personal accent only after the backend saved it', async () => {
    const { confirmedAccent } = await import('./confirmedAccent');
    const pending = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(() => pending.promise);
    const before = get(confirmedAccent);

    const saving = updateSettings({ accentColor: '#ABCDEF' });
    await Promise.resolve();
    expect(get(confirmedAccent)).toBe(before);

    pending.resolve({ ...makeSettings(), accentColor: '#ABCDEF' });
    await saving;
    expect(get(confirmedAccent)).toBe('#ABCDEF');
  });

  it('confirms only a personal accent at start, never the theme one', async () => {
    const { confirmedAccent } = await import('./confirmedAccent');
    confirmedAccent.set('');
    stored = makeSettings();
    await initSettings({ windowFloor: true });
    expect(get(confirmedAccent)).toBe('');

    stored = { ...makeSettings(), accentColor: '#ABCDEF' } as Settings;
    await initSettings({ windowFloor: true });
    expect(get(confirmedAccent)).toBe('#ABCDEF');
  });

  it('keeps the confirmed accent when the save fails', async () => {
    const { confirmedAccent } = await import('./confirmedAccent');
    const before = get(confirmedAccent);
    vi.mocked(saveSettingsPatch).mockRejectedValueOnce(new Error('disk full'));

    await updateSettings({ accentColor: '#ABCDEF' });

    expect(get(confirmedAccent)).toBe(before);
  });
});

describe('updateSettings', () => {
  it('sends each queued patch with only its own key, never a stale copy of the other field', async () => {
    const first = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(() => first.promise);

    const a = updateSettings({ uiScale: 1.5 });
    const b = updateSettings({ animationsEnabled: false });
    await Promise.resolve();
    first.resolve(await applyPatch({ uiScale: 1.5 }));
    await Promise.all([a, b]);

    expect(vi.mocked(saveSettingsPatch).mock.calls).toEqual([[{ uiScale: 1.5 }], [{ animationsEnabled: false }]]);
    expect(stored).toMatchObject({ uiScale: 1.5, animationsEnabled: false });
  });

  it('keeps what the backend returned as the confirmed baseline for a later rollback', async () => {
    await updateSettings({ uiScale: 1.4 });
    vi.mocked(saveSettingsPatch).mockRejectedValueOnce(new Error('disk full'));

    await updateSettings({ uiScale: 1.9 });

    expect(get(settings)!.uiScale).toBe(1.4);
  });

  it('rolls back to the value the backend stored, not the one that was sent', async () => {
    const first = deferred<Settings>();
    vi.mocked(saveSettingsPatch)
      .mockImplementationOnce(() => first.promise)
      .mockRejectedValueOnce(new Error('disk full'));

    const normalized = updateSettings({ accentColor: '#abcdef' });
    const failing = updateSettings({ accentColor: '#000000' });
    first.resolve({ ...makeSettings(), accentColor: '#ABCDEF' });
    await Promise.all([normalized, failing]);

    expect(get(settings)!.accentColor).toBe('#ABCDEF');
  });

  it('reports each write result without persisting later optimistic patches early', async () => {
    const first = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(() => first.promise);

    const failing = updateSettingsResult({ uiScale: 1.2 });
    const succeeding = updateSettingsResult({ animationsEnabled: false });
    await Promise.resolve();
    expect(vi.mocked(saveSettingsPatch).mock.calls[0][0]).toEqual({ uiScale: 1.2 });

    first.reject(new Error('disk full'));
    expect(await failing).toBe(false);
    expect(await succeeding).toBe(true);
    expect(vi.mocked(saveSettingsPatch).mock.calls[1][0]).toEqual({ animationsEnabled: false });
    expect(get(settings)).toMatchObject({ uiScale: 1, animationsEnabled: false });
  });

  it('does not undo a field another call already saved', async () => {
    const first = deferred<Settings>();
    vi.mocked(saveSettingsPatch)
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(applyPatch);

    const failing = updateSettings({ anonymousUsageStats: true });
    const succeeding = updateSettings({ anonymousDiagnostics: true });
    first.reject(new Error('disk full'));
    await Promise.allSettled([failing, succeeding]);

    const final = get(settings)!;
    expect(final.anonymousDiagnostics).toBe(true);
    expect(final.anonymousUsageStats).toBe(false);
  });

  it('does not let a second click overtake the first in flight', async () => {
    const first = deferred<Settings>();
    const sent: (boolean | undefined)[] = [];
    vi.mocked(saveSettingsPatch)
      .mockImplementationOnce((patch) => {
        sent.push(patch.anonymousDiagnostics);
        return first.promise;
      })
      .mockImplementationOnce(async (patch) => {
        sent.push(patch.anonymousDiagnostics);
        return applyPatch(patch);
      });

    const a = updateSettings({ anonymousDiagnostics: true });
    const b = updateSettings({ anonymousDiagnostics: false });
    await Promise.resolve();
    expect(sent).toHaveLength(1);

    first.resolve(await applyPatch({ anonymousDiagnostics: true }));
    await Promise.all([a, b]);
    expect(sent).toHaveLength(2);
    expect(sent.at(-1)).toBe(false);
    expect(get(settings)!.anonymousDiagnostics).toBe(false);
  });
});

it('restores the last confirmed value when two successive saves fail', async () => {
 const first = deferred<Settings>();
 vi.mocked(saveSettingsPatch).mockImplementationOnce(() => first.promise).mockRejectedValueOnce(new Error('still full'));
 const a=updateSettings({uiScale:1.1});await Promise.resolve();
 const b=updateSettings({uiScale:1.2});first.reject(new Error('full'));
 await Promise.all([a,b]);expect(get(settings)!.uiScale).toBe(1);
});

it('rolls back personal accent and icon after a failed save and shows a translated failure', async () => {
  settings.set({ ...makeSettings(), accentColor: '#6673F2', tintLogo: false });
  const write = deferred<Settings>();
  vi.mocked(saveSettingsPatch).mockImplementationOnce(() => write.promise);
  const pending = updateSettings({ accentColor: '#FFFF00', tintLogo: true });
  expect(get(settings)?.accentColor).toBe('#FFFF00');
  write.reject(new Error('disk full'));
  await pending;
  expect(get(settings)?.accentColor).toBe('#6673F2');
  expect(get(settings)?.tintLogo).toBe(false);
  const { toast } = await import('./toasts');
  expect(toast).toHaveBeenLastCalledWith(msg('state.settingsSaveFailed'), 'danger');
});

it('normalizes nil collections on an external settings change', () => {
  emitUpdated({
    ...stored,
    extraLibraryPaths: null,
    downloadSchedule: [{ days: null, start: 0, end: 60 }],
    emulatorPaths: { ps1: 'app', ps2: undefined },
  });
  expect(get(settings)).toMatchObject({
    extraLibraryPaths: [],
    downloadSchedule: [{ days: [], start: 0, end: 60 }],
    emulatorPaths: { ps1: 'app' },
  });
});

describe('settings:updated while saves are pending', () => {
  it('rolls a failed save back to the value Go changed meanwhile, not the stale baseline', async () => {
    const write = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(() => write.promise);
    const pending = updateSettings({ uiScale: 1.5 });

    emitUpdated({ ...makeSettings(), uiScale: 1.25 });
    write.reject(new Error('disk full'));
    await pending;

    expect(get(settings)!.uiScale).toBe(1.25);
  });

  it('keeps the optimistic value of a queued patch when the event arrives', async () => {
    const write = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(() => write.promise);
    const pending = updateSettings({ animationsEnabled: false });

    emitUpdated({ ...makeSettings(), uiScale: 1.25 });
    const shown = get(settings);
    write.resolve(await applyPatch({ animationsEnabled: false }));
    await pending;

    expect(shown).toMatchObject({ animationsEnabled: false, uiScale: 1.25 });
  });

  it('applies the event as is once nothing is pending', async () => {
    await updateSettings({ uiScale: 1.5 });

    emitUpdated({ ...makeSettings(), uiScale: 1.25 });

    expect(get(settings)!.uiScale).toBe(1.25);
  });

  it('does not reapply a patch that has already been saved', async () => {
    const second = deferred<Settings>();
    vi.mocked(saveSettingsPatch).mockImplementationOnce(applyPatch).mockImplementationOnce(() => second.promise);
    const a = updateSettings({ uiScale: 1.5 });
    const b = updateSettings({ animationsEnabled: false });
    await a;

    emitUpdated({ ...makeSettings(), uiScale: 1.25, animationsEnabled: true });
    const shown = get(settings);
    second.resolve(await applyPatch({ animationsEnabled: false }));
    await b;

    expect(shown).toMatchObject({ uiScale: 1.25, animationsEnabled: false });
  });
});

describe('error callback', () => {
  it('rolls back even when the caller onError throws', async () => {
    vi.mocked(saveSettingsPatch).mockRejectedValueOnce(new Error('disk full'));

    const ok = await updateSettingsReporting({ uiScale: 1.9 }, () => { throw new Error('handler broke'); });

    expect(ok).toBe(false);
    expect(get(settings)!.uiScale).toBe(1);
  });

  it('calls onError after the rollback', async () => {
    vi.mocked(saveSettingsPatch).mockRejectedValueOnce(new Error('disk full'));
    let seen: number | undefined;

    await updateSettingsReporting({ uiScale: 1.9 }, () => { seen = get(settings)!.uiScale; });

    expect(seen).toBe(1);
  });
});

describe('the window’s least size', () => {
  const minSize = () => vi.mocked(setWindowMinSize);

  beforeEach(async () => {
    // The outer setup's own request is still on its way through the queue.
    await new Promise((settle) => setTimeout(settle, 0));
    minSize().mockReset();
    minSize().mockImplementation(async () => {});
  });

  it('follows the interface scale, once per scale: the shell’s 96 × 60rem floor in px', async () => {
    const steps: [number, [number, number]][] = [
      [1.25, [1200, 750]],
      [1.1, [1056, 660]],
      [0.9, [864, 540]],
      [1, [960, 600]],
    ];
    for (const [scale, size] of steps) {
      await updateSettings({ uiScale: scale });
      expect(minSize().mock.calls.at(-1), `scale ${scale}`).toEqual(size);
    }
    await updateSettings({ animationsEnabled: false });
    await updateSettings({ uiScale: 1 });
    expect(minSize()).toHaveBeenCalledTimes(steps.length);
  });

  it('applies the scale even when the window refuses its new minimum, logs the refusal and asks again on the next change', async () => {
    const refused = new Error('no window');
    minSize().mockRejectedValueOnce(refused);
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      await updateSettings({ uiScale: 1.25 });
      await vi.waitFor(() => expect(logged).toHaveBeenCalledWith('window minimum size', refused));
      expect(setProperty).toHaveBeenLastCalledWith('--ui-scale', '1.25');
      expect(get(settings)!.uiScale).toBe(1.25);

      await updateSettings({ animationsEnabled: false });
      expect(minSize()).toHaveBeenCalledTimes(2);
      expect(minSize().mock.calls[1]).toEqual([1200, 750]);
    } finally {
      logged.mockRestore();
    }
  });

  it('sends one minimum at a time, so the window ends at the last scale’s', async () => {
    const first = deferred<void>();
    minSize().mockImplementationOnce(() => first.promise);

    await updateSettings({ uiScale: 1.25 });
    await updateSettings({ uiScale: 1.1 });
    expect(minSize().mock.calls).toEqual([[1200, 750]]);

    first.resolve();
    await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 750], [1056, 660]]));
  });

  // Wails lifts the minimum on maximise and fullscreen and puts back the one it saved on the way out.
  it.each([
    ['maximise', 'common:WindowMaximise', 'common:WindowUnMaximise'],
    ['fullscreen', 'common:WindowFullscreen', 'common:WindowUnFullscreen'],
    ['a maximised window dragged out (Windows sends a restore only)', 'common:WindowMaximise', 'common:WindowRestore'],
  ])('asks the current scale’s floor again when the window leaves %s', async (_case, enter, leave) => {
    emitWindow(enter);
    await updateSettings({ uiScale: 1.25 });
    await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 750]]));

    emitWindow(leave);
    await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 750], [1200, 750]]));
  });

  it('asks once per leave: a restore on every step of a live resize sends nothing', async () => {
    emitWindow('common:WindowMaximise');
    emitWindow('common:WindowRestore');
    emitWindow('common:WindowUnMaximise');
    for (let step = 0; step < 5; step++) emitWindow('common:WindowRestore');
    await new Promise((settle) => setTimeout(settle, 0));

    expect(minSize().mock.calls).toEqual([[960, 600]]);
  });

  describe('on a small screen', () => {
    const workArea = () => vi.mocked(windowWorkArea);
    afterEach(() => {
      workArea().mockReset();
      workArea().mockImplementation(async () => undefined);
    });

    it('is capped by the work area of the window’s screen', async () => {
      workArea().mockResolvedValue({ width: 1366, height: 728 });
      await updateSettings({ uiScale: 1.25 });
      await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 728]]));
    });

    it('falls back to the whole floor when the screen cannot be read, and logs it', async () => {
      const failed = new Error('no screen');
      workArea().mockRejectedValue(failed);
      const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
      try {
        await updateSettings({ uiScale: 1.25 });
        await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 750]]));
        expect(logged).toHaveBeenCalledWith('window screen', failed);
      } finally {
        logged.mockRestore();
      }
    });

    it.each(['mac:WindowDidChangeScreen', 'common:WindowDPIChanged', 'windows:WindowDidMove'])(
      'is asked again after %s only when the work area gives another minimum',
      async (event) => {
        workArea().mockResolvedValue({ width: 1366, height: 728 });
        await updateSettings({ uiScale: 1.25 });
        await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 728]]));

        emitWindow(event);
        emitWindow(event);
        await new Promise((settle) => setTimeout(settle, 0));
        expect(minSize().mock.calls).toEqual([[1200, 728]]);

        workArea().mockResolvedValue({ width: 2560, height: 1400 });
        emitWindow(event);
        await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[1200, 728], [1200, 750]]));
      },
    );
  });

  it('is not asked by the overlay window, which loads the same settings', async () => {
    stored = { ...makeSettings(), uiScale: 1.25 };
    listeners.length = 0;
    await initSettings({ windowFloor: false });
    emitWindow('common:WindowMaximise');
    emitWindow('common:WindowUnMaximise');
    await updateSettings({ uiScale: 1.1 });
    await new Promise((settle) => setTimeout(settle, 0));

    expect(minSize()).not.toHaveBeenCalled();
    expect(listeners.map(({ name }) => name)).toEqual(['settings:updated']);
  });

  it('asks again on the first leave of a window that started maximised', async () => {
    vi.mocked(isWindowFullSize).mockResolvedValueOnce(true);
    listeners.length = 0;
    await initSettings({ windowFloor: true });
    await vi.waitFor(() => expect(isWindowFullSize).toHaveBeenCalled());
    await new Promise((settle) => setTimeout(settle, 0));
    minSize().mockClear();

    emitWindow('common:WindowUnMaximise');
    await vi.waitFor(() => expect(minSize().mock.calls).toEqual([[960, 600]]));
  });
});
