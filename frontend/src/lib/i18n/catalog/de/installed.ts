import type { Message } from '../../types';
import type { InstalledKey } from '../ru/installed';

export const installed: Record<InstalledKey, Message> = {
  'installed.youHave': { one: 'Sie haben {count} Spiel installiert', other: 'Sie haben {count} Spiele installiert' },
  'installed.shownOf': { one: 'Zeige {shown} von {count} Spiel', other: 'Zeige {shown} von {count} Spielen' },
  'installed.storageLoading': 'Die Scheibe lesen…',
  'installed.meterDisk': 'Scheibe {volume}',
  'installed.meterMoreGames': { one: '{count} mehr Spiel', other: '{count} weitere Spiele' },
  'installed.moving': 'Umzug',
  'installed.menuMoving': 'Warten Sie, bis der Zug zu Ende ist',
  'installed.menuHeldCompat': 'Warten Sie, bis der Kompatibilitätsmodus eingeschaltet ist',
  'installed.menuHeldExe': 'Warten Sie, bis die Startdatei geändert wird',
  'installed.menuHeldSaves': 'Warten Sie, bis der Ordner gespeichert wird',
};
