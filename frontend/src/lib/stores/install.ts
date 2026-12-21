import { hasEnumFields } from '../utils/enumFields';
import * as AppEvents from '../../../bindings/events';
import { derived, writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import {
  listInstallations,
  type Installation,
  type InstallStatus,
  type InstallType,
} from '../services/install';
import { msg } from '../i18n';
import { installErrorText } from '../install/installErrors';
import { toast } from './toasts';

export const installations = writable<Installation[]>([]);

export const installationsByDownload = derived(installations, ($items) => {
  const map = new Map<string, Installation>();
  for (const item of $items) {
    const current = map.get(item.downloadId);
    if (!current || Date.parse(item.startedAt) >= Date.parse(current.startedAt)) {
      map.set(item.downloadId, item);
    }
  }
  return map;
});

export function installStatusLabels(status: InstallStatus): string {
  const labels: Record<InstallStatus, string> = {
    pending: msg('state.installStatusPending'),
    preparing: msg('state.installStatusPreparing'),
    installing: msg('state.installStatusInstalling'),
    extracting: msg('state.installStatusExtracting'),
    verifying: msg('state.installStatusVerifying'),
    waiting_for_user: msg('state.installStatusWaitingForUser'),
    completed: msg('state.installStatusCompleted'),
    failed: msg('common.error'),
    cancelled: msg('state.installStatusCancelled'),
    interrupted: msg('state.installStatusInterrupted'),
  };
  return labels[status];
}

export function installTypeLabels(type: InstallType): string {
  const labels: Record<InstallType, string> = {
    portable: msg('state.installTypePortable'),
    archive_zip: msg('state.installTypeArchiveZip'),
    archive_7z: msg('state.installTypeArchive7z'),
    archive_rar: msg('state.installTypeArchiveRar'),
    exe_installer: msg('state.installTypeExeInstaller'),
    msi_installer: msg('state.installTypeMsiInstaller'),
    console_image: msg('state.installTypeImage'),
    unknown: msg('state.installTypeUnknown'),
  };
  return labels[type];
}

const activeStatuses: InstallStatus[] = ['pending', 'preparing', 'installing', 'extracting', 'verifying'];

export function installActive(status: InstallStatus) {
  return activeStatuses.includes(status);
}

export function upsertInstallation(item: Installation) {
  installations.update((list) => {
    const index = list.findIndex((i) => i.id === item.id);
    if (index < 0) return [...list, item];
    const next = [...list];
    next[index] = item;
    return next;
  });
}

export async function initInstalls(signal?: AbortSignal) {
  const { on, loadInto, dispose } = listenFirst(signal);
  if (inWails) {
    on(AppEvents.InstallStarted, (event) => {
      if (hasEnumFields(event.data, 'status', 'type')) upsertInstallation(event.data);
    });
    on(AppEvents.InstallUpdated, (event) => {
      if (hasEnumFields(event.data, 'status', 'type')) upsertInstallation(event.data);
    });
    on(AppEvents.InstallCompleted, (event) => {
      const item = event.data;
      if (!hasEnumFields(item, 'status', 'type')) return;
      upsertInstallation(item);
      toast(msg('state.installCompletedToast', { name: item.name }), 'success');
    });
    on(AppEvents.InstallFailed, (event) => {
      const item = event.data;
      if (!hasEnumFields(item, 'status', 'type')) return;
      upsertInstallation(item);
      toast(msg('state.installFailedToast', { name: item.name, error: installErrorText(item.error) }), 'danger');
    });
    on(AppEvents.InstallCancelled, (event) => {
      if (hasEnumFields(event.data, 'status', 'type')) upsertInstallation(event.data);
    });
    on(AppEvents.InstallRemoved, (event) => {
      const { id } = event.data;
      installations.update((list) => list.filter((i) => i.id !== id));
    });
  }
  await loadInto(listInstallations, installations.set);
  return dispose;
}
