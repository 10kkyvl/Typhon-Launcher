import { Service as SocialService } from '../../../bindings/typhon/internal/social';
import { type AvatarFrame, type FrameImage, type NameStyle, type ProfileAppearance, type ProfileBlock, type ProfileBadge, AccountError, toAccountError } from './account';
import { desktopCall, desktopEffect, requireDesktop } from './bridge';
import type { ChatPeer } from './messaging';

// A friend list or profile keeps the frame inside its card, while the chat
// reads it from the peer itself, as the conversations list sends it.
export function chatPeerOf(user: UserCard & { appearance?: ProfileAppearance; avatarFrameImage?: FrameImage | null }): ChatPeer {
  return {
    id: user.id,
    username: user.username,
    displayName: user.displayName,
    avatarUrl: user.avatarUrl,
    avatarFrame: user.card?.avatarFrame ?? user.appearance?.avatarFrame,
    frameColor: user.card?.frameColor ?? user.appearance?.frameColor,
    frameImage: user.card?.frameImage ?? user.avatarFrameImage ?? null,
  };
}

export type Relation = 'self' | 'friend' | 'incoming' | 'outgoing' | 'none' | 'blocked';

export interface PlayerCardStyle {
  accent: string;
  avatarFrame: AvatarFrame;
  frameImage?: FrameImage | null;
  nameStyle: NameStyle;
  statusEmoji?: string;
  statusText?: string;
  theme?: string;
  customFrom?: string;
  customTo?: string;
  customAngle?: number;
  customPure?: boolean;
  nameColor?: string;
  frameColor?: string;
  coverUrl?: string;
  pinned?: GameCard | null;
}

export interface UserCard {
  id: string;
  username: string;
  displayName: string;
  avatarUrl: string;
  card?: PlayerCardStyle | null;
}

export interface PresenceView {
  status: string;
  gameId?: number | null;
  gameTitle?: string;
  since?: string | null;
  lastSeenAt?: string | null;
}

export interface FriendView extends UserCard {
  since: string;
  presence?: PresenceView | null;
}

export interface RequestView extends UserCard {
  createdAt: string;
  mutualCount: number;
  commonCount: number;
}

export interface FriendsPage {
  friends: FriendView[];
  incoming: RequestView[];
  outgoing: RequestView[];
}

export interface RequestsSignal {
  incoming: number;
}

export interface SendResult {
  request: RequestView;
  accepted: boolean;
}

export interface GameCard {
  igdbId: number;
  title: string;
  /** Портретная обложка: узкие плитки. */
  coverUrl: string;
  /** Горизонтальная обложка Steam или artwork IGDB под широкие слоты. Пуст, если
   * у игры такого кадра нет или бэкенд старый — тогда падаем на обложку. */
  heroUrl?: string;
}

export interface PlayedGame extends GameCard {
  playtimeSeconds?: number | null;
  status: string;
  favorite: boolean;
  lastPlayedAt: string | null;
}

export interface CommonGame extends GameCard {
  viewerOwned: boolean;
  targetOwned: boolean;
  viewerPlaytimeSeconds?: number | null;
  targetPlaytimeSeconds?: number | null;
  viewerLastPlayedAt?: string | null;
  targetLastPlayedAt?: string | null;
}

export interface CommonGamesPage {
  games: CommonGame[];
  next: string;
}

export interface CommonGames {
  count: number;
  games: CommonGame[];
}

export interface ReactionCount {
  emoji: string;
  count: number;
}

export const FEED_KINDS = ['completed', 'started', 'favorited', 'played', 'achievement', 'reviewed', 'planned'] as const;

export type FeedKind = (typeof FEED_KINDS)[number];

export function isFeedKind(kind: string): kind is FeedKind {
  return (FEED_KINDS as readonly string[]).includes(kind);
}

export interface FeedAchievement {
  key: string;
  name: string;
  iconUrl: string;
}

export interface FeedReview {
  id: number;
  recommended: boolean;
}

export interface ActivityView {
  id: number;
  kind: string;
  game: GameCard;
  createdAt: string;
  seconds: number;
  achievements: FeedAchievement[];
  review: FeedReview | null;
}

export interface FeedEvent {
  id: number;
  user: UserCard;
  kind: string;
  game: GameCard;
  createdAt: string;
  seconds: number;
  achievements: FeedAchievement[];
  review: FeedReview | null;
  reactions: ReactionCount[];
  mine: string[];
  note: string;
}

