import type { Message } from '../../types';
import type { ErrSavesKey } from '../ru/errSaves';

export const errSaves: Record<ErrSavesKey, Message> = {
  'savebackup.not_started': 'El servicio de copia de seguridad no está funcionando todavía',
  'savebackup.disabled': 'Todavía no están disponibles las copias de seguridad de la grabación',
  'savebackup.invalid_id': 'Identificador de juego o copia de seguridad no válido',
  'savebackup.invalid_kind': 'Tipo de copia de seguridad desconocido',
  'savebackup.saves_not_found': 'No se encuentra la carpeta de guardar. Específícala manualmente',
  'savebackup.saves_cache_like': 'La carpeta encontrada se parece a un caché de juego, no guarda. Especifique la carpeta guardar manualmente',
  'savebackup.saves_ambiguous': 'Se encontraron varios carpetas de almacenamiento. Seleccione el correcto',
  'savebackup.saves_not_a_directory': 'El camino de salvamento no es una carpeta',
  'savebackup.saves_path_unavailable': 'No está disponible la carpeta de almacenamiento',
  'savebackup.no_source': 'No se dio ningún carpeta a copiar',
  'savebackup.game_running': 'Cerrar el juego antes de restaurar',
  'savebackup.snapshot_not_found': 'No se ha encontrado la copia de seguridad',
  'savebackup.snapshot_broken': 'La copia de seguridad está dañada y no puede ser restaurada',
  'savebackup.verify_failed': 'La copia no coincidía con el original. Intente de nuevo',
  'savebackup.unchanged': 'Las grabaciones no han cambiado desde la última copia de seguridad',
  'savebackup.restore_leftovers': 'Las sobras de una restauración interrumpida permanecen junto a la carpeta de almacenamiento. Compruebe la carpeta e intente de nuevo',
  'savebackup.recovery_failed': 'No se pudo terminar una operación interrumpida en el salvamento',
  'savebackup.no_free_space': 'No hay espacio suficiente para el disco de copia de seguridad',
  'savebackup.rotation_failed': 'La copia de seguridad fue creada, pero las copias de seguridad antiguas no pudieron ser eliminadas',
  'savebackup.launch_timeout': 'el backup antes del lanzamiento no terminó a tiempo, por lo que el juego comenzó sin él',
  'savebackup.recovery_pending': 'un retroceso de save interrumpido no está terminado, por lo que el lanzamiento se detuvo para mantener sus saves seguros. Cerrar programas que pueden mantener la carpeta de save y intentar de nuevo',
  'savebackup.cleanup_failed': 'archivos temporales junto a la carpeta de almacenamiento no se puede eliminar',
};
