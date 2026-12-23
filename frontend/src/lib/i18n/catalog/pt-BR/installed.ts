import type { Message } from '../../types';
import type { InstalledKey } from '../ru/installed';

export const installed: Record<InstalledKey, Message> = {
  'installed.youHave': { one: 'Você tem {count} jogo instalado', other: 'Você tem {count} jogos instalados' },
  'installed.shownOf': { one: 'Exibindo {shown} de {count} jogo', other: 'Exibindo {shown} de {count} jogos' },
  'installed.storageLoading': 'Lendo o disco…',
  'installed.meterDisk': 'Disco {volume}',
  'installed.meterMoreGames': { one: 'mais {count} jogo', other: 'mais {count} jogos' },
  'installed.moving': 'Movendo',
  'installed.menuMoving': 'Aguarde até a mudança acabar',
  'installed.menuHeldCompat': 'Aguarde até que o modo de compatibilidade seja trocado',
  'installed.menuHeldExe': 'Aguarde até o arquivo de lançamento ser alterado',
  'installed.menuHeldSaves': 'Aguarde a alteração da pasta de dados salvos',
};