export interface FeedPage {
  events: FeedEvent[];
  next: number;
}

export interface StatsView {
  games: number;
  completed: number;
  hours?: number | null;
}

export interface ShowcaseBlock {
  kind: string;
  games: GameCard[];
}

export interface GenreShare {
  name: string;
  share: number;
}

export interface GenreBreakdown {
  genres: GenreShare[];
  other: number;
  unknown: number;
}

export interface FingerprintData extends GenreBreakdown {
  hours: number;
  games: number;
  completed: number;
}

export type PinnedGame = PlayedGame & { completedAt?: string | null };

export interface BlockData {
  error?: string;
  game?: PinnedGame;
  title?: string;
  games?: GameCard[];
  genres?: GenreShare[];
  other?: number;
  unknown?: number;
  hours?: number;
  completed?: number;
  year?: number;
  total?: number;
}

export interface PublicBlock extends ProfileBlock {
  data?: BlockData;
}

export interface PublicLayout {
  version: number;
  blocks: PublicBlock[];
}

export interface PublicProfile extends UserCard {
  badges?: string[];
  badgeDetails?: ProfileBadge[];
  appearance?: ProfileAppearance;
  avatarFrameImage?: FrameImage | null;
  statusEmoji?: string;
  statusText?: string;
  layout?: PublicLayout | null;
  autoGame?: GameCard | null;
  bio: string;
  relation: string;
  visibility: string;
  stats: StatsView | null;
  favorites: GameCard[];
  showcase: ShowcaseBlock[];
  recentlyPlayed: PlayedGame[];
  recentActivity: ActivityView[];
  common: CommonGames | null;
  mutualFriends: UserCard[];
  mutualCount: number;
  createdAt: string;
  presence?: PresenceView | null;
}

export interface GamesPage {
  games: PlayedGame[];
  next: string;
}

export interface GameFriend extends UserCard {
  playtimeSeconds?: number | null;
  status: string;
}

export interface GameFriends {
  played: GameFriend[];
  playingNow: UserCard[];
}

const unauthenticated = () => new AccountError('unauthenticated');

export function emptyFriendsPage(): FriendsPage {
  return { friends: [], incoming: [], outgoing: [] };
}

export function emptyFeedPage(): FeedPage {
  return { events: [], next: 0 };
}

export function emptyGameFriends(): GameFriends {
  return { played: [], playingNow: [] };
}

function list<T>(value: T[] | null | undefined): T[] {
  return value ?? [];
}

export function toFriendsPage(value: unknown): FriendsPage {
  const page = value as Partial<FriendsPage> | null;
  if (!page) return emptyFriendsPage();
  return {
    friends: list(page.friends),
    incoming: list(page.incoming),
    outgoing: list(page.outgoing),
  };
}

