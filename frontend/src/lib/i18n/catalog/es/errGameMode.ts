import type { Message } from '../../types';
import type { ErrGameModeKey } from '../ru/errGameMode';

export const errGameMode: Record<ErrGameModeKey, Message> = {
  'gamemode.hide_needs_tray': 'No se pudo ocultar Typhon en modo de juego. Activa «Minimizar a la bandeja» en los ajustes.',
  'gamemode.power_scheme_missing': 'Modo del juego: Windows no tiene un plan de potencia de alto rendimiento',
  'gamemode.power_failed': 'Modo de juego: no se pudo cambiar el plan de alimentación',
  'gamemode.priority_failed': 'Modo de juego: no se pudo elevar la prioridad del juego. Puede estar funcionando como administrador',
  'gamemode.unsupported': 'Modo de juego: esta acción no es compatible con su sistema',
  'gamemode.marker_write_failed': 'Modo de juego: no se pudieron guardar los datos necesarios para restaurar el plan de alimentación, el plan no se modificó',
  'gamemode.marker_corrupt': 'Modo de juego: el archivo de restauración del plan de alimentación está dañado, el plan de alimentación no se cambió',
  'gamemode.restore_failed': 'Modo del juego: no se pudo restaurar el plan de alimentación anterior, comprobación en la configuración de Windows',
  'gamemode.failed': 'Modo juego: no se pueden aplicar las opciones',
};
