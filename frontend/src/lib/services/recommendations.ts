import { Service as CatalogService } from '../../../bindings/typhon/internal/catalog';
import { desktopCall, requireDesktop } from './bridge';
import type { CatalogQuery } from './sources';
import type { Recommendation } from '../recommendations/display';

export type CatalogSort = 'auto' | 'popular' | 'for-you' | 'rating' | 'year' | 'title';
export interface RecommendationPreferences {
  defaultSort: string;
  genre: string;
  platform: string;
  kind: string;
  compatOnly: boolean;
  hideLibrary: boolean;
  hideNotInterested: boolean;
  notInterested: string[];
}
export interface RecommendationProfile {
  defaultSort: string;
  confidence: number;
  evidenceGames: number;
  evidencePlaytimeSeconds: number;
}
export interface DiscoveryResult {
  items: Recommendation[];
  fallback: boolean;
  profile: RecommendationProfile;
}
export const defaultPreferences = (): RecommendationPreferences => ({
  defaultSort: '', genre: '', platform: '', kind: '', compatOnly: false,
  hideLibrary: false, hideNotInterested: true, notInterested: [],
});
export const emptyProfile = (): RecommendationProfile => ({
  defaultSort: 'popular', confidence: 0, evidenceGames: 0, evidencePlaytimeSeconds: 0,
});

export function getRecommendationPreferences(): Promise<RecommendationPreferences> {
  return desktopCall(
    async () => {
      const result = await CatalogService.GetRecommendationPreferences();
      return { ...defaultPreferences(), ...result, notInterested: result.notInterested ?? [] } as RecommendationPreferences;
    },
    async () => defaultPreferences(),
  );
}
export async function saveRecommendationPreferences(prefs: RecommendationPreferences): Promise<void> {
  requireDesktop();
  await CatalogService.SaveRecommendationPreferences(prefs as never);
}
export function getRecommendationProfile(): Promise<RecommendationProfile> {
  return desktopCall(
    async () => await CatalogService.GetRecommendationProfile() as unknown as RecommendationProfile,
    async () => emptyProfile(),
  );
}
export async function setNotInterested(gameId: string, on: boolean): Promise<void> {
  requireDesktop();
  await CatalogService.SetNotInterested(gameId, on);
}
export function getDiscovery(query: CatalogQuery, refreshExcludeIds: string[] = []): Promise<DiscoveryResult> {
  return desktopCall(
    async () => {
      const result = await CatalogService.GetDiscovery({ ...query, refreshExcludeIds, limit: 5 } as never) as unknown as DiscoveryResult;
      return { ...result, items: result.items ?? [] };
    },
    async () => ({ items: [], fallback: false, profile: emptyProfile() }),
  );
}
