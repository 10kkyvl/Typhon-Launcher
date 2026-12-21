import { toMetadataView } from './metadataWire';
import { Service as MetadataService } from '../../../bindings/typhon/internal/metadata';
import { get } from 'svelte/store';
import { locale } from '../i18n/locale';
import { errorCode } from '../i18n/errors';
import { desktopCall, desktopListener, requireDesktop } from './bridge';
import type { CatalogGame } from './sources';

export interface MediaAsset {
  id: string;
  gameId: string;
  type: 'cover' | 'screenshot' | 'artwork';
  sourceUrl: string;
  path: string;
  url?: string;
  width: number;
  height: number;
  createdAt: string;
}

export interface MetadataCandidate {
  providerId: string;
  title: string;
  releaseYear?: number;
  developer?: string;
  thumb?: string;
  confidence: number;
}

export interface GameArt {
  cover: string;
  hero: string;
  logo?: string;
  /** The hero is the tall cover standing in for a missing wide picture. */
  heroIsPoster: boolean;
}

export type MetadataMatch = 'idle' | 'searching' | 'unmatched' | 'failed' | 'skipped';

export interface SteamRequirement {
  label: string;
  value: string;
}

export interface SteamDlc {
  appId: number;
  name: string;
}

export interface SteamInfo {
  appId: number;
  url: string;
  requirements?: {
    minimum?: SteamRequirement[] | null;
    recommended?: SteamRequirement[] | null;
  } | null;
  dlc?: SteamDlc[] | null;
  controller?: string | null;
  metacritic?: number | null;
  recommendations?: number | null;
}

export interface SavePaths {
  pageUrl: string;
  windows: string[] | null;
  source: string;
  license: string;
  via?: string;
}

export interface MetadataView {
  game: CatalogGame;
  cover: string;
  hero: string;
  logo?: string;
  heroIsPoster: boolean;
  screenshots: MediaAsset[];
  resolved: boolean;
  stale: boolean;
  provider: string;
  match: MetadataMatch;
  storeLinks?: Record<string, string> | null;
  steam?: SteamInfo | null;
}

export type StoreId = 'steam' | 'gog' | 'epic';

export const STORE_ORDER: readonly StoreId[] = ['steam', 'gog', 'epic'];

export function storeEntries(links: Record<string, string> | null | undefined): StoreId[] {
  if (!links) return [];
  return STORE_ORDER.filter((store) => Boolean(links[store]));
}

let languageQueue: Promise<void> = Promise.resolve();
desktopListener(() => locale.subscribe((language) => {
  languageQueue = languageQueue.catch(() => {}).then(() => MetadataService.SetLanguage(language));
}));
async function syncLanguage() {
  await languageQueue;
  await MetadataService.SetLanguage(get(locale));
}

const emptyView = (gameId: string): MetadataView => ({
  game: { id: gameId, title: '', sortTitle: '', createdAt: '' },
  cover: '',
  hero: '',
  heroIsPoster: false,
  screenshots: [],
  resolved: false,
  stale: false,
  provider: '',
  match: 'idle',
});

const unknownGame = (err: unknown) => errorCode(err) === 'catalog.game_not_found';

export function isMetadataAvailable(): Promise<boolean> {
  return desktopCall(
    async () => {
      await syncLanguage();
      return await MetadataService.Available();
    },
    async () => false,
  );
}

export function getMetadataView(gameId: string): Promise<MetadataView> {
  return desktopCall(
    async () => {
      await syncLanguage();
      try {
        return toMetadataView(await MetadataService.GetView(gameId));
      } catch (err) {
        if (unknownGame(err)) return emptyView(gameId);
        throw err;
      }
    },
    async () => emptyView(gameId),
  );
}

export function getGameArt(gameIds: string[]): Promise<Record<string, GameArt>> {
  return desktopCall(
    async () => {
      if (gameIds.length === 0) return {};
      await syncLanguage();
      return ((await MetadataService.GetArt(gameIds)) ?? {}) as unknown as Record<string, GameArt>;
    },
    async () => ({}),
  );
}

export function ensureArt(gameIds: string[]): Promise<string[]> {
  return desktopCall(
    async () => {
      if (gameIds.length === 0) return gameIds;
      await syncLanguage();
      return (await MetadataService.EnsureArt(gameIds)) ?? [];
    },
    async () => gameIds,
  );
}

export function findMetadataCandidates(gameId: string): Promise<MetadataCandidate[]> {
  return desktopCall(
    async () => {
      await syncLanguage();
      return ((await MetadataService.FindCandidates(gameId)) ?? []) as unknown as MetadataCandidate[];
    },
    async () => [],
  );
}

export function searchMetadataCandidates(query: string): Promise<MetadataCandidate[]> {
  return desktopCall(
    async () => {
      await syncLanguage();
      return ((await MetadataService.SearchCandidates(query)) ?? []) as unknown as MetadataCandidate[];
    },
    async () => [],
  );
}

export async function applyMetadataMatch(gameId: string, providerId: string): Promise<MetadataView> {
  requireDesktop();
  await syncLanguage();
  return toMetadataView(await MetadataService.ApplyMatch(gameId, providerId));
}

export async function dismissMetadataMatch(gameId: string): Promise<MetadataView> {
  requireDesktop();
  await syncLanguage();
  return toMetadataView(await MetadataService.DismissMatch(gameId));
}

export async function refreshMetadata(gameId: string): Promise<MetadataView> {
  requireDesktop();
  await syncLanguage();
  return toMetadataView(await MetadataService.Refresh(gameId));
}

export function ensureMetadataFresh(gameId: string): Promise<boolean> {
  return desktopCall(
    async () => {
      await syncLanguage();
      try {
        return await MetadataService.EnsureFresh(gameId);
      } catch (err) {
        if (unknownGame(err)) return false;
        throw err;
      }
    },
    async () => false,
  );
}

export async function openStoreLink(gameId: string, store: StoreId): Promise<void> {
  requireDesktop();
  await MetadataService.OpenStoreLink(gameId, store);
}

export type ReferenceKind = 'pcgamingwiki' | 'howlongtobeat' | 'steamdlc';

export async function openReferenceLink(gameId: string, kind: ReferenceKind, appId = 0): Promise<void> {
  requireDesktop();
  await MetadataService.OpenReferenceLink(gameId, kind, appId);
}

export function getSavePaths(gameId: string): Promise<SavePaths | null> {
  return desktopCall(
    async () => {
      try {
        return (await MetadataService.SavePaths(gameId)) as unknown as SavePaths;
      } catch (err) {
        if (errorCode(err) === 'metadata.no_save_data') return null;
        throw err;
      }
    },
    async () => null,
  );
}
