import { get } from 'svelte/store';
import { CancelError } from '@wailsio/runtime';
import { locale } from '../i18n/locale';
import { errorCode } from '../i18n/errors';
import { Service as SourcesService } from '../../../bindings/typhon/internal/sources';
import { Service as CatalogService, type Game as WireGame, type GamePage as WirePage } from '../../../bindings/typhon/internal/catalog';
import { inWails } from './backend';

export type SourceType = 'url' | 'file';
export type SourceStatus = 'active' | 'disabled' | 'error' | 'updating';
export type SourceHealth = 'healthy' | 'warning' | 'error';
export type MatchStatus = 'matched' | 'review' | 'unmatched';
export type Availability = 'available' | 'removed';

export interface Source {
  id: string;
  name: string;
  type: SourceType;
  url: string;
  path?: string;
  enabled: boolean;
  status: SourceStatus;
  health: SourceHealth;
  lastUpdatedAt: string | null;
  lastError: string;
  fingerprint: string;
  feedVersion: number;
  insecure?: boolean;
  entries: number;
  invalid: number;
  matched: number;
  review: number;
  unmatched: number;
  warnings?: string[];
  createdAt: string;
}

export type ConsolePlatform = 'ps1' | 'ps2' | 'psp' | 'ps3' | 'vita' | 'ps4';

export interface Release {
  id: string;
  sourceId: string;
  distributionId?: string;
  kind?: 'release' | 'patch';
  rawTitle: string;
  title: string;
  normalizedTitle: string;
  canonicalGameId: string | null;
  version: string;
  rawVersion?: string;
  fromVersion?: string;
  toVersion?: string;
  sequence?: number;
  edition?: string;
  platform?: ConsolePlatform;
  languages?: string[];
  year?: number;
  tags?: string[];
  repacker?: string;
  dlcCount?: number;
  size: number;
  sizeUnknown?: boolean;
  uploadedAt: string | null;
  uris: string[];
  infoHash?: string;
  matchStatus: MatchStatus;
  matchConfidence: number;
  matchMethod: string;
  availability: Availability;
  locked?: boolean;
  ignored?: boolean;
  new?: boolean;
  firstSeenAt: string;
  lastSeenAt: string;
  createdAt: string;
}

export interface SourceRef {
  releaseId: string;
  sourceId: string;
  sourceName: string;
}

export interface ReleaseView {
  release: Release;
  sourceName: string;
  gameTitle: string;
}

export interface ReleaseGroup {
  release: Release;
  sourceName: string;
  duplicates?: SourceRef[];
}

export interface ReleaseQuery {
  sourceId?: string;
  search?: string;
  status?: string;
  sort?: string;
  page?: number;
  pageSize?: number;
}

export interface ReleasePage {
  items: ReleaseView[];
  total: number;
  page: number;
  pageSize: number;
}

export interface SourcePreview {
  name: string;
  type: SourceType;
  url: string;
  path?: string;
  feedVersion: number;
  entries: number;
  invalid: number;
  games: number;
  known: number;
  unknown: number;
  insecure?: boolean;
  warnings?: string[];
  fingerprint: string;
  duplicate: boolean;
}

export interface RefreshSummary {
  sourceId: string;
  name: string;
  entries: number;
  invalid: number;
  added: number;
  updated: number;
  removed: number;
  restored: number;
  matched: number;
  review: number;
  unmatched: number;
  new: number;
  notModified: boolean;
  durationMs: number;
}

export interface SourceDetails {
  source: Source;
  total: number;
  available: number;
  removed: number;
  new: number;
  ignored: number;
}

export type MatchMethod = 'external_id' | 'override' | 'exact_title' | 'alias' | 'fuzzy' | 'provisional' | 'none' | 'server_title';

export interface MatchCandidate {
  gameId: string;
  title: string;
  year?: number;
  score: number;
  method: MatchMethod;
  platforms?: string[] | null;
  source?: 'server' | 'local';
  inCatalog?: boolean;
}

export interface CatalogExternalIDs {
  steam?: string;
  igdb?: string;
  gog?: string;
  [provider: string]: string | undefined;
}

