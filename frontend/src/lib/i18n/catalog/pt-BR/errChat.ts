import type { Message } from '../../types';
import type { ErrChatKey } from '../ru/errChat';

export const errChat: Record<ErrChatKey, Message> = {
  'chat.image_too_large': 'A imagem é maior que 8 MB. Escolha um arquivo menor.',
  'chat.image_not_image': 'É necessário um arquivo PNG, JPEG, WebP ou GIF.',
  'chat.image_unreadable': 'Não foi possível ler o arquivo. Verifique se ele é acessível.',
  'chat.attachment_too_large': 'O servidor rejeitou a imagem: é muito grande.',
  'chat.attachment_not_image': 'O servidor rejeitou o arquivo: não é uma imagem.',
  'chat.attachment_invalid': 'O servidor rejeitou a imagem: o arquivo está danificado.',
  'chat.rate_limited': 'Muitos enviam em uma linha. Espere um momento e tente novamente.',
  'chat.too_many_attachments': 'Uma mensagem pode conter até 4 imagens.',
  'chat.muted': 'O envio para conversa está temporariamente desativado.',
};
