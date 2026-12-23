import type { Message } from '../../types';
import type { ErrSavesKey } from '../ru/errSaves';

export const errSaves: Record<ErrSavesKey, Message> = {
  'savebackup.not_started': 'O serviço de backup ainda não está em execução',
  'savebackup.disabled': 'Os backups de dados salvos ainda não estão disponíveis',
  'savebackup.invalid_id': 'Identificador de jogo ou de backup inválido',
  'savebackup.invalid_kind': 'Tipo de backup desconhecido',
  'savebackup.saves_not_found': 'Pasta de dados salvos não encontrada. Indique a pasta manualmente',
  'savebackup.saves_cache_like': 'A pasta parece conter o cache do jogo. Indique a pasta de dados salvos manualmente',
  'savebackup.saves_ambiguous': 'Encontramos várias pastas de dados salvos. Selecione a correta',
  'savebackup.saves_not_a_directory': 'O caminho dos dados salvos não é uma pasta',
  'savebackup.saves_path_unavailable': 'A pasta de dados salvos está indisponível',
  'savebackup.no_source': 'Nenhuma pasta de origem informada',
  'savebackup.game_running': 'Feche o jogo antes de restaurar',
  'savebackup.snapshot_not_found': 'O backup não foi encontrado',
  'savebackup.snapshot_broken': 'O backup está danificado e não pode ser restaurado',
  'savebackup.verify_failed': 'A cópia não corresponde ao original. Tente novamente',
  'savebackup.unchanged': 'Os dados salvos não mudaram desde o último backup',
  'savebackup.restore_leftovers': 'Há arquivos de uma restauração interrompida ao lado da pasta de dados salvos. Verifique a pasta e tente novamente',
  'savebackup.recovery_failed': 'Não foi possível terminar uma operação interrompida nos dados salvos',
  'savebackup.no_free_space': 'Espaço em disco insuficiente para o backup',
  'savebackup.rotation_failed': 'O backup foi criado, mas os backups antigos não puderam ser removidos',
  'savebackup.launch_timeout': 'o backup não terminou a tempo e o jogo foi iniciado sem ele',
  'savebackup.recovery_pending': 'uma restauração interrompida ainda está pendente. Para proteger os dados salvos, o jogo não foi iniciado. Feche os programas que possam estar usando a pasta de dados salvos e tente novamente',
  'savebackup.cleanup_failed': 'não foi possível remover os arquivos temporários ao lado da pasta de dados salvos',
};