export interface CatalogGame {
  id: string;
  title: string;
  sortTitle: string;
  coverUrl?: string;
  serverId?: string;
  parentId?: string;
  externalIds?: CatalogExternalIDs;
  providerLinks?: Record<string, string[]>;
  aliasIds?: string[];
  releaseYear?: number;
  developer?: string;
  publisher?: string;
  aliases?: string[];
  provisional?: boolean;
  createdAt: string;
  gameType?: string;
  rating?: number;
  ratingCount?: number;
  popularitySource?: string;
  releaseDate?: string;
  summary?: string;
  genres?: string[];
  themes?: string[];
  platforms?: string[];
  coverAssetId?: string;
  heroAssetId?: string;
  metadataUpdatedAt?: string;
}

// Доля машин, на которых игра запустилась. Считается на сервере по одному
// голосу с машины; долю выводит интерфейс, он же решает, показывать её или
// сказать, что данных мало.
export interface CompatInfo {
  works: number;
  total: number;
}

// CompatOnlyWorking повторяет значение из internal/catalog: фильтр применяется
// в Go, до нарезки на страницы.
export const compatOnlyWorking = 'works';

export interface CatalogQuery {
  stable?: boolean;
  snapshot?: string;
  hideLibrary?: boolean;
  hideNotInterested?: boolean;
  excludeIds?: string[];
  revision?: number;
  platform?: string;
  kind?: string;
  search?: string;
  genre?: string;
  sort?: string;
  compat?: string;
  page?: number;
  pageSize?: number;
  allowStale?: boolean;
}

export interface CatalogPage {
  personalizationFallback?: boolean;
  snapshot?: string;
  facets?: GenreFacet[];
  platforms?: GenreFacet[];
  revision?: number;
  offline?: boolean;
  stale?: boolean;
  key?: string;
  providers?: {
    provider: string;
    complete: boolean;
    updatedAt?: string;
    records: number;
    links?: {complete: boolean; processed: number; records: number; updatedAt?: string};
  }[];
  items: CatalogGame[];
  compat?: Record<string, CompatInfo>;
  total: number;
  page: number;
  pageSize: number;
}

export interface GenreFacet {
  label: string;
  count: number;
}

export interface ReleaseDownloadRequest {
  uri: string;
  name: string;
  releaseId: string;
  sourceId: string;
  distributionId?: string;
  releaseUploadedAt?: string;
  gameId: string;
  version?: string;
}

const unavailable = () => new Error('unavailable in browser');

const emptyPage = (query: ReleaseQuery): ReleasePage => ({
  items: [],
  total: 0,
  page: query.page ?? 1,
  pageSize: query.pageSize ?? 50,
});

export async function listSources(): Promise<Source[]> {
  if (!inWails) return [];
  return ((await SourcesService.ListSources()) ?? []) as unknown as Source[];
}

export async function getSourceDetails(id: string): Promise<SourceDetails> {
  if (!inWails) throw unavailable();
  return (await SourcesService.GetSourceDetails(id)) as unknown as SourceDetails;
}

export async function testSource(url: string): Promise<SourcePreview> {
  if (!inWails) throw unavailable();
  return (await SourcesService.TestSource(url)) as unknown as SourcePreview;
}

export async function addSource(url: string): Promise<Source> {
  if (!inWails) throw unavailable();
  return (await SourcesService.AddSource(url)) as unknown as Source;
}

export async function testSourceFile(path: string): Promise<SourcePreview> {
  if (!inWails) throw unavailable();
  return (await SourcesService.TestSourceFile(path)) as unknown as SourcePreview;
}

export async function addSourceFile(path: string): Promise<Source> {
  if (!inWails) throw unavailable();
  return (await SourcesService.AddSourceFile(path)) as unknown as Source;
}

export async function selectFeedFile(): Promise<string> {
  if (!inWails) throw unavailable();
  return (await SourcesService.SelectFeedFile(get(locale))) ?? '';
}

export function sourceLocation(source: Pick<Source, 'type' | 'url' | 'path'>): string {
  return source.type === 'file' ? (source.path ?? '') : source.url;
}

