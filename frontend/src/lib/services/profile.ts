import { Service as ProfileService } from '../../../bindings/typhon/internal/profile';
import { desktopCall } from './bridge';
import type { GenreBreakdown } from './social';

export interface GameRef {
  archived?: boolean;
  id: string;
  title: string;
  cover: string;
  canonicalGameId?: string;
  playtimeSeconds: number;
  status: string;
  statusAt?: string | null;
}

export interface ProfileStats {
  games: number;
  hours: number;
  completed: number;
  playing: number;
  monthSeconds: number;
  monthGames: number;
  monthCompleted: number;
}

export interface PlayingEntry {
  game: GameRef;
  recentSeconds: number;
}

export interface ActivityEntry {
  game: GameRef;
  seconds: number;
}

export interface ActivityDay {
  date: string;
  entries: ActivityEntry[];
}

export interface ShowcaseBlock {
  kind: string;
  games: GameRef[];
}

export interface LayoutGame {
  game?: GameRef;
  error?: string;
}

export interface ProfileSnapshot {
  stats: ProfileStats;
  playing: PlayingEntry[];
  activity: ActivityDay[];
  running: GameRef[];
  showcase: ShowcaseBlock[];
  genres: GenreBreakdown;
  fingerprint: { hours: number; games: number; completed: number };
  layoutGames: Record<string, LayoutGame>;
}

export const EMPTY_SNAPSHOT: ProfileSnapshot = {
  stats: { games: 0, hours: 0, completed: 0, playing: 0, monthSeconds: 0, monthGames: 0, monthCompleted: 0 },
  playing: [],
  activity: [],
  running: [],
  showcase: [],
  genres: { genres: [], other: 0, unknown: 0 },
  fingerprint: { hours: 0, games: 0, completed: 0 },
  layoutGames: {},
};

export function getProfileSnapshot(): Promise<ProfileSnapshot> {
  return desktopCall(
    async () => (await ProfileService.Snapshot()) as unknown as ProfileSnapshot,
    async () => EMPTY_SNAPSHOT,
  );
}

export function getProfilePreview(): Promise<ProfileSnapshot> {
  return desktopCall(
    async () => (await ProfileService.Preview()) as unknown as ProfileSnapshot,
    async () => EMPTY_SNAPSHOT,
  );
}

export function igdbIdsOf(canonicalGameIds: string[]): Promise<Record<string, string>> {
  return desktopCall(
    async () => {
      if (canonicalGameIds.length === 0) return {};
      return ((await ProfileService.IGDBIDs(canonicalGameIds)) ?? {}) as Record<string, string>;
    },
    async () => ({}),
  );
}
