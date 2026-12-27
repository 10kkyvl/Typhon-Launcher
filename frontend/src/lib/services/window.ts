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
 * Wails 3.2 reports WorkArea in logical units on macOS and Windows. Older macOS
 * runtimes returned both rectangles in device pixels. Only divide a scaled area
 * if the physical dimensions confirm it still needs conversion.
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
