import { msg } from '../../i18n';
import { lateErrorText } from '../../library/errors';
import { selectGameExecutable, setExecutable, type LibraryGame } from '../../services/library';
import { toast } from '../../stores/toasts';
import { fileWrites } from '../fileWrites.svelte';

/**
 * Picks the file a game starts and saves it, holding the game's file write slot for `by` from the
 * press to the answer; does nothing while another write of the game runs. Nothing chosen is silence;
 * the outcome is a toast, so a late answer is heard wherever the player is by then.
 */
export async function pickExecutable(game: Pick<LibraryGame, 'id' | 'title' | 'installDir' | 'executable'>, by: object): Promise<void> {
  const end = fileWrites.start(game.id, { kind: 'exe', how: 'browse' }, by);
  if (!end) return;
  try {
    const path = await selectGameExecutable(msg('games.installedChooseExeDialog', { title: game.title }), game.installDir, game.executable);
    if (!path) return;
    await setExecutable(game.id, path);
    toast(msg('games.installedExeSavedToast', { title: game.title }), 'success');
  } catch (err) {
    toast(lateErrorText(err, msg('games.installedChooseExeFailedFor', { title: game.title })), 'danger');
  } finally {
    end();
  }
}
