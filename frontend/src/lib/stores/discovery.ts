import * as AppEvents from '../../../bindings/events';
import { writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import {
  isScanning,
  scanInstalledGames,
  type DiscoveryProgress,
  type DiscoveryResult,
} from '../services/discovery';
import { msg } from '../i18n';

export const scanning = writable(false);
export const scanProgress = writable<DiscoveryProgress>({ processed: 0, total: 0 });
export const lastScan = writable<DiscoveryResult | null>(null);

export async function initDiscovery() {
  if (!inWails) return;
  const { on, load } = listenFirst();

  on(AppEvents.DiscoveryStarted, (event) => {
    const data = event.data as DiscoveryProgress | undefined;
    scanning.set(true);
    scanProgress.set({ processed: 0, total: data?.total ?? 0 });
  });
  on(AppEvents.DiscoveryProgress, (event) => {
    const data = event.data as DiscoveryProgress | undefined;
    if (data) scanProgress.set(data);
  });
  on(AppEvents.DiscoveryCompleted, (event) => {
    scanning.set(false);
    lastScan.set((event.data as DiscoveryResult) ?? null);
  });
  scanning.set(await load(isScanning));
}

export async function rescan(): Promise<DiscoveryResult> {
  scanning.set(true);
  scanProgress.set({ processed: 0, total: 0 });
  try {
    return await scanInstalledGames();
  } finally {
    scanning.set(false);
  }
}

export function scanSummary(result: DiscoveryResult): string {
  const parts = [msg('state.discoveryFound', { count: result.candidates })];
  if (result.added > 0) parts.push(msg('state.discoveryAdded', { count: result.added }));
  if (result.updated > 0) parts.push(msg('state.discoveryUpdated', { count: result.updated }));
  if (result.known > 0) parts.push(msg('state.discoveryKnown', { count: result.known }));
  if (result.skipped > 0) parts.push(msg('state.discoverySkipped', { count: result.skipped }));
  if (result.errors > 0) parts.push(msg('state.discoveryErrors', { count: result.errors }));
  return parts.join(' · ');
}
