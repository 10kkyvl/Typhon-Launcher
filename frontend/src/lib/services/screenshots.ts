import { AppEvents, on } from '../events';
import { Service as ScreenshotsService } from '../../../bindings/typhon/internal/screenshots';
import type { Failed, Saved, Shot, Status } from '../../../bindings/typhon/internal/screenshots';
import { desktopCall, desktopListener, requireDesktop } from './bridge';

export type { Failed, Saved, Shot, Status };

export const SCREENSHOT_HOTKEYS = ['F12', 'F11', 'Shift+F12', 'Ctrl+F12'] as const;
export const DEFAULT_SCREENSHOT_HOTKEY = 'Ctrl+F12' satisfies (typeof SCREENSHOT_HOTKEYS)[number];

export function listShots(gameId: string): Promise<Shot[]> {
  return desktopCall(async () => ((await ScreenshotsService.List(gameId)) ?? []) as Shot[], async () => []);
}

export async function deleteShot(gameId: string, name: string): Promise<void> {
  requireDesktop();
  await ScreenshotsService.Delete(gameId, name);
}

export async function openShotsFolder(gameId: string): Promise<void> {
  requireDesktop();
  await ScreenshotsService.OpenFolder(gameId);
}

export function screenshotsStatus(): Promise<Status> {
  return desktopCall(
    async () => (await ScreenshotsService.Status()) as Status,
    async () => ({ enabled: true, hotkey: DEFAULT_SCREENSHOT_HOTKEY, dir: '' }),
  );
}

export function onScreenshotSaved(handler: (saved: Saved) => void): () => void {
  return desktopListener(() => on(AppEvents.ScreenshotSaved, (event) => handler(event.data)));
}

export function onScreenshotFailed(handler: (failed: Failed) => void): () => void {
  return desktopListener(() => on(AppEvents.ScreenshotFailed, (event) => handler(event.data)));
}