export async function removeSource(id: string): Promise<void> {
  if (!inWails) throw unavailable();
  await SourcesService.RemoveSource(id);
}

export async function setSourceEnabled(id: string, enabled: boolean): Promise<void> {
  if (!inWails) throw unavailable();
  await SourcesService.SetSourceEnabled(id, enabled);
}

export async function refreshSource(id: string): Promise<RefreshSummary> {
  if (!inWails) throw unavailable();
  return (await SourcesService.RefreshSource(id)) as unknown as RefreshSummary;
}

export async function refreshAllSources(): Promise<RefreshSummary[]> {
  if (!inWails) throw unavailable();
  return ((await SourcesService.RefreshAll()) ?? []) as unknown as RefreshSummary[];
}

export async function queryReleases(query: ReleaseQuery): Promise<ReleasePage> {
  if (!inWails) return emptyPage(query);
  const payload = {
    sourceId: query.sourceId ?? '',
    search: query.search ?? '',
    status: query.status ?? 'all',
    sort: query.sort ?? '',
    page: query.page ?? 1,
    pageSize: query.pageSize ?? 50,
  };
  return (await SourcesService.QueryReleases(payload as never)) as unknown as ReleasePage;
}

export async function getReleasesForGame(gameId: string): Promise<ReleaseGroup[]> {
  if (!inWails) return [];
  return ((await SourcesService.GetReleasesForGame(gameId)) ?? []) as unknown as ReleaseGroup[];
}

export type RelatedRelation = 'original' | 'base' | 'remake' | 'remaster' | 'expanded' | 'port' | 'edition' | 'update';

export interface RelatedGame {
  id: string;
  title: string;
  gameType?: string;
  relation: RelatedRelation;
  releaseYear?: number | null;
  platforms?: string[] | null;
  coverUrl?: string;
}

export interface RelatedReleases {
  game: RelatedGame;
  gameId?: string;
  onPc: boolean;
  groups: ReleaseGroup[];
}

export async function getRelatedReleases(gameId: string): Promise<RelatedReleases[]> {
  if (!inWails) return [];
  const list = (await SourcesService.GetRelatedReleases(gameId)) ?? [];
  return list.map((item) => ({ ...item, groups: item.groups ?? [] })) as unknown as RelatedReleases[];
}

export async function getReleasesForTitle(title: string): Promise<ReleaseGroup[]> {
  if (!inWails) return [];
  return ((await SourcesService.GetReleasesForTitle(title)) ?? []) as unknown as ReleaseGroup[];
}

export async function getMatchCandidates(releaseId: string): Promise<MatchCandidate[]> {
  if (!inWails) return [];
  return ((await SourcesService.GetCandidates(releaseId)) ?? []) as unknown as MatchCandidate[];
}

export type SimilarReason = 'ambiguous' | 'none' | 'too_many' | 'platform' | '';

export interface SimilarRelease extends ReleaseView {
  matchedCandidate: { id: string; title: string; year: number };
  reason: SimilarReason;
}

export async function similarReleases(gameId: string, familyIds: string[]): Promise<SimilarRelease[]> {
  if (!inWails) return [];
  return ((await SourcesService.SimilarReleases(gameId, familyIds)) ?? []) as unknown as SimilarRelease[];
}

export async function confirmMatch(releaseId: string, gameId: string): Promise<void> {
  if (!inWails) throw unavailable();
  await SourcesService.ConfirmMatch(releaseId, gameId);
}

export async function ignoreRelease(releaseId: string, ignored: boolean): Promise<void> {
  if (!inWails) throw unavailable();
  await SourcesService.IgnoreRelease(releaseId, ignored);
}

export async function acknowledgeNewReleases(sourceId: string): Promise<void> {
  if (!inWails) return;
  await SourcesService.AcknowledgeNew(sourceId);
}

export async function prepareReleaseDownload(releaseId: string): Promise<ReleaseDownloadRequest> {
  if (!inWails) throw unavailable();
  return (await SourcesService.PrepareDownload(releaseId)) as unknown as ReleaseDownloadRequest;
}

