import { Window } from '@wailsio/runtime';
import { inWails } from './backend';
import type { WorkArea } from '../utils/windowFloor';

export type WindowAction = 'minimise' | 'toggleMaximise' | 'close';

export async function windowAction(action: WindowAction): Promise<void> {
  if (!inWails) throw new Error('unavailable in browser');
  if (action === 'minimise') await Window.Minimise();
  else if (action === 'toggleMaximise') await Window.ToggleMaximise();
  else await Window.Close();
}

export async function isWindowMaximised(): Promise<boolean> {
  if (!inWails) return false;
  return Window.IsMaximised();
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
 * the minimum (Wails' Screen.WorkArea; PhysicalWorkArea is in device px). A browser preview has no
 * screen to ask.
 */
export async function windowWorkArea(): Promise<WorkArea | undefined> {
  if (!inWails) return undefined;
  const screen = await Window.GetScreen();
  return { width: screen.WorkArea.Width, height: screen.WorkArea.Height };
}
