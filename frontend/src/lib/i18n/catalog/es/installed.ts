import type { Message } from '../../types';
import type { InstalledKey } from '../ru/installed';

export const installed: Record<InstalledKey, Message> = {
  'installed.youHave': { one: 'Tienes {count} juego instalado', other: 'Tienes {count} juegos instalados' },
  'installed.shownOf': { one: 'Mostrando {shown} de {count} juego', other: 'Mostrando {shown} de {count} juegos' },
  'installed.storageLoading': 'Leyendo el disco…',
  'installed.meterDisk': 'Disco {volume}',
  'installed.meterMoreGames': { one: '{count} más juego', other: '{count} más juegos' },
  'installed.moving': 'Muévete',
  'installed.menuMoving': 'Espera a que termine el movimiento.',
  'installed.menuHeldCompat': 'Espere hasta que el modo de compatibilidad se cambie',
  'installed.menuHeldExe': 'Espere hasta que el archivo de lanzamiento sea cambiado',
  'installed.menuHeldSaves': 'Espere hasta que el directorio de grabaciones sea cambiado',
};
