import { render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { locale, msg, type MessageKey } from '../lib/i18n';
import { getGames, getRunningGames, stopGame, type LibraryGame } from '../lib/services/library';
import { hideOverlay } from '../lib/services/overlay';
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

const named = (action: MessageKey, game = 'Hades') => msg('overlay.gameControl', { label: msg(action), game });

beforeEach(() => {
  vi.mocked(getRunningGames).mockResolvedValue(['g1']);
  vi.mocked(getGames).mockResolvedValue([{ id: 'g1', title: 'Hades' } as LibraryGame]);
});

afterEach(() => {
  vi.mocked(getGames).mockReset();
  vi.mocked(getRunningGames).mockReset();
  vi.mocked(stopGame).mockReset();
  vi.mocked(hideOverlay).mockClear();
  document.body.replaceChildren();
  locale.set('ru');
});

describe('the overlay: closing the running game', () => {
  it.each(['ru', 'en'] as const)('%s: a refused close says what failed, then the reason, under the confirmation', async (lang) => {
    locale.set(lang);
    vi.mocked(stopGame).mockRejectedValueOnce(new Error('typhon:library.process_gone: gone'));
    render(OverlayGame, { props: { active: true } });
    const keys = user();

    await keys.click(await screen.findByRole('button', { name: named('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm') }));

    const section = screen.getByRole('region', { name: named('overlay.gameLabel') });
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
    await keys.click(await screen.findByRole('button', { name: named('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm') }));
    const cancel = screen.getByRole('button', { name: named('common.cancel') });

    expect(tabbable(cancel)).toBe(true);
    expect(cancel.getAttribute('aria-disabled')).toBe('true');
    expect(description(cancel)).toBe([msg('overlay.closeGameNote'), msg('modals.actionRunning')].join(' '));
    cancel.focus();
    await keys.keyboard('{Enter}');
    await keys.click(cancel);

    expect(screen.getByText(msg('overlay.closeGameNote'))).toBeTruthy();
    expect(screen.getByRole('button', { name: named('overlay.closingGame') })).toBeTruthy();
  });

  it('keeps the pressed close in focus and busy, under its own words, and closes once', async () => {
    vi.mocked(stopGame).mockReturnValueOnce(new Promise(() => {}));
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    await keys.click(await screen.findByRole('button', { name: named('overlay.closeGame') }));
    const confirm = screen.getByRole('button', { name: named('overlay.closeGameConfirm') }) as HTMLButtonElement;
    confirm.focus();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');
    await keys.click(confirm);

    expect(confirm.textContent?.trim()).toBe(msg('overlay.closingGame'));
    expect([confirm.disabled, confirm.getAttribute('aria-busy'), document.activeElement === confirm]).toEqual([false, 'true', true]);
    expect(stopGame).toHaveBeenCalledTimes(1);
  });
});

describe('the overlay: which game is being closed', () => {
  beforeEach(() => {
    vi.mocked(getRunningGames).mockResolvedValue(['g1', 'g2']);
    vi.mocked(getGames).mockResolvedValue([
      { id: 'g1', title: 'Hades' },
      { id: 'g2', title: 'Celeste' },
    ] as LibraryGame[]);
  });

  it.each(['Same title', ''])('distinguishes duplicate titles even before the library loads: %s', async (title) => {
    vi.mocked(getGames).mockResolvedValue(title ? [{ id: 'g1', title }, { id: 'g2', title }] as LibraryGame[] : []);
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    const game = title || msg('overlay.gameUntitled');
    const one = msg('overlay.gamePosition', { game, number: 1 });
    const two = msg('overlay.gamePosition', { game, number: 2 });
    await screen.findByRole('button', { name: named('overlay.closeGame', one) });
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGame', two) }));
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm', two) }));
    expect(stopGame).toHaveBeenCalledExactlyOnceWith('g2');
  });

  it('hands keyboard focus to Cancel and back to the same game', async () => {
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    const second = await screen.findByRole('button', { name: named('overlay.closeGame', 'Celeste') });
    second.focus();
    await keys.keyboard('{Enter}');
    const cancel = screen.getByRole('button', { name: named('common.cancel', 'Celeste') });
    expect(document.activeElement).toBe(cancel);
    expect(description(cancel)).toBe(msg('overlay.closeGameNote'));
    expect(description(screen.getByRole('button', { name: named('overlay.closeGameConfirm', 'Celeste') }))).toBe(msg('overlay.closeGameNote'));
    await keys.keyboard('{Enter}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: named('overlay.closeGame', 'Celeste') }));
    expect(stopGame).not.toHaveBeenCalled();
  });

  it('keeps a pending close and its refusal with that game and clears it for the next one', async () => {
    const pending = Promise.withResolvers<void>();
    vi.mocked(stopGame).mockReturnValueOnce(pending.promise);
    render(OverlayGame, { props: { active: true } });
    const keys = user();
    const first = await screen.findByRole('button', { name: named('overlay.closeGame') });
    const other = screen.getByRole('button', { name: named('overlay.closeGame', 'Celeste') });
    const row = screen.getByRole('region', { name: named('overlay.gameLabel') });
    const next = screen.getByRole('region', { name: named('overlay.gameLabel', 'Celeste') });
    await keys.click(first);
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm') }));
    other.focus();
    await keys.keyboard('{Enter}');
    await keys.click(other);
    expect(other.getAttribute('aria-disabled')).toBe('true');
    expect(description(other)).toBe(msg('modals.actionRunning'));
    pending.reject(new Error('typhon:library.process_gone'));
    expect((await within(row).findByRole('alert')).textContent).toContain(msg('overlay.closeGameFailed'));
    expect(within(next).queryByRole('alert')).toBeNull();
    await keys.click(other);
    expect(within(next).getByRole('button', { name: named('overlay.closeGameConfirm', 'Celeste') })).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(stopGame).toHaveBeenCalledExactlyOnceWith('g1');
  });

  it('keeps the pending confirmation on return so its error still has a home', async () => {
    const pending = Promise.withResolvers<void>();
    vi.mocked(stopGame).mockReturnValueOnce(pending.promise);
    const view = render(OverlayGame, { props: { active: true } });
    const keys = user();
    await keys.click(await screen.findByRole('button', { name: named('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm') }));
    await view.rerender({ active: false });
    await view.rerender({ active: true });
    pending.reject(new Error('typhon:library.process_gone'));
    expect((await screen.findByRole('alert')).textContent).toContain(msg('overlay.closeGameFailed'));
    expect(hideOverlay).not.toHaveBeenCalled();
  });

  it('does not hide a reopened overlay or restore a stopped game from a late read', async () => {
    const pending = Promise.withResolvers<void>();
    const old = Promise.withResolvers<string[]>();
    vi.mocked(stopGame).mockReturnValueOnce(pending.promise);
    const view = render(OverlayGame, { props: { active: true } });
    const keys = user();
    await keys.click(await screen.findByRole('button', { name: named('overlay.closeGame') }));
    await keys.click(screen.getByRole('button', { name: named('overlay.closeGameConfirm') }));
    vi.mocked(getRunningGames).mockReturnValueOnce(old.promise).mockResolvedValue(['g2']);
    await view.rerender({ active: false });
    await view.rerender({ active: true });
    pending.resolve();
    await vi.waitFor(() => expect(screen.queryByText('Hades')).toBeNull());
    old.resolve(['g1', 'g2']);
    await old.promise;
    await tick();
    expect(screen.queryByText('Hades')).toBeNull();
    expect(screen.getByText('Celeste')).toBeTruthy();
    expect(hideOverlay).not.toHaveBeenCalled();
  });
});
