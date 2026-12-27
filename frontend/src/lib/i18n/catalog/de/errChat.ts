import type { Message } from '../../types';
import type { ErrChatKey } from '../ru/errChat';

export const errChat: Record<ErrChatKey, Message> = {
  'chat.image_too_large': 'Das Bild ist größer als 8 MB. Wählen Sie eine kleinere Datei.',
  'chat.image_not_image': 'Es ist eine PNG-, JPEG-, WebP- oder GIF-Datei erforderlich.',
  'chat.image_unreadable': 'Die Datei kann nicht gelesen werden. Prüfen Sie, ob sie zugänglich ist.',
  'chat.attachment_too_large': 'Der Server hat das Bild abgelehnt: es ist zu groß.',
  'chat.attachment_not_image': 'Der Server hat die Datei abgelehnt: es ist kein Bild.',
  'chat.attachment_invalid': 'Der Server hat das Bild abgelehnt: die Datei ist beschädigt.',
  'chat.rate_limited': 'Zu viele schickten in Folge. Warte einen Moment und versuche es noch einmal.',
  'chat.too_many_attachments': 'Eine Nachricht kann bis zu 4 Bilder enthalten.',
  'chat.muted': 'Das Senden zum Chat ist vorübergehend deaktiviert.',
};
