import type { Message } from '../../types';
import type { FriendsKey } from '../ru/friends';

export const friends: Record<FriendsKey, Message> = {
  'friends.requestOne': 'Antrag auf Freundschaft',
  'friends.requests': { one: '{count} Freund Anfrage', other: '{count} Freundeswünsche' },
  'friends.commonFriends': { one: '{count} Freund auf Gegenseitigkeit', other: '{count} Freunde' },
  'friends.commonGames': { one: '{count} Spiel gemeinsam', other: '{count} gemeinsame Spiele' },
  'friends.inLibrary': { one: 'In der Bibliothek von {count} Freund', other: 'In den Bibliotheken von {count} Freunden' },
  'friends.sentAt': 'Sent {when}',
  'friends.receivedAt': 'Erhalten {when}',
  'friends.pendingReply': 'Antwort abwarten',
};
