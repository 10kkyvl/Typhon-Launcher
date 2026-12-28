import { locale } from '../i18n/locale';
import { Service as AppService } from '../../../bindings/typhon/internal/app';
import { desktopCall, desktopListener, requireDesktop } from './bridge';

export function initNativeLanguage() {
  return desktopListener(() => {
    let queue = Promise.resolve();
    return locale.subscribe((language) => {
      queue = queue.then(() => AppService.SetUILanguage(language)).catch((err) => {
        console.warn('Could not synchronize native UI language', err);
      });
    });
  });
}

export interface AppInfo {
  version: string;
  platform: string;
  nativeWindowControls?: boolean;
  arch: string;
  devMock: boolean;
  portable: boolean;
  channel?: 'beta' | 'stable';
  dataDir: string;
}

export interface SystemInfo {
  os: string;
  osUnknown: boolean;
  arch: string;
  cpu: string;
  cpuUnknown: boolean;
  cores: number;
  physicalCores: number;
  physicalCoresUnknown: boolean;
  ramBytes: number;
}

export interface WineStatus {
  required: boolean;
  installed: boolean;
  runtime?: string;
  version: string;
}

export interface LogBundle {
  path: string;
  name: string;
  dir: string;
  sizeBytes: number;
}

export interface StorageInfo {
  path: string;
  volume: string;
  filesystem: string;
  totalBytes: number;
  freeBytes: number;
  usedBytes: number;
}

const GB = 1024 ** 3;

const fixtureStorage: StorageInfo = {
  path: 'D:\\Typhon\\Games',
  volume: 'D:',
  filesystem: 'NTFS',
  totalBytes: 1024 * GB,
  freeBytes: 712 * GB,
  usedBytes: 312 * GB,
};

export function getAppInfo(): Promise<AppInfo> {
  return desktopCall(
    async () => (await AppService.GetAppInfo()) as AppInfo,
    async () => ({ version: '0.1.0', platform: 'browser', arch: 'dev', devMock: false, portable: false, dataDir: '' }),
  );
}

let pendingAppInfo: Promise<AppInfo> | null = null;

// A rejected promise is dropped rather than cached: a one-off binding failure
// must not pin every later caller to the same error.
export function appInfo(): Promise<AppInfo> {
  if (!pendingAppInfo) {
    pendingAppInfo = getAppInfo().catch((err) => {
      pendingAppInfo = null;
      throw err;
    });
  }
  return pendingAppInfo;
}

export function elevationSupported(info: AppInfo): boolean {
  return info.platform === 'windows' || info.devMock;
}

export function getSystemInfo(): Promise<SystemInfo> {
  return desktopCall(
    async () => (await AppService.GetSystemInfo()) as SystemInfo,
    async () => {
      return {
        os: 'Browser preview',
        osUnknown: false,
        arch: 'dev',
        cpu: 'Dev CPU',
        cpuUnknown: false,
        cores: 8,
        physicalCores: 4,
        physicalCoresUnknown: false,
        ramBytes: 16 * GB,
      };
    },
  );
}

export function getWineStatus(): Promise<WineStatus> {
  return desktopCall(
    async () => (await AppService.GetWineStatus()) as WineStatus,
    async () => ({ required: false, installed: false, version: '' }),
  );
}

export function getStorageInfo(): Promise<StorageInfo> {
  return desktopCall(async () => (await AppService.GetStorageInfo()) as StorageInfo, async () => fixtureStorage);
}

export function getStorageInfoFor(path: string): Promise<StorageInfo> {
  return desktopCall(
    async () => (await AppService.GetStorageInfoFor(path)) as StorageInfo,
    async () => ({ ...fixtureStorage, path }),
  );
}

export async function exportLogs(): Promise<LogBundle> {
  requireDesktop();
  return (await AppService.ExportLogs()) as LogBundle;
}
