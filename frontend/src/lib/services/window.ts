import { Window } from '@wailsio/runtime';
import { inWails } from './backend';
import type { WorkArea } from '../utils/windowFloor';

export type WindowAction = 'minimise' | 'toggleMaximise' | 'toggleFullscreen' | 'close';

export async function windowAction(action: WindowAction): Promise<void> {
  if (!inWails) throw new Error('unavailable in browser');
  if (action === 'minimise') await Window.Minimise();
  else if (action === 'toggleMaximise') await Window.ToggleMaximise();
  else if (action === 'toggleFullscreen') await Window.ToggleFullscreen();
  else await Window.Close();
}

export async function isWindowMaximised(): Promise<boolean> {
  if (!inWails) return false;
  return Window.IsMaximised();
}

export async function isWindowFullscreen(): Promise<boolean> {
  if (!inWails) return false;
  return Window.IsFullscreen();
}

/**
 * The window's least size, in CSS px. Wails grows a window that is smaller at that moment to the new
 * minimum itself (WebviewWindow.SetMinSize, every platform). A browser preview has no window to
 * hold: nothing to do there.
 */
export async function setWindowMinSize(width: number, height: number): Promise<void> {
  if (!inWails) return;
  await Window.SetMinSize(width, height);
}

/** Whether the window is maximised or fullscreen: Wails lifts its minimum in both. */
export async function isWindowFullSize(): Promise<boolean> {
  if (!inWails) return false;
  const [maximised, fullscreen] = await Promise.all([Window.IsMaximised(), Window.IsFullscreen()]);
  return maximised || fullscreen;
}

/**
 * The usable part of the window's own screen, without the taskbar or the Dock, in the same CSS px as
 * the minimum. A browser preview has no screen to ask.
 *
 * Wails v3.0.0 hands the window's screen on macOS straight from cScreenToScreen
 * (screen_darwin.go:310-313), whose WorkArea is the point value times backingScaleFactor
 * (screen_darwin.go:205-245): only the cached-screens path divides it back (applyDPIScaling). On
 * Windows the window's screen is the cached one, WorkArea in DIP beside a larger PhysicalWorkArea
 * (screen_windows.go:71-72, screenmanager.go:289-302). So a WorkArea as large as PhysicalWorkArea on a
 * screen scaled above 1 is in device px, whatever the platform, and is divided here.
 */
export async function windowWorkArea(): Promise<WorkArea | undefined> {
  if (!inWails) return undefined;
  const screen = await Window.GetScreen();
  // The server runtime has Wails bindings but no native screen. Use the uncapped floor until one is known.
  if (!screen?.WorkArea) return undefined;
  const { WorkArea: area, PhysicalWorkArea: physical, ScaleFactor: factor } = screen;
  if (![area.Width, area.Height].every((size) => Number.isFinite(size) && size > 0)) return undefined;
  const inDevicePx =
    Number.isFinite(factor) && factor > 1 && physical != null && area.Width === physical.Width && area.Height === physical.Height;
  const divisor = inDevicePx ? factor : 1;
  return { width: area.Width / divisor, height: area.Height / divisor };
}
