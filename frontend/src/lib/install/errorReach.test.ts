import { describe, expect, it } from 'vitest';
import { REASONS as install } from './installErrors';
import { REASONS as move } from '../relocate/moveMessages';
import { updateErrorText } from '../updates/updateErrors';
import { msg } from '../i18n';

// A library code can come back unwrapped from a call whose screen words errors through another package's
// table (adding or removing a game from an install dialog, a move's last step). Go's contract tests read
// one table per package and cannot see that the screen's own table lacks the code.
describe('library codes reach the table of the screen that receives them', () => {
  it.each([
    'library.already_added',
    'library.folder_busy',
    'library.game_not_found',
    'library.moving',
    'library.no_executable',
    'library.removing',
    'library.state_unreadable',
  ])('install and removal dialogs word %s', (code) => {
    expect(Object.keys(install)).toContain(code);
  });

  it.each(['library.executable_outside', 'library.folder_busy', 'library.relocating', 'library.state_unreadable'])('move dialogs word %s', (code) => {
    expect(Object.keys(move)).toContain(code);
  });

  // A game update and its rollback end by writing the version into the library card; the update card,
  // its notification and the history word the stored error through the update table.
  it('distinguishes a running move from one waiting for the next start', () => {
    expect(updateErrorText('typhon:updates.game_moving: typhon:updates.busy: details')).toBe(msg('ui.gameMovingBeforeUpdate'));
    expect(updateErrorText('typhon:updates.move_pending: typhon:updates.busy: details')).toBe(msg('errUpdates.movePending'));
  });

  it('update screens word library.state_unreadable', () => {
    const stored = 'typhon:library.state_unreadable: library not saved, its files could not be read';
    expect(updateErrorText(stored, 'fallback')).toBe(msg('library.state_unreadable'));
  });
});

// An update or a repair adds its download through Go's AddTask and reads the plan through InspectReuse
// (internal/download/tasks.go, reuse.go); the refusal reaches the update card as it is.
describe('download codes reach the update table', () => {
  it.each([
    'download.duplicate_download',
    'download.no_install_dir',
    'download.install_dir_unavailable',
    'download.add_torrent_failed',
    'download.empty_destination',
    'download.destination_permission',
    'download.destination_unavailable',
    'download.invalid_magnet',
    'download.torrent_read_failed',
    'download.no_metadata',
    'download.not_enough_space',
  ])('update screens word %s with the download table', (code) => {
    const key = install[code];
    expect(key).toBeDefined();
    expect(updateErrorText(`typhon:${code}: detail`, 'fallback')).toBe(msg(key));
  });

  it('names the patch where an update stopped and translates the cause', () => {
    const stored = 'typhon:updates.patch_step: 1.1 → 1.2\ntyphon:download.torrent_read_failed: /tmp/private';
    const text = updateErrorText(stored);
    expect(text).toContain('1.1 → 1.2');
    expect(text).toContain(msg('errInstall.downloadTorrentReadFailed'));
    expect(text).not.toMatch(/private|typhon:/);
    expect(updateErrorText('typhon:updates.patch_step: /private → 1.2\nraw')).not.toContain('private');
  });

  it('words a download code behind the patch the chain stopped at', () => {
    const stored = 'патч 1.0 → 1.1: typhon:download.torrent_read_failed: open x.torrent: no such file';
    expect(updateErrorText(stored, 'fallback')).toBe(msg('errInstall.downloadTorrentReadFailed'));
  });

  it("keeps saying the first code when a failed undo is joined before the download's refusal", () => {
    const stored = 'typhon:updates.swap_failed: put back failed\ntyphon:download.duplicate_download: already added';
    expect(updateErrorText(stored, 'fallback')).toBe(msg('errUpdates.updatesSwapFailed'));
  });

  it('explains the failed restore before its original cause without exposing paths', () => {
    const stored = 'typhon:updates.put_back_failed: /tmp/private\ntyphon:download.duplicate_download: x';
    const text = updateErrorText(new Error(stored));
    expect(text.startsWith(msg('errUpdates.updatesPutBackFailed'))).toBe(true);
    expect(text).toContain(msg(install['download.duplicate_download']));
    expect(text).not.toMatch(/typhon:|private/);
  });

  it('shows both an update error and the failed state write without exposing paths', () => {
    const stored = 'typhon:updates.update_failed: /tmp/private\\ntyphon:updates.state_unsaved: /tmp/private';
    const text = updateErrorText(stored);
    expect(text.startsWith(msg('errUpdates.updatesUpdateFailed'))).toBe(true);
    expect(text).toContain(msg('errUpdates.updatesStateUnsaved'));
    expect(text).not.toMatch(/typhon:|private/);
  });

  it('keeps the check failure when saving its result also failed', () => {
    const stored = 'typhon:updates.verify_failed: /tmp/private\ntyphon:updates.verify_state_unsaved: disk';
    const text = updateErrorText(stored);
    expect(text.startsWith(msg('errUpdates.updatesVerifyFailed'))).toBe(true);
    expect(text).toContain(msg('errUpdates.updatesVerifyStateUnsaved'));
    expect(text).not.toMatch(/typhon:|private/);
  });

  it('explains the carry-over limit and recovery without exposing the save path', () => {
    const text = updateErrorText('typhon:updates.carry_over_limit: typhon:updates.carry_over_failed: /tmp/private');
    expect(text).toMatch(/4 (GiB|ГиБ)/);
    expect(text).toMatch(/restart|перезапустите/i);
    expect(text).not.toMatch(/typhon:|private/);
  });

  it('leaves a code of another table to the fallback', () => {
    expect(updateErrorText('typhon:install.busy: busy', 'fallback')).toBe('fallback');
  });
});
