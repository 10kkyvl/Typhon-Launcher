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
  'format.noLimit': 'Unbegrenzt',
  'format.lessThanMinute': 'weniger als eine Minute',
  'format.today': 'Heute',
  'format.yesterday': 'Gestern',
  'format.daysAgo': { one: 'Vor {count} Tagen', other: 'Vor {count} Tagen' },
  'format.weeksAgo': { one: 'Vor {count} Wochen', other: 'Vor {count} Wochen' },
};
