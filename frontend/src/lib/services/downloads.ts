import { get } from 'svelte/store';
import { locale } from '../i18n/locale';
import { Manager } from '../../../bindings/typhon/internal/download';
import { withFiles } from '../utils/downloadFiles';
import { desktopCall, desktopEffect, requireDesktop } from './bridge';

export type DownloadStatus =
  | 'queued'
  | 'metadata'
  | 'downloading'
  | 'paused'
  | 'verifying'
  | 'completed'
  | 'failed';

export interface FileState {
  path: string;
  size: number;
  selected: boolean;
  bytesDone: number;
}

export type DownloadPurpose = 'update' | 'repair';

export interface DownloadOrigin {
  releaseId?: string;
  sourceId?: string;
  distributionId?: string;
  releaseUploadedAt?: string | null;
  gameId?: string;
  version?: string;
  purpose?: DownloadPurpose | '';
  updatePlanId?: string;
  libraryId?: string;
  autoInstall?: boolean | null;
  elevateAhead?: boolean;
  platform?: string;
  title?: string;
  cover?: string;
}

export interface Download {
  id: string;
  name: string;
  type: string;
  source: string;
  infoHash: string;
  destination: string;
  status: DownloadStatus;
  progress: number;
  downloaded: number;
  total: number;
  downloadSpeed: number;
  uploadSpeed: number;
  etaSeconds: number;
  seeders: number;
  peers: number;
  files: FileState[];
  seeding: boolean;
  stalled?: boolean;
  stalledSince?: string | null;
  ignoreSchedule?: boolean;
  /** Its payload has no folder of its own: Go cannot tell its files from others in the destination. */
  flat?: boolean;
  /** Written into an installed game's folder (an update or a repair). */
  inPlace?: boolean;
  addedAt: string;
  completedAt: string | null;
  error: string;
  origin: DownloadOrigin;
}

export function gamePageId(d: Download): string {
  return d.origin.gameId || d.origin.libraryId || '';
}

export interface TorrentInfo {
  infoHash: string;
  name: string;
  totalBytes: number;
  files: FileState[];
}

export function listDownloads(): Promise<Download[]> {
  return desktopCall(
    async () => (((await Manager.List()) ?? []) as unknown as Download[]).map(withFiles),
    async () => [],
  );
}

export async function getDownload(id: string): Promise<Download> {
  requireDesktop();
  return withFiles((await Manager.Get(id)) as unknown as Download);
}

export async function fetchMetadata(source: string): Promise<TorrentInfo> {
  requireDesktop();
  return withFiles((await Manager.FetchMetadata(source)) as unknown as TorrentInfo);
}

export function discardMetadata(infoHash: string): Promise<void> {
  return desktopEffect(() => Manager.DiscardMetadata(infoHash));
}

export function cancelFetchMetadata(source: string): Promise<void> {
  return desktopEffect(() => Manager.CancelFetchMetadata(source));
}

export async function startDownload(
  infoHash: string,
  destination: string,
  selectedIndices: number[],
): Promise<Download> {
  requireDesktop();
  return withFiles((await Manager.StartDownload(infoHash, destination, selectedIndices)) as unknown as Download);
}

export async function startDownloadFrom(
  infoHash: string,
  destination: string,
  selectedIndices: number[],
  origin: DownloadOrigin,
): Promise<Download> {
  requireDesktop();
  return withFiles(
    (await Manager.StartDownloadFrom(infoHash, destination, selectedIndices, origin as never)) as unknown as Download,
  );
}

export function selectTorrentFile(): Promise<string> {
  return desktopCall(async () => await Manager.AddTorrentSelectFile(get(locale)), async () => '');
}

export async function pauseDownload(id: string): Promise<void> {
  requireDesktop();
  await Manager.Pause(id);
}

export async function resumeDownload(id: string): Promise<void> {
  requireDesktop();
  await Manager.Resume(id);
}

export async function cancelDownload(id: string): Promise<void> {
  requireDesktop();
  await Manager.Cancel(id);
}

export async function removeDownload(id: string): Promise<void> {
  requireDesktop();
  await Manager.Remove(id);
}

export async function deleteDownloadData(id: string): Promise<void> {
  requireDesktop();
  await Manager.DeleteData(id);
}

export async function moveDownloadUp(id: string): Promise<void> {
  requireDesktop();
  await Manager.MoveUp(id);
}

export async function moveDownloadDown(id: string): Promise<void> {
  requireDesktop();
  await Manager.MoveDown(id);
}

/** Puts a queued download at `position` among the queued downloads (Go clamps a place past either end). */
export async function moveDownloadTo(id: string, position: number): Promise<void> {
  requireDesktop();
  await Manager.MoveTo(id, position);
}

export async function forceStartDownload(id: string): Promise<void> {
  requireDesktop();
  await Manager.ForceStart(id);
}

export async function downloadNow(id: string): Promise<void> {
  requireDesktop();
  await Manager.DownloadNow(id);
}

export async function getDownloadFiles(id: string, offset: number, limit: number) {
  requireDesktop();
  const page = await Manager.GetFilePage(id, offset, limit);
  return { offset: page.offset, total: page.total, files: page.files ?? [] };
}
