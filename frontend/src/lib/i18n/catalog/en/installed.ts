import type { Message } from '../../types';
import type { InstalledKey } from '../ru/installed';

export const installed: Record<InstalledKey, Message> = {
  'installed.youHave': { one: 'You have {count} game installed', other: 'You have {count} games installed' },
  'installed.shownOf': { one: 'Showing {shown} of {count} game', other: 'Showing {shown} of {count} games' },
  // 7-C2 installed
  'installed.storageLoading': 'Reading the disk…',
  'installed.meterDisk': 'Disk {volume}',
  'installed.meterMoreGames': { one: '{count} more game', other: '{count} more games' },
  'installed.moving': 'Moving',
  'installed.menuMoving': 'The game is being moved: wait until the move ends',
  'installed.menuHeldCompat': 'Wait until compatibility mode is switched',
  'installed.menuHeldExe': 'Wait until the launch file is changed',
  'installed.menuHeldSaves': 'Wait until the saves folder is changed',
  // /7-C2 installed
};
