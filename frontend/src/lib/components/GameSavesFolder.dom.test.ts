import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi, type Mock } from 'vitest';
import { msg } from '../i18n';
import type { SavesResult } from '../services/library';
import { renderDom, user } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import GameSavesFolder from './GameSavesFolder.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

async function expectHeld(button: HTMLElement, reason: string, pressed: Mock) {
  expect(tabbable(button)).toBe(true);
  expect(button.getAttribute('aria-disabled')).toBe('true');
  expect(description(button)).toBe(reason);
  await user().click(button);
  expect(pressed).not.toHaveBeenCalled();
}

function setup(saves: SavesResult | null, error = '') {
  const handlers = { onopen: vi.fn(), onchange: vi.fn(), onpick: vi.fn(), onsource: vi.fn() };
  renderDom(GameSavesFolder, { saves, error, title: 'Game', busy: true, ...handlers });
  return handlers;
}

describe('GameSavesFolder held actions', () => {
  it('holds Open and Change with a reason while another saves action runs', async () => {
    const { onopen, onchange } = setup({ path: '/saves', candidates: null, unreadable: 0 });
    await expectHeld(screen.getByRole('button', { name: msg('saves.open') }), msg('modals.actionRunning'), onopen);
    await expectHeld(screen.getByRole('button', { name: msg('saves.change') }), msg('modals.actionRunning'), onchange);
  });

  it('holds Choose folder among candidates, after a failure and when nothing was found', async () => {
    const candidates = setup({ path: '', candidates: ['/a', '/b'], unreadable: 0 });
    await expectHeld(screen.getByRole('button', { name: msg('saves.pickFolder') }), msg('modals.actionRunning'), candidates.onpick);
    document.body.replaceChildren();
    const failed = setup(null, 'broken');
    await expectHeld(screen.getByRole('button', { name: msg('saves.pickFolder') }), msg('modals.actionRunning'), failed.onchange);
    document.body.replaceChildren();
    const none = setup({ path: '', candidates: null, unreadable: 0 });
    await expectHeld(screen.getByRole('button', { name: msg('saves.pickFolder') }), msg('modals.actionRunning'), none.onchange);
  });
});
