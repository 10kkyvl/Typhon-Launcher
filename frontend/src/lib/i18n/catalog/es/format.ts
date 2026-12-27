import type { Message } from '../../types';
import type { FormatKey } from '../ru/format';

export const format: Record<FormatKey, Message> = {
  'format.percent': '{value}%',
  'units.b': 'B',
  'units.kb': 'KB',
  'units.mb': 'MB',
  'units.gb': 'GB',
  'units.tb': 'TB',
  'units.kbs': 'KB/s',
  'units.mbs': 'MB/s',
  'units.hour': 'h',
  'units.minute': 'min',
  'units.second': 's',
  'format.noLimit': 'Ilimitado',
  'format.lessThanMinute': 'menos de un minuto',
  'format.today': 'Hoy',
  'format.yesterday': 'Ayer',
  'format.daysAgo': { one: '{count} día atrás', other: 'Hace {count} días' },
  'format.weeksAgo': { one: 'Hace {count} semanas', other: 'Hace {count} semanas' },
};
