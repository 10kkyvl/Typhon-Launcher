import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi, type Mock } from 'vitest';
import { msg } from '../i18n';
import { renderDom, user } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import GameSavesCloud from './GameSavesCloud.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

async function expectHeld(button: HTMLElement, reason: string, pressed: Mock) {
  expect(tabbable(button)).toBe(true);
  expect(button.getAttribute('aria-disabled')).toBe('true');
  expect(description(button)).toBe(reason);
  await user().click(button);
  expect(pressed).not.toHaveBeenCalled();
}

function setup(state: 'conflict' | 'synced', props: { busy?: boolean; running?: boolean }) {
  const handlers = { onsettings: vi.fn(), onsync: vi.fn(), onresolve: vi.fn(), onpull: vi.fn(), ondelete: vi.fn() };
  renderDom(GameSavesCloud, { availability: 'on', game: { state, code: '', syncedAt: '' }, ...props, ...handlers });
  return handlers;
}

describe('GameSavesCloud skipped game', () => {
  it('says why saves over the cloud limit are skipped, without an error', () => {
    const handlers = { onsettings: vi.fn(), onsync: vi.fn(), onresolve: vi.fn(), onpull: vi.fn(), ondelete: vi.fn() };
    renderDom(GameSavesCloud, { availability: 'on', game: { state: 'skipped', code: 'cloud.too_large', syncedAt: '' }, ...handlers });
    expect(screen.getByText(msg('cloud.too_large'))).toBeTruthy();
    expect(screen.getByText(msg('cloudsaves.stateSkipped'))).toBeTruthy();
    expect(screen.queryByText(msg('cloudsaves.stateFailed'))).toBeNull();
  });
});

describe('GameSavesCloud held actions', () => {
  it('holds Resolve and Delete remote with a reason while a cloud action runs', async () => {
    const { onresolve, ondelete } = setup('conflict', { busy: true });
    await expectHeld(screen.getByRole('button', { name: msg('cloudsaves.resolve') }), msg('modals.actionRunning'), onresolve);
    await expectHeld(screen.getByRole('button', { name: msg('cloudsaves.deleteRemote') }), msg('modals.actionRunning'), ondelete);
  });

  it('holds Pull while the game runs, saying to close it', async () => {
    const { onpull } = setup('synced', { running: true });
    await expectHeld(screen.getByRole('button', { name: msg('cloudsaves.pull') }), msg('saves.gameRunning'), onpull);
  });
});
