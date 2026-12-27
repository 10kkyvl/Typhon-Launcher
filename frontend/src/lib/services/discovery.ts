import { Service as DiscoveryService } from '../../../bindings/typhon/internal/discovery';
import { desktopCall, requireDesktop } from './bridge';

export interface DiscoveryProblem {
  path: string;
  reason: string;
}

export interface DiscoveryResult {
  roots: number;
  rootsSkipped: number;
  candidates: number;
  added: number;
  updated: number;
  known: number;
  skipped: number;
  errors: number;
  cancelled: boolean;
  problems?: DiscoveryProblem[] | null;
}

export interface DiscoveryProgress {
  processed: number;
  total: number;
}

export async function scanInstalledGames(): Promise<DiscoveryResult> {
  requireDesktop();
  return (await DiscoveryService.Scan()) as unknown as DiscoveryResult;
}

export async function cancelScan(): Promise<void> {
  requireDesktop();
  await DiscoveryService.CancelScan();
}

export function isScanning(): Promise<boolean> {
  return desktopCall(async () => await DiscoveryService.Scanning(), async () => false);
}
