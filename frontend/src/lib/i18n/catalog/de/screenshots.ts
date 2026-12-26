import type { Message } from '../../types';
import type { ScreenshotsKey } from '../ru/screenshots';

export const screenshots: Record<ScreenshotsKey, Message> = {
  'settings.screenshotsEnabledLabel': 'Screenshots',
  'settings.screenshotsEnabledSub': 'Per Tastenkürzel ein Bild im Screenshot-Ordner speichern',
  'settings.screenshotHotkeyLabel': 'Screenshot-Taste',
  'settings.screenshotHotkeySub': 'Drücken Sie es in einem Spiel, um einen Screenshot zu machen',
  'settings.screenshotsSaveError': 'Die Einstellung des Screenshots kann nicht angewendet werden: {reason}',
  'settings.screenshotsSaveErrorPlain': 'Die Einstellung Screenshot kann nicht angewendet werden',
  'screenshots.saved': 'Storm gespeichert: {name}',
  'screenshots.failed': 'Der Screenshot konnte nicht gespeichert werden: {reason}',
  'screenshots.failedPlain': 'Der Screenshot kann nicht gespeichert werden',
  'screenshots.sectionTitle': 'Meine Screenshots',
  'screenshots.openFolder': 'Ordner öffnen',
  'screenshots.delete': 'Screenshot löschen',
  'screenshots.deleteConfirm': 'Der Screenshot "{name}" wird von der Festplatte gelöscht und kann nicht wiederhergestellt werden.',
  'screenshots.deleted': 'Bildschirmfoto gelöscht',
  'screenshots.hotkeyHint': 'Machen Sie einen Screenshot mit {hotkey}',
  'screenshots.emptyNoHotkey': 'Noch keine Screenshots',
  'screenshots.empty': 'Noch keine Screenshots. Drücken Sie {hotkey} im Spiel.',
  'screenshots.disabledNote': 'Die Screenshots sind in den Einstellungen deaktiviert.',
  'screenshots.noLibrary': 'Der Screenshots-Ordner ist nicht verfügbar: zuerst die Bibliothek in Einstellungen einrichten.',
  'screenshots.loadError': 'Screenshots können nicht geladen werden',
  'screenshots.actionError': 'Die Screenshot-Aktion kann nicht abgeschlossen werden',
  'screenshots.openFolderError': 'Der Screenshot-Ordner kann nicht geöffnet werden',
  'screenshots.loading': 'Screenshots werden geladen',
};
