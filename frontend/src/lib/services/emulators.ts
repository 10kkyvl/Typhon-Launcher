import { Browser } from '@wailsio/runtime';
import { Service as EmulatorsService } from '../../../bindings/typhon/internal/emulators';
import { Service as AppService } from '../../../bindings/typhon/internal/app';
import { get } from 'svelte/store';
import { msg } from '../i18n';
import { locale } from '../i18n/locale';
import { Service as LibraryService } from '../../../bindings/typhon/internal/library';
import { desktopCall, requireDesktop } from './bridge';

export type EmulatorStatus = 'not_set' | 'ready' | 'missing' | 'unavailable';

export interface PlatformStatus {
  id: string;
  name: string;
  emulator: string;
  homepage: string;
  extensions: string[];
  imageNames: string[];
  path: string;
  status: EmulatorStatus | string;
  reason: string;
  warnings: string[];
}

export interface FoundEmulator {
  platform: string;
  path: string;
}

export interface DetectResult {
  found: FoundEmulator[];
  unreadable: number;
}

function row(value: PlatformStatus): PlatformStatus {
  return {
    ...value,
    extensions: value.extensions ?? [],
    imageNames: value.imageNames ?? [],
    warnings: value.warnings ?? [],
  };
}

export function listPlatforms(): Promise<PlatformStatus[]> {
  return desktopCall(
    async () => ((await EmulatorsService.List()) ?? []).map((item) => row(item as PlatformStatus)),
    async () => [],
  );
}

// imageConsoles asks which consoles the files around the image are laid out for.
export function imageConsoles(path: string): Promise<string[]> {
  return desktopCall(async () => (await EmulatorsService.ImageConsoles(path)) ?? [], async () => []);
}

// imageTitle suggests the name the game carries in its param.sfo; empty when it
// has none.
export function imageTitle(path: string, platform: string): Promise<string> {
  return desktopCall(async () => (await EmulatorsService.ImageTitle(path, platform)) ?? '', async () => '');
}

export async function biosFolder(platform: string): Promise<string> {
  requireDesktop();
  return await EmulatorsService.BIOSFolder(platform);
}

export async function openBiosFolder(platform: string): Promise<void> {
  requireDesktop();
  await EmulatorsService.OpenBIOSFolder(platform);
}

export async function closeEmulator(platform: string): Promise<void> {
  requireDesktop();
  await EmulatorsService.CloseEmulator(platform);
}

export async function setEmulatorPath(platform: string, path: string): Promise<PlatformStatus> {
  requireDesktop();
  return row((await EmulatorsService.SetPath(platform, path)) as PlatformStatus);
}

export async function detectEmulators(): Promise<DetectResult> {
  requireDesktop();
  const result = await EmulatorsService.Detect();
  return { found: result.found ?? [], unreadable: result.unreadable };
}

export async function openOfficialPage(platform: string): Promise<void> {
  requireDesktop();
  await Browser.OpenURL(await EmulatorsService.OfficialPage(platform));
}

export function selectEmulatorFile(title: string): Promise<string> {
  return desktopCall(async () => await AppService.SelectEmulator(title, get(locale)), async () => '');
}

export function selectImageFile(title: string, platformIDs: string[] | null = null): Promise<string> {
  return desktopCall(
    async () => await AppService.SelectImageFile(title, msg('emul.imagesFilter'), get(locale), platformIDs),
    async () => '',
  );
}

export function gameInEmulator(id: string): Promise<boolean> {
  return desktopCall(async () => await LibraryService.GameInEmulator(id), async () => false);
}

export function missingImages(): Promise<string[]> {
  return desktopCall(async () => (await LibraryService.MissingImages()) ?? [], async () => []);
}
