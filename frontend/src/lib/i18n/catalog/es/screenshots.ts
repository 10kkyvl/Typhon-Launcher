import type { Message } from '../../types';
import type { ScreenshotsKey } from '../ru/screenshots';

export const screenshots: Record<ScreenshotsKey, Message> = {
  'settings.screenshotsEnabledLabel': 'Capturas de pantalla',
  'settings.screenshotsEnabledSub': 'Guarda una captura del juego en la carpeta de capturas con un atajo de teclado',
  'settings.screenshotHotkeyLabel': 'Atajo de captura',
  'settings.screenshotHotkeySub': 'Pulse en un juego para tomar una captura de pantalla',
  'settings.screenshotsSaveError': 'No se pudo aplicar la configuración de la captura de pantalla: {reason}',
  'settings.screenshotsSaveErrorPlain': 'No se pudo aplicar la configuración de la captura de pantalla',
  'screenshots.saved': 'Captura de pantalla salvada: {name}',
  'screenshots.failed': 'No se pudo guardar la captura de pantalla: {reason}',
  'screenshots.failedPlain': 'No se pudo guardar la captura de pantalla',
  'screenshots.sectionTitle': 'Mis capturas de pantalla',
  'screenshots.openFolder': 'Abrir la carpeta',
  'screenshots.delete': 'Eliminar la captura de pantalla',
  'screenshots.deleteConfirm': 'La captura de pantalla "{name}" se borrará del disco y no podrá ser restaurada.',
  'screenshots.deleted': 'Captura de pantalla borrada',
  'screenshots.hotkeyHint': 'Toma una captura de pantalla con {hotkey}',
  'screenshots.emptyNoHotkey': 'Todavía no hay capturas de pantalla',
  'screenshots.empty': 'Todavía no hay capturas de pantalla. Pulse {hotkey} en el juego.',
  'screenshots.disabledNote': 'Las imágenes están desactivadas en las configuraciones.',
  'screenshots.noLibrary': 'La carpeta Screenshots no está disponible: primero configura la biblioteca en las opciones.',
  'screenshots.loadError': 'No se pueden cargar las capturas de pantalla',
  'screenshots.actionError': 'Imposible completar la acción de la captura de pantalla',
  'screenshots.openFolderError': 'No se pudo abrir la carpeta de capturas de pantalla',
  'screenshots.loading': 'Cargando las capturas de pantalla',
};
