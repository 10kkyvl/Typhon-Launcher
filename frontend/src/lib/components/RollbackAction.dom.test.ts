import { screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { rollbackBusy, rollbackInfo } from '../stores/selfupdate';
import { noRollback } from '../services/selfupdate';
import { renderDom } from '../testing/dom';
import RollbackAction from './RollbackAction.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

afterEach(() => {
  rollbackBusy.set(false);
  rollbackInfo.set(noRollback());
});

describe('RollbackAction while the rollback runs', () => {
  it('stays focused and busy, and a press opens no second question', async () => {
    rollbackInfo.set({ available: true, version: '1.4.0', reason: '', reasonCode: '' });
    const { user } = renderDom(RollbackAction);
    const button = screen.getByRole('button', { name: msg('ui.rollbackButton', { version: '1.4.0' }) });
    button.focus();

    rollbackBusy.set(true);
    await Promise.resolve();

    expect(button.getAttribute('aria-busy')).toBe('true');
    expect((button as HTMLButtonElement).disabled).toBe(false);
    expect(document.activeElement).toBe(button);
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