export async function getRelease(releaseId: string): Promise<ReleaseView | null> {
  if (!inWails) return null;
  try {
    return (await SourcesService.GetRelease(releaseId)) as unknown as ReleaseView;
  } catch (err) {
    if (errorCode(err) === 'sources.release_not_found') return null;
    throw err;
  }
}

export async function searchGames(query: string, limit = 20): Promise<CatalogGame[]> {
  if (!inWails) return [];
  return (await queryCatalogGames({ search: query, kind: 'all', page: 1, pageSize: limit })).items;
}

function presentValues<T>(entries: Record<string, T | null | undefined>): Record<string, T> {
  return Object.fromEntries(Object.entries(entries).filter((pair): pair is [string, T] => pair[1] != null));
}

function toCatalogGame(game: WireGame): CatalogGame {
  return {
    ...game,
    externalIds: game.externalIds && { ...game.externalIds },
    providerLinks: game.providerLinks ? presentValues(game.providerLinks) : undefined,
    aliasIds: game.aliasIds ?? undefined,
    aliases: game.aliases ?? undefined,
    releaseYear: game.releaseYear ?? undefined,
    releaseDate: game.releaseDate ?? undefined,
    rating: game.rating ?? undefined,
    ratingCount: game.ratingCount ?? undefined,
    genres: game.genres ?? undefined,
    themes: game.themes ?? undefined,
    platforms: game.platforms ?? undefined,
    metadataUpdatedAt: game.metadataUpdatedAt ?? undefined,
  };
}

/** A background refresh sends the same page as BrowseGames, including nil slices. */
export function toCatalogPage(page: WirePage): CatalogPage {
  return {
    ...page,
    items: (page.items ?? []).map(toCatalogGame),
    facets: page.facets ?? [],
    platforms: page.platforms ?? [],
    compat: presentValues(page.compat ?? {}),
    stale: page.stale === true,
    key: page.key ?? '',
    providers: page.providers?.map((provider) => ({
      ...provider,
      updatedAt: provider.updatedAt ?? undefined,
      links: provider.links ? { ...provider.links, updatedAt: provider.links.updatedAt ?? undefined } : undefined,
    })),
  };
}

export async function getCatalogGame(id: string): Promise<CatalogGame | null> {
  if (!inWails) return null;
  try {
    return toCatalogGame(await CatalogService.GetGame(id));
  } catch (err) {
    if (errorCode(err) === 'catalog.game_not_found') return null;
    throw err;
  }
}

export async function queryCatalogGames(query: CatalogQuery, signal?: AbortSignal): Promise<CatalogPage> {
  const page = query.page ?? 1;
  const pageSize = query.pageSize ?? 60;
  if (!inWails) return { items: [], total: 0, page, pageSize };
  const payload = {
    snapshot: query.snapshot ?? '',
    hideLibrary: query.hideLibrary ?? false,
    hideNotInterested: query.hideNotInterested ?? false,
    excludeIds: query.excludeIds ?? [],
    revision: query.revision ?? 0,
    platform: query.platform ?? '',
    kind: query.kind ?? '',
    search: query.search ?? '',
    genre: query.genre ?? '',
    sort: query.sort ?? '',
    compat: query.compat ?? '',
    page,
    pageSize,
    ...(query.allowStale === true ? { allowStale: true } : {}),
  };
  const call = CatalogService.BrowseGames(payload);
  return toCatalogPage(await (signal ? call.cancelOn(signal) : call));
}

export function isCancelledRequest(err: unknown): boolean {
  return err instanceof CancelError;
}

export async function getGenreFacets(): Promise<GenreFacet[]> {
  if (!inWails) return [];
  return ((await CatalogService.GenreFacets()) ?? []) as unknown as GenreFacet[];
}

export async function openByIGDB(igdbId: number, title: string): Promise<CatalogGame> {
  if (!inWails) throw unavailable();
  return toCatalogGame(await CatalogService.OpenByIGDB(String(igdbId), title));
}

export async function getCatalogGames(ids: string[]): Promise<CatalogGame[]> {
  if (!inWails || ids.length === 0) return [];
  return ((await CatalogService.GetGames(ids)) ?? []).map(toCatalogGame);
}
