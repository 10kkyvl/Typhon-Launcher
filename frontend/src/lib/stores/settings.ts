import { checkArtDensity } from '../library/artWidth';
import { normalizeSettings } from '../services/settingsWire';
import * as AppEvents from '../../../bindings/events';
import { applyPersonalAccent } from '../theme/apply';
import { get, writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import { getSettings, saveSettingsPatch, setupLibrary, type Settings } from '../services/settings';
import { toast } from './toasts';
import { applyLanguage, msg } from '../i18n';
import { confirmAccent } from './confirmedAccent';
import { isWindowFullSize, setWindowMinSize, windowWorkArea } from '../services/window';
import { windowFloorAt } from '../utils/windowFloor';

export const settings = writable<Settings | null>(null);

settings.subscribe((value) => {
  if (!value) return;
  applyPersonalAccent(value.accentColor ?? '');
  applyLanguage(value.language);
  document.documentElement.style.setProperty('--ui-scale', String(value.uiScale));
  document.documentElement.classList.toggle('no-anim', !value.animationsEnabled);
  holdWindowFloor(value.uiScale);
});

// The shell's floor is in rem, so the window's least size grows with the scale: a smaller window would
// cut the shell's far side, the navigation with it when the sidebar stands on the right. Only the
// launcher's own window holds it (the overlay window loads the same settings). One request at a time,
// so the window ends at the last scale's minimum; a refused one is asked again on the next change of
// the settings.
let holdsFloor = false;
let windowGeneration = 0;
let floorScale: number | null = null;
let floorRequests: Promise<void> = Promise.resolve();

function holdWindowFloor(scale: number) {
  if (!holdsFloor || scale === floorScale) return;
  queueWindowFloor(scale);
}

let heldFloor: string | null = null;

// With onlyIfChanged the request is dropped when the screen gives the minimum the window already holds.
function queueWindowFloor(scale: number, onlyIfChanged = false) {
  floorScale = scale;
  const owner = windowGeneration;
  floorRequests = floorRequests.then(async () => {
    if (owner !== windowGeneration) return;
    const { width, height } = windowFloorAt(scale, await readWorkArea());
    if (owner !== windowGeneration) return;
    const size = `${width}x${height}`;
    if (onlyIfChanged && size === heldFloor) return;
    heldFloor = size;
    try {
      await setWindowMinSize(width, height);
    } catch (err) {
      if (owner !== windowGeneration) return;
      console.error('window minimum size', err);
      heldFloor = null;
      if (floorScale === scale) floorScale = null;
    }
  });
}

async function readWorkArea() {
  try {
    return await windowWorkArea();
  } catch (err) {
    console.error('window screen', err);
    return undefined;
  }
}

// The minimum is capped by the screen, so another screen may give another one. macOS names the change;
// Windows only a DPI change, and otherwise a move (Wails debounces it), which reads the screen and asks
// nothing while the minimum stays. Moves while a read waits share it.
let screenReadWaiting = false;

function checkScreen() {
  checkArtDensity();
  const scale = get(settings)?.uiScale;
  if (scale === undefined || screenReadWaiting) return;
  screenReadWaiting = true;
  floorRequests = floorRequests.then(() => {
    screenReadWaiting = false;
  });
  queueWindowFloor(scale, true);
}

// Wails lifts the minimum on maximise and fullscreen and, on the way out, puts back the one it saved on
// the way in: one asked in between is lost, so the current one is asked again on every leave. Windows
// sends only a restore for a maximised frameless window dragged out, and a restore on every step of a
// live resize too, so a restore counts only after an entry.
let fullSize = false;

function watchFullSize(owner: number, track: (stop: () => void) => void) {
  fullSize = false;
  const { Common, Mac, Windows } = Events.Types;
  for (const name of [Common.WindowMaximise, Common.WindowFullscreen]) track(Events.On(name, () => { fullSize = true; }));
  for (const name of [Common.WindowUnMaximise, Common.WindowUnFullscreen, Common.WindowRestore]) track(Events.On(name, leaveFullSize));
  for (const name of [Mac.WindowDidChangeScreen, Common.WindowDPIChanged, Windows.WindowDidMove]) track(Events.On(name, checkScreen));
  isWindowFullSize().then(
    (full) => { if (full && owner === windowGeneration) fullSize = true; },
    (err) => console.error('window state', err),
  );
}

function leaveFullSize() {
  if (!fullSize) return;
  fullSize = false;
  const scale = get(settings)?.uiScale;
  if (scale !== undefined) queueWindowFloor(scale);
}

export async function initSettings(options: { windowFloor?: boolean; signal?: AbortSignal } = {}) {
  const { on, load, track, dispose } = listenFirst(options.signal);
  const owner = ++windowGeneration;
  holdsFloor = options.windowFloor === true;
  track(() => {
    if (owner !== windowGeneration) return;
    windowGeneration += 1;
    holdsFloor = false;
    floorScale = null;
    heldFloor = null;
    screenReadWaiting = false;
  });
  if (inWails) {
    on(AppEvents.SettingsUpdated, (event) => {
      applyExternalSettings(normalizeSettings(event.data));
    });
    if (holdsFloor) watchFullSize(owner, track);
  }
  const loaded = await load(getSettings);
  if (owner !== windowGeneration) return dispose;
  settings.set(loaded);
  if (loaded.accentColor) confirmAccent(loaded.accentColor);
  return dispose;
}

// Saves run one at a time so that clicks on the same field reach Go in the
// order they were made, and so that a failed save is rolled back against the
// settings the previous save confirmed.
let saving: Promise<void> = Promise.resolve();
let revision = 0;
let queued = 0;
let confirmed: Settings | null = null;
const fieldRevision = new Map<string, number>();
const unsettled: Partial<Settings>[] = [];

// Go changed settings on its own (account sync). Saves still waiting would
// roll back to a baseline that no longer matches the store, and their
// optimistic values must not flip back before the save lands.
function applyExternalSettings(next: Settings) {
  if (queued === 0) {
    settings.set(next);
    return;
  }
  const wasEnabled = confirmed?.accountSync ?? false;
  confirmed = { ...next };
  const merged: Settings = { ...next };
  for (const patch of unsettled) Object.assign(merged, patch);
  // Go can emit settings:updated before returning the save. A pending grant
  // cannot enable social reads yet. A revocation takes effect immediately.
  if (unsettled.some((patch) => patch.accountSync !== undefined)) {
    confirmed.accountSync = next.accountSync && wasEnabled;
    merged.accountSync = next.accountSync && Boolean(get(settings)?.accountSync);
  }
  settings.set(merged);
}

function dropUnsettled(patch: Partial<Settings>) {
  const at = unsettled.indexOf(patch);
  if (at >= 0) unsettled.splice(at, 1);
}

function enqueueSettingsUpdate(patch: Partial<Settings>, onError?: (err: unknown) => void): Promise<boolean> {
  const before = get(settings);
  if (!before) {
    toast(msg('state.settingsNotLoaded'), 'danger');
    return Promise.resolve(false);
  }
  if (queued++ === 0) confirmed = { ...before };
  const mine = ++revision;
  unsettled.push(patch);
  for (const key of Object.keys(patch)) fieldRevision.set(key, mine);
  const visible = { ...patch };
  if (visible.accountSync) delete visible.accountSync;
  if (Object.keys(visible).length > 0) settings.set({ ...before, ...visible });

  const operation = saving.then(async () => {
    try {
      confirmed = { ...(await saveSettingsPatch(patch)) };
      if (patch.accountSync && !confirmed.accountSync) throw new Error('account sync not kept');
      dropUnsettled(patch);
      if (patch.accountSync && fieldRevision.get('accountSync') === mine) {
        settings.update((current) => current ? { ...current, accountSync: true } : current);
      }
      if ('accentColor' in patch) confirmAccent(confirmed.accentColor ?? '');
      return true;
    } catch (err) {
      console.error('save settings', err);
      // Undo this call's own keys against the latest state instead of
      // restoring the whole snapshot: another call may have saved a
      // different field successfully while this one was in flight, and
      // that value must survive the rollback.
      dropUnsettled(patch);
      const latest = get(settings);
      if (latest) {
        const reverted: Settings = { ...latest };
        const target = reverted as unknown as Record<string, unknown>;
        const source = confirmed as unknown as Record<string, unknown>;
        let changed = false;
        for (const key of Object.keys(patch)) {
          if (fieldRevision.get(key) !== mine || Object.is(target[key], source[key])) continue;
          target[key] = source[key];
          changed = true;
        }
        if (changed) settings.set(reverted);
      }
      try {
        if (onError) onError(err);
        else toast(msg('state.settingsSaveFailed'), 'danger');
      } catch (reportErr) {
        console.error('settings save error handler', reportErr);
      }
      return false;
    }
  }).catch((err) => {
    // Nothing above is expected to throw -- saveSettingsPatch is already caught --
    // but a rejected link would poison every later save in the chain.
    console.error('settings save chain', err);
    return false;
  }).finally(() => { queued--; });
  saving = operation.then(() => undefined);
  return operation;
}

/** Persist a settings patch and report whether the write succeeded. */
export function updateSettingsResult(patch: Partial<Settings>): Promise<boolean> {
  return enqueueSettingsUpdate(patch);
}

export function updateSettingsReporting(patch: Partial<Settings>, onError: (err: unknown) => void): Promise<boolean> {
  return enqueueSettingsUpdate(patch, onError);
}

/** Existing callers rely on the toast-based, fire-and-forget result. */
export async function updateSettings(patch: Partial<Settings>): Promise<void> {
  await enqueueSettingsUpdate(patch);
}

export async function createLibrary(parent: string): Promise<Settings> {
  const next = await setupLibrary(parent);
  settings.set(next);
  return next;
}
