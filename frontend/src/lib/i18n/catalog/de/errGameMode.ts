import type { Message } from '../../types';
import type { ErrGameModeKey } from '../ru/errGameMode';

export const errGameMode: Record<ErrGameModeKey, Message> = {
  'gamemode.hide_needs_tray': 'Spielmodus: konnte den Launcher nicht verstecken, Öffne .Minimize in Tray .',
  'gamemode.power_scheme_missing': 'Spielmodus nicht verfügbar, da der Windows-Energiesparplan „Höchstleistung“ fehlt',
  'gamemode.power_failed': 'Spielmodus: konnte den Energieplan nicht wechseln',
  'gamemode.priority_failed': 'Spielmodus: konnte die Spielpriorität nicht erhöhen. Es kann als Administrator ausgeführt werden',
  'gamemode.unsupported': 'Spielmodus: Diese Aktion wird auf Ihrem System nicht unterstützt',
  'gamemode.marker_write_failed': 'Spielmodus: konnte nicht die Daten, die für die Wiederherstellung des Stromplans benötigt werden, der Plan wurde nicht geändert',
  'gamemode.marker_corrupt': 'Spielmodus: die Powerplan Wiederherstellung Datei ist beschädigt, der Powerplan wurde nicht geändert',
  'gamemode.restore_failed': 'Spielmodus: konnte den vorherigen Stromplan nicht wiederherstellen, überprüfen Sie es in Windows-Einstellungen',
  'gamemode.failed': 'Spielmodus: konnte die Einstellungen nicht anwenden',
};
