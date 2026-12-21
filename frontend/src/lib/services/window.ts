import { Window } from '@wailsio/runtime';
import { desktopCall, desktopEffect, requireDesktop } from './bridge';
import type { WorkArea } from '../utils/windowFloor';

export type WindowAction = 'minimise' | 'toggleMaximise' | 'toggleFullscreen' | 'close';

export async function windowAction(action: WindowAction): Promise<void> {
  requireDesktop();
  if (action === 'minimise') await Window.Minimise();
  else if (action === 'toggleMaximise') await Window.ToggleMaximise();
  else if (action === 'toggleFullscreen') await Window.ToggleFullscreen();
  else await Window.Close();
}

export function isWindowMaximised(): Promise<boolean> {
  return desktopCall(async () => Window.IsMaximised(), async () => false);
}

export function isWindowFullscreen(): Promise<boolean> {
  return desktopCall(async () => Window.IsFullscreen(), async () => false);
}

/**
 * The window's least size, in CSS px. Wails grows a window that is smaller at that moment to the new
 * minimum itself (WebviewWindow.SetMinSize, every platform). A browser preview has no window to
 * hold: nothing to do there.
 */
export function setWindowMinSize(width: number, height: number): Promise<void> {
  return desktopEffect(() => Window.SetMinSize(width, height));
}

/** Whether the window is maximised or fullscreen: Wails lifts its minimum in both. */
export function isWindowFullSize(): Promise<boolean> {
  return desktopCall(
    async () => {
      const [maximised, fullscreen] = await Promise.all([Window.IsMaximised(), Window.IsFullscreen()]);
      return maximised || fullscreen;
    },
    async () => false,
  );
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
export function windowWorkArea(): Promise<WorkArea | undefined> {
  return desktopCall(
    async () => {
      const screen = await Window.GetScreen();
      // The server runtime has Wails bindings but no native screen. Use the uncapped floor until one is known.
      if (!screen?.WorkArea) return undefined;
      const { WorkArea: area, PhysicalWorkArea: physical, ScaleFactor: factor } = screen;
      if (![area.Width, area.Height].every((size) => Number.isFinite(size) && size > 0)) return undefined;
      const inDevicePx =
        Number.isFinite(factor) && factor > 1 && physical != null && area.Width === physical.Width && area.Height === physical.Height;
      const divisor = inDevicePx ? factor : 1;
      return { width: area.Width / divisor, height: area.Height / divisor };
    },
    async () => undefined,
  );
}
