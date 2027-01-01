import { get } from 'svelte/store';
import { userSession } from '../../stores/user';
import { setSavesDir } from '../../services/library';
import { selectFolder } from '../../services/settings';
import { msg } from '../../i18n';

export async function chooseSavesDir(gameId: string, title: string): Promise<string> {
  const started = get(userSession);
  const dir = await selectFolder(msg('ui.savesDirDialogTitle', { title }));
  if (!dir || started !== get(userSession)) return '';
  await setSavesDir(gameId, dir);
  return started === get(userSession) ? dir : '';
}
