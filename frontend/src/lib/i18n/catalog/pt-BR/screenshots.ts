import type { Message } from '../../types';
import type { ScreenshotsKey } from '../ru/screenshots';

export const screenshots: Record<ScreenshotsKey, Message> = {
  'settings.screenshotsEnabledLabel': 'Capturas de tela',
  'settings.screenshotsEnabledSub': 'Use um atalho para salvar uma captura do jogo na pasta Screenshots',
  'settings.screenshotHotkeyLabel': 'Atalho para captura de tela',
  'settings.screenshotHotkeySub': 'Use este atalho durante o jogo para fazer uma captura de tela',
  'settings.screenshotsSaveError': 'Não foi possível aplicar a opção de captura de tela: {reason}',
  'settings.screenshotsSaveErrorPlain': 'Não foi possível aplicar a opção de captura de tela',
  'screenshots.saved': 'Captura de tela salva: {name}',
  'screenshots.failed': 'Não foi possível salvar a captura de tela: {reason}',
  'screenshots.failedPlain': 'Não foi possível salvar a imagem',
  'screenshots.sectionTitle': 'Minhas capturas de tela',
  'screenshots.openFolder': 'Abrir pasta',
  'screenshots.delete': 'Excluir a captura de tela',
  'screenshots.deleteConfirm': 'A captura de tela "{name}" será excluída do disco e não será restaurada.',
  'screenshots.deleted': 'Captura de tela excluída',
  'screenshots.hotkeyHint': 'Faça uma captura de tela com {hotkey}',
  'screenshots.emptyNoHotkey': 'Nenhuma captura de tela ainda',
  'screenshots.empty': 'Nenhuma captura de tela ainda. Pressione {hotkey} no jogo.',
  'screenshots.disabledNote': 'As capturas de tela estão desativadas nas configurações.',
  'screenshots.noLibrary': 'A pasta de capturas de tela está indisponível. Primeiro, configure a biblioteca nas configurações.',
  'screenshots.loadError': 'Não foi possível carregar as capturas de tela',
  'screenshots.actionError': 'Não foi possível concluir a ação na captura de tela',
  'screenshots.openFolderError': 'Não foi possível abrir a pasta de capturas de tela',
  'screenshots.loading': 'Carregando capturas de tela',
};
