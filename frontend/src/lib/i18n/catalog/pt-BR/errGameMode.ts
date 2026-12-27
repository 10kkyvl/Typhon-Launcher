import type { Message } from '../../types';
import type { ErrGameModeKey } from '../ru/errGameMode';

export const errGameMode: Record<ErrGameModeKey, Message> = {
  'gamemode.hide_needs_tray': 'Modo de jogo: não foi possível ocultar o launcher. Ative “Minimizar para a bandeja” nas configurações',
  'gamemode.power_scheme_missing': 'Modo de jogo: o Windows não tem o plano de energia “Alto desempenho”',
  'gamemode.power_failed': 'Modo de jogo: não foi possível alterar o plano de energia',
  'gamemode.priority_failed': 'Modo de jogo: não foi possível elevar a prioridade do jogo. Pode estar em execução como administrador',
  'gamemode.unsupported': 'Modo de jogo: esta ação não é suportada no seu sistema',
  'gamemode.marker_write_failed': 'Modo de jogo: não foi possível salvar os dados necessários para restaurar o plano de energia, o plano não foi alterado',
  'gamemode.marker_corrupt': 'Modo de jogo: o arquivo de restauração do plano de energia está danificado, o plano de energia não foi alterado',
  'gamemode.restore_failed': 'Modo de jogo: não foi possível restaurar o plano de energia anterior, verifique-o nas configurações do Windows',
  'gamemode.failed': 'Modo de jogo: não foi possível aplicar as configurações',
};
