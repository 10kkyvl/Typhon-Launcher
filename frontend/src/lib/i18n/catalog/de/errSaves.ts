import type { Message } from '../../types';
import type { ErrSavesKey } from '../ru/errSaves';

export const errSaves: Record<ErrSavesKey, Message> = {
  'savebackup.not_started': 'Der Backup-Dienst läuft noch nicht',
  'savebackup.disabled': 'Backups speichern sind noch nicht verfügbar',
  'savebackup.invalid_id': 'Ungültiges Spiel oder Backup-Kennung',
  'savebackup.invalid_kind': 'Unbekannte Art der Sicherung',
  'savebackup.saves_not_found': 'Ordner nicht gefunden speichern.',
  'savebackup.saves_cache_like': 'Der gefundene Ordner sieht aus wie ein Spielcache, nicht speichert. Geben Sie den Ordner speichern manuell',
  'savebackup.saves_ambiguous': 'Es wurden mehrere Ordner gefunden.',
  'savebackup.saves_not_a_directory': 'Der Pfad speichert ist kein Ordner',
  'savebackup.saves_path_unavailable': 'Der Ordner speichern ist nicht verfügbar',
  'savebackup.no_source': 'Es wurde kein Ordner zur Kopie gegeben',
  'savebackup.game_running': 'Schließen Sie das Spiel vor der Wiederherstellung',
  'savebackup.snapshot_not_found': 'Sicherung nicht gefunden',
  'savebackup.snapshot_broken': 'Das Backup ist beschädigt und kann nicht wiederhergestellt werden',
  'savebackup.verify_failed': 'Die Kopie passte nicht zum Original. Versuchen Sie es noch einmal',
  'savebackup.unchanged': 'Speichern haben sich seit dem letzten Backup nicht geändert',
  'savebackup.restore_leftovers': 'Reste einer unterbrochenen Wiederherstellung bleiben neben dem Ordner speichern. Überprüfen Sie den Ordner und versuchen Sie es erneut',
  'savebackup.recovery_failed': 'Eine unterbrochene Operation auf den Speichern kann nicht beendet werden',
  'savebackup.no_free_space': 'Nicht genug Speicherplatz für die Sicherung',
  'savebackup.rotation_failed': 'Das Backup wurde erstellt, aber alte Backups konnten nicht entfernt werden',
  'savebackup.launch_timeout': 'das Backup vor dem Start nicht rechtzeitig beendet, so dass das Spiel ohne es begann',
  'savebackup.recovery_pending': 'ein unterbrochenes Speichern Rollback ist nicht beendet, so dass der Start gestoppt wurde, um Ihre spart sicher zu halten. Schließen Sie Programme, die den Speicherordner halten können und versuchen Sie es erneut',
  'savebackup.cleanup_failed': 'temporäre Dateien neben dem Ordner speichern konnten nicht entfernt werden',
};
