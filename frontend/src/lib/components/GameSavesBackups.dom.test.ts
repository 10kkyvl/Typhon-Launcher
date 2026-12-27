import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi, type Mock } from 'vitest';
import { msg } from '../i18n';
import type { Snapshot } from '../services/savebackup';
import { renderDom, user } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import GameSavesBackups from './GameSavesBackups.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

const SNAPSHOT: Snapshot = {
  id: 's1',
  gameId: 'g1',
  kind: 'manual',
  createdAt: '2026-12-01T10:00:00Z',
  sourcePath: '/saves',
  sizeBytes: 1024,
  files: 3,
  digest: 'd',
};

async function expectHeld(button: HTMLElement, reason: string, pressed: Mock) {
  expect(tabbable(button)).toBe(true);
  expect(button.getAttribute('aria-disabled')).toBe('true');
  expect(description(button)).toBe(reason);
  await user().click(button);
  expect(pressed).not.toHaveBeenCalled();
}

function setup(props: { busy?: boolean; running?: boolean; canCreate?: boolean }) {
  const handlers = { oncreate: vi.fn(), onrestore: vi.fn(), ondelete: vi.fn() };
  renderDom(GameSavesBackups, { snapshots: [SNAPSHOT], canCreate: true, ...props, ...handlers });
  return handlers;
}

describe('GameSavesBackups held actions', () => {
  it('holds every backup action with a reason while another saves action runs', async () => {
    const { oncreate, onrestore, ondelete } = setup({ busy: true });
    await expectHeld(screen.getByRole('button', { name: msg('saves.createBackup') }), msg('modals.actionRunning'), oncreate);
    await expectHeld(screen.getByRole('button', { name: msg('saves.restore') }), msg('modals.actionRunning'), onrestore);
    await expectHeld(screen.getByRole('button', { name: msg('saves.delete') }), msg('modals.actionRunning'), ondelete);
  });

  it('holds Restore while the game runs and Back up now while no save folder is set', async () => {
    const { oncreate, onrestore } = setup({ running: true, canCreate: false });
    await expectHeld(screen.getByRole('button', { name: msg('saves.restore') }), msg('saves.gameRunning'), onrestore);
    await expectHeld(screen.getByRole('button', { name: msg('saves.createBackup') }), msg('saves.createNoFolder'), oncreate);
  });
});
