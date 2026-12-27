import type { Message } from '../../types';
import type { FriendsKey } from '../ru/friends';

export const friends: Record<FriendsKey, Message> = {
  'friends.requestOne': 'Pedido de Amigo',
  'friends.requests': { one: '{count} solicitação de amizade', other: '{count} solicitações de amizade' },
  'friends.commonFriends': { one: '{count} amigo em comum', other: '{count} amigos mútuos' },
  'friends.commonGames': { one: '{count} jogo em comum', other: '{count} jogos em comum' },
  'friends.inLibrary': { one: 'Na biblioteca de {count} amigo', other: 'Nas bibliotecas de {count} amigos' },
  'friends.sentAt': 'Enviado {when}',
  'friends.receivedAt': 'Recebido {when}',
  'friends.pendingReply': 'Aguardando a resposta',
};
