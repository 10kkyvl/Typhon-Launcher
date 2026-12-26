import type { Message } from '../../types';
import type { ErrChatKey } from '../ru/errChat';

export const errChat: Record<ErrChatKey, Message> = {
  'chat.image_too_large': 'La imagen es mayor que 8 MB. Elija un archivo más pequeño.',
  'chat.image_not_image': 'Se requiere un archivo PNG, JPEG, WebP o GIF.',
  'chat.image_unreadable': 'No se pudo leer el archivo. Compruebe que es accesible.',
  'chat.attachment_too_large': 'El servidor rechazó la imagen: es demasiado grande.',
  'chat.attachment_not_image': 'El servidor rechazó el archivo: no es una imagen.',
  'chat.attachment_invalid': 'El servidor rechazó la imagen: el archivo está dañado.',
  'chat.rate_limited': 'Demasiados envían en fila.',
  'chat.too_many_attachments': 'Un mensaje puede contener hasta 4 imágenes.',
  'chat.muted': 'El envío a chat está temporalmente desactivado.',
};
