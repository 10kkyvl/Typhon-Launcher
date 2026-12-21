import { Service as LanService } from '../../../bindings/typhon/internal/lan';
import { desktopCall, requireDesktop } from './bridge';

export interface Peer {
  id: string;
  host: string;
  addr: string;
  port: number;
  lastSeen: string;
}

export interface Offer {
  peerId: string;
  host: string;
  addr: string;
  port: number;
  gameId: string;
  title: string;
  version: string;
  exe: string;
  sizeBytes: number;
  infoHash: string;
  lastSeen: string;
}

export interface Share {
  gameId: string;
  title: string;
  version: string;
  exe: string;
  root: string;
  infoHash: string;
  sizeBytes: number;
  fingerprint: string;
  builtAt: string;
  enabled: boolean;
}

export interface Stats {
  announcesSent: number;
  announcesReceived: number;
  rejected: Record<string, number> | null;
  peersKnown: number;
  offersKnown: number;
  sharesActive: number;
}

export type TransferStatus = 'receiving' | 'completed' | 'failed' | 'cancelled';

export interface Transfer {
  id: string;
  infoHash: string;
  peerId: string;
  gameId: string;
  title: string;
  downloaded: number;
  total: number;
  status: TransferStatus;
  error?: string;
  startedAt: string;
  updatedAt: string;
}

export interface HashProgress {
  gameId: string;
  processedBytes: number;
  totalBytes: number;
  currentFile: string;
  done: boolean;
  error?: string;
}

const emptyStats: Stats = {
  announcesSent: 0,
  announcesReceived: 0,
  rejected: null,
  peersKnown: 0,
  offersKnown: 0,
  sharesActive: 0,
};

export function getPeers(): Promise<Peer[]> {
  return desktopCall(async () => ((await LanService.Peers()) ?? []) as unknown as Peer[], async () => []);
}

export function getOffers(): Promise<Offer[]> {
  return desktopCall(async () => ((await LanService.Available()) ?? []) as unknown as Offer[], async () => []);
}

export function getShares(): Promise<Share[]> {
  return desktopCall(async () => ((await LanService.Shares()) ?? []) as unknown as Share[], async () => []);
}

export function getStats(): Promise<Stats> {
  return desktopCall(async () => (await LanService.StatsOf()) as unknown as Stats, async () => ({ ...emptyStats }));
}

export async function share(gameId: string): Promise<Share> {
  requireDesktop();
  return (await LanService.Share(gameId)) as unknown as Share;
}

export async function unshare(gameId: string): Promise<void> {
  requireDesktop();
  await LanService.Unshare(gameId);
}

export async function receive(infoHash: string, peerId: string): Promise<Transfer> {
  requireDesktop();
  return (await LanService.Receive(infoHash, peerId)) as unknown as Transfer;
}

export async function cancel(id: string): Promise<void> {
  requireDesktop();
  await LanService.Cancel(id);
}
