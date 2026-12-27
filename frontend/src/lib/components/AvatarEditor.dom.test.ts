import { cleanup, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { AccountError, removeAvatar, type CurrentUser } from '../services/account';
import { toasts } from '../stores/toasts';
import { authState, currentUser } from '../stores/user';
import { user } from '../testing/dom';
import AvatarEditor from './AvatarEditor.svelte';

// The removal reaches the account server: the service call is a mock, on a runtime that cannot send.
vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('../services/account', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/account')>()),
  removeAvatar: vi.fn(),
}));

const ANA = { id: 'u-ana', username: 'ana', displayName: 'Ana', avatarUrl: 'a.webp' } as CurrentUser;

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  currentUser.set(ANA);
  authState.set('authenticated');
});

afterEach(() => {
  cleanup();
  vi.mocked(removeAvatar).mockReset();
  currentUser.set(null);
  authState.set('bootstrapping');
  toasts.set([]);
  document.body.replaceChildren();
});

async function askToRemove() {
  render(AvatarEditor, { target: app });
  const keys = user();
  const remove = screen.getByRole('button', { name: msg('ui.avatarRemove') });
  await keys.click(remove);
  const dialog = screen.getByRole('dialog', { name: msg('ui.avatarRemove') });
  return { keys, remove, dialog, change: screen.getByRole('button', { name: msg('ui.avatarChange') }) };
}

describe('AvatarEditor removal and focus', () => {
  it('a removal that lands turns "Remove avatar" off and gives focus to "Change avatar"', async () => {
    const { keys, remove, dialog, change } = await askToRemove();
    let land: (user: CurrentUser) => void = () => {};
    vi.mocked(removeAvatar).mockReturnValueOnce(new Promise<CurrentUser>((resolve) => (land = resolve)));

    await keys.click(within(dialog).getByRole('button', { name: msg('ui.avatarRemove') }));
    land({ ...ANA, avatarUrl: '' });

    await vi.waitFor(() => expect(dialog.isConnected).toBe(false));
    expect(remove.hasAttribute('disabled')).toBe(true);
    expect(document.activeElement).toBe(change);
  });

  it('cancelled, gives focus back to "Remove avatar"', async () => {
    const { keys, remove, dialog } = await askToRemove();

    await keys.click(within(dialog).getByRole('button', { name: msg('common.cancel') }));

    expect(dialog.isConnected).toBe(false);
    expect(vi.mocked(removeAvatar)).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(remove);
  });

  it('a removal that fails closes the dialog, says why under the buttons and gives focus back to "Remove avatar"', async () => {
    const { keys, remove, dialog } = await askToRemove();
    vi.mocked(removeAvatar).mockRejectedValueOnce(new AccountError('launcher_outdated'));

    await keys.click(within(dialog).getByRole('button', { name: msg('ui.avatarRemove') }));

    await vi.waitFor(() => expect(dialog.isConnected).toBe(false));
    expect(app.querySelector('.avatar-editor .error')?.textContent).toBe(msg('state.accountErrorLauncherOutdated'));
    expect(remove.hasAttribute('disabled')).toBe(false);
    expect(document.activeElement).toBe(remove);
  });
});
