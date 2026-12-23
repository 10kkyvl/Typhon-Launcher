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
  'format.lessThanMinute': 'menos de um minuto',
  'format.today': 'Hoje',
  'format.yesterday': 'Ontem',
  'format.daysAgo': { one: 'há {count} dia', other: 'há {count} dias' },
  'format.weeksAgo': { one: 'há {count} semana', other: 'há {count} semanas' },
};