export function friends(): Promise<FriendsPage> {
  return desktopCall(
    async () => {
      try {
        return toFriendsPage(await SocialService.Friends());
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => emptyFriendsPage(),
  );
}

export function refresh(): Promise<void> {
  return desktopEffect(async () => {
    try {
      await SocialService.Refresh();
    } catch (err) {
      throw toAccountError(err);
    }
  });
}

export function kick(): Promise<void> {
  return desktopEffect(async () => {
    try {
      await SocialService.Kick();
    } catch (err) {
      throw toAccountError(err);
    }
  });
}

export async function sendRequest(query: string): Promise<SendResult> {
  requireDesktop(unauthenticated);
  try {
    const result = (await SocialService.SendRequest(query)) as unknown as SendResult | null;
    if (!result) throw new Error('server_error');
    return result;
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function accept(userId: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Accept(userId);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function decline(userId: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Decline(userId);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function unfriend(userId: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Unfriend(userId);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function block(userId: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Block(userId);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function unblock(userId: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Unblock(userId);
  } catch (err) {
    throw toAccountError(err);
  }
}

export function blocks(): Promise<UserCard[]> {
  return desktopCall(
    async () => {
      try {
        return list((await SocialService.Blocks()) as unknown as UserCard[] | null);
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => [],
  );
}

export async function friendCode(): Promise<string> {
  requireDesktop(unauthenticated);
  try {
    return await SocialService.FriendCode();
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function rotateFriendCode(): Promise<string> {
  requireDesktop(unauthenticated);
  try {
    return await SocialService.RotateFriendCode();
  } catch (err) {
    throw toAccountError(err);
  }
}

function toProfile(value: unknown): PublicProfile {
  const profile = value as (Partial<PublicProfile> & UserCard) | null;
  if (!profile) throw new Error('server_error');
  return {
    id: profile.id,
    username: profile.username,
    displayName: profile.displayName,
    avatarUrl: profile.avatarUrl,
    card: profile.card ?? null,
    badges: list(profile.badges),
    badgeDetails: list(profile.badgeDetails),
    appearance: profile.appearance,
    avatarFrameImage: profile.avatarFrameImage ?? null,
    statusEmoji: profile.statusEmoji ?? '',
    statusText: profile.statusText ?? '',
    layout: profile.layout ? { version: profile.layout.version, blocks: list(profile.layout.blocks) } : null,
    autoGame: profile.autoGame ?? null,
    bio: profile.bio ?? '',
    relation: profile.relation ?? 'none',
    visibility: profile.visibility ?? '',
    stats: profile.stats ?? null,
    favorites: list(profile.favorites),
    showcase: list(profile.showcase),
    recentlyPlayed: list(profile.recentlyPlayed),
    recentActivity: list(profile.recentActivity)
      .filter((item) => isFeedKind(item.kind))
      .map((item) => ({ ...item, ...extras(item) })),
    common: profile.common ?? null,
    mutualFriends: list(profile.mutualFriends),
    mutualCount: profile.mutualCount ?? 0,
    createdAt: profile.createdAt ?? '',
    presence: profile.presence ?? null,
  };
}

export async function profile(username: string): Promise<PublicProfile> {
  requireDesktop(unauthenticated);
  try {
    return toProfile(await SocialService.Profile(username));
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function profileByCode(code: string): Promise<PublicProfile> {
  requireDesktop(unauthenticated);
  try {
    return toProfile(await SocialService.ProfileByCode(code));
  } catch (err) {
    throw toAccountError(err);
  }
}

export function userGames(username: string, cursor = ''): Promise<GamesPage> {
  return desktopCall(
    async () => {
      try {
        const page = (await SocialService.UserGames(username, cursor)) as unknown as Partial<GamesPage> | null;
        return { games: list(page?.games), next: page?.next ?? '' };
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => ({ games: [], next: '' }),
  );
}

export function userCommon(username: string, cursor = ''): Promise<CommonGamesPage> {
  return desktopCall(
    async () => {
      try {
        const page = (await SocialService.UserCommon(username, cursor)) as unknown as Partial<CommonGamesPage> | null;
        return { games: list(page?.games), next: page?.next ?? '' };
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => ({ games: [], next: '' }),
  );
}

export function gameFriends(canonicalGameId: string): Promise<GameFriends> {
  return desktopCall(
    async () => {
      try {
        const page = (await SocialService.GameFriends(canonicalGameId)) as unknown as Partial<GameFriends> | null;
        return { played: list(page?.played), playingNow: list(page?.playingNow) };
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => emptyGameFriends(),
  );
}

function extras(item: {
  seconds?: number | null;
  achievements?: Partial<FeedAchievement>[] | null;
  review?: FeedReview | null;
}): Pick<FeedEvent, 'seconds' | 'achievements' | 'review'> {
  return {
    seconds: item.seconds ?? 0,
    achievements: list(item.achievements).map((a) => ({ key: a.key ?? '', name: a.name ?? '', iconUrl: a.iconUrl ?? '' })),
    review: item.review ?? null,
  };
}

export function feed(cursor = ''): Promise<FeedPage> {
  return desktopCall(
    async () => {
      try {
        const page = (await SocialService.Feed(cursor)) as unknown as Partial<FeedPage> | null;
        return {
          events: list(page?.events)
            .filter((event) => isFeedKind(event.kind))
            .map((event) => ({
            ...event,
            ...extras(event),
            reactions: list(event.reactions),
            mine: list(event.mine),
            note: event.note ?? '',
          })),
          next: page?.next ?? 0,
        };
      } catch (err) {
        throw toAccountError(err);
      }
    },
    async () => emptyFeedPage(),
  );
}

export async function react(id: string, emoji: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.React(id, emoji);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function unreact(id: string, emoji: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.Unreact(id, emoji);
  } catch (err) {
    throw toAccountError(err);
  }
}

export async function setNote(id: string, note: string): Promise<void> {
  requireDesktop(unauthenticated);
  try {
    await SocialService.SetNote(id, note);
  } catch (err) {
    throw toAccountError(err);
  }
}
