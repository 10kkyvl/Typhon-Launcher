import { render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../lib/i18n';
import { getGames, getRunningGames, stopGame, type LibraryGame } from '../lib/services/library';
import { user } from '../lib/testing/dom';
import { description, tabbable } from '../lib/testing/hints';
import OverlayGame from './OverlayGame.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/backend', () => ({ inWails: false }));
vi.mock('../lib/services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/services/library')>()),
  getGames: vi.fn(),
  getRunningGames: vi.fn(),
  stopGame: vi.fn(),
}));
vi.mock('../lib/services/overlay', () => ({ hideOverlay: vi.fn(async () => {}) }));

beforeEach(() => {
  vi.mocked(getRunningGames).mockResolvedValue(['g1']);
  vi.mocked(getGames).mockResolvedValue([{ id: 'g1', title: 'Hades' } as LibraryGame]);
});

afterEach(() => {
  vi.mocked(getGames).mockReset();
  vi.mocked(getRunningGames).mockReset();
  vi.mocked(stopGame).mockReset();
  document.body.replaceChildren();
  locale.set('ru');
});

describe('the overlay: closing the running game', () => {
  it.each(['ru', 'en'] as const)('%s: a refused close says what failed, then the reason, under the confirmation', async (lang) => {
    locale.set(lang);
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('typhon:library.process_gone: gone'));
    render(OverlayGame, { props: { active: true } });
    const keys = user();

    await keys.click(await screen.findByRole('button', { name: msg('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: msg('overlay.closeGameConfirm') }));

    const section = screen.getByRole('region', { name: msg('overlay.gameLabel') });
    const action = msg('overlay.closeGameFailed');
    const reason = msg('library.process_gone');
    const said = lang === 'ru' ? msg('common.failedReason', { action, reason }) : msg('common.failedReasonSentence', { action, reason });
    expect((await within(section).findByRole('alert')).textContent).toBe(said);
  });
});

describe('the overlay: while the game closes', () => {
  it('holds Cancel, says why and keeps the confirmation', async () => {
    vi.mocked(stopGame).mockReturnValueOnce(new Promise(() => {}));
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    await keys.click(await screen.findByRole('button', { name: msg('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: msg('overlay.closeGameConfirm') }));
    const cancel = screen.getByRole('button', { name: msg('common.cancel') });

    expect(tabbable(cancel)).toBe(true);
    expect(cancel.getAttribute('aria-disabled')).toBe('true');
    expect(description(cancel)).toBe(msg('modals.actionRunning'));
    cancel.focus();
    await keys.keyboard('{Enter}');
    await keys.click(cancel);

    expect(screen.getByText(msg('overlay.closeGameNote'))).toBeTruthy();
    expect(screen.getByRole('button', { name: msg('overlay.closingGame') })).toBeTruthy();
  });

  it('keeps the pressed close in focus and busy, under its own words, and closes once', async () => {
    vi.mocked(stopGame).mockReturnValueOnce(new Promise(() => {}));
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    await keys.click(await screen.findByRole('button', { name: msg('overlay.closeGame') }));
    const confirm = screen.getByRole('button', { name: msg('overlay.closeGameConfirm') }) as HTMLButtonElement;
    confirm.focus();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');
    await keys.click(confirm);

    expect(confirm.textContent?.trim()).toBe(msg('overlay.closingGame'));
    expect([confirm.disabled, confirm.getAttribute('aria-busy'), document.activeElement === confirm]).toEqual([false, 'true', true]);
    expect(stopGame).toHaveBeenCalledTimes(1);
  });
});
