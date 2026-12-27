import type { Message } from '../../types';
import type { FriendsKey } from '../ru/friends';

export const friends: Record<FriendsKey, Message> = {
  'friends.requestOne': 'Solicitud de un amigo',
  'friends.requests': { one: '{count} solicitud de amigos', other: '{count} peticiones de amigos' },
  'friends.commonFriends': { one: '{count} Amigo mutuo', other: '{count} amigos mutuos' },
  'friends.commonGames': { one: '{count} juego en común', other: '{count} juegos en común' },
  'friends.inLibrary': { one: 'En la biblioteca de {count} amigos', other: 'En las bibliotecas de {count} amigos' },
  'friends.sentAt': 'Sent {when}',
  'friends.receivedAt': 'Recibido {when}',
  'friends.pendingReply': 'A la espera de la respuesta',
};
