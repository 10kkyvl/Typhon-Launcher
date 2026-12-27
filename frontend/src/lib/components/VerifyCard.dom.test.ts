import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { VerifyState } from '../services/updates';
import { createManifest, repair, verify } from '../stores/updates';
import { renderDom, user } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import VerifyCard from './VerifyCard.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../stores/updates', async () => ({
  createManifest: vi.fn(),
  repair: vi.fn(),
  verify: vi.fn(),
  stopVerify: vi.fn(),
  stopping: (await import('svelte/store')).writable({}),
}));

function state(patch: Partial<VerifyState> = {}): VerifyState {
  return {
    gameId: 'g',
    method: 'manifest',
    running: false,
    repairing: false,
    progress: 0,
    processedBytes: 0,
    ratio: 0.99,
    totalBytes: 1000,
    okBytes: 990,
    missingFiles: 1,
    corruptedPieces: 0,
    unreadableFiles: 0,
    repairable: true,
    checkedAt: '2026-09-14T15:10:50Z',
    ...patch,
  } as VerifyState;
}

async function expectHeld(button: HTMLElement, reason: string) {
  expect(tabbable(button)).toBe(true);
  expect(button.getAttribute('aria-disabled')).toBe('true');
  expect(description(button)).toBe(reason);
  await user().click(button);
}

describe('VerifyCard held actions', () => {
  it('offers only Stop while a run goes: Verify and Repair start nothing then', async () => {
    renderDom(VerifyCard, { gameId: 'g', state: state({ repairing: true }), running: false });
    expect(screen.getAllByRole('button').map((b) => b.textContent?.trim())).toEqual([msg('verify.stopRepair')]);
    expect(verify).not.toHaveBeenCalled();
    expect(repair).not.toHaveBeenCalled();
  });

  it('holds Verify and Repair while the game runs, each saying to close it before its own action', async () => {
    renderDom(VerifyCard, { gameId: 'g', state: state(), running: true });
    await expectHeld(screen.getByRole('button', { name: msg('verify.verifyFiles') }), msg('verify.gameRunningVerify'));
    await expectHeld(screen.getByRole('button', { name: msg('verify.repair') }), msg('verify.gameRunningRepair'));
    expect(verify).not.toHaveBeenCalled();
    expect(repair).not.toHaveBeenCalled();
  });

  it('says the game runs under the card only while Verify is what it offers, not under Stop', () => {
    const view = renderDom(VerifyCard, { gameId: 'g', state: state({ running: true }), running: true });
    expect(screen.getByRole('button', { name: msg('verify.stopVerify') })).toBeTruthy();
    expect(screen.queryByText(msg('verify.gameRunningVerify'), { selector: 'p' })).toBeNull();

    view.unmount();
    renderDom(VerifyCard, { gameId: 'g', state: state(), running: true });
    expect(screen.getByText(msg('verify.gameRunningVerify'), { selector: 'p' })).toBeTruthy();
  });

  it('holds the manifest record while the game runs', async () => {
    renderDom(VerifyCard, { gameId: 'g', state: state({ method: 'unavailable' }), running: true });
    await expectHeld(screen.getByRole('button', { name: msg('verify.createManifest') }), msg('verify.gameRunningManifest'));
    expect(createManifest).not.toHaveBeenCalled();
  });
});
