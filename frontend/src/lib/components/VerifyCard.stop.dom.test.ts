import { cleanup, screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { sentence } from '../library/errors';
import { cancelVerify, repairGame, verifyGame, type VerifyState } from '../services/updates';
import { initUpdates, stopping, verifications } from '../stores/updates';
import { toasts } from '../stores/toasts';
import { renderDom, user } from '../testing/dom';
import VerifyCard from './VerifyCard.svelte';

const handlers = vi.hoisted(() => ({}) as Record<string, (event: { data: unknown }) => void>);

vi.mock('@wailsio/runtime', async () => {
  const runtime = (await import('../testing/dom')).wailsRuntime();
  runtime.Events.On = vi.fn((name: string | undefined, cb: (event: unknown) => void) => {
    if (name) handlers[name] = cb as (event: { data: unknown }) => void;
    return () => {};
  });
  return runtime;
});
vi.mock('../services/backend', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/backend')>()),
  inWails: true,
}));
vi.mock('../services/updates', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/updates')>()),
  listUpdates: vi.fn(async () => []),
  cancelVerify: vi.fn(async () => {}),
  verifyGame: vi.fn(async () => {}),
  repairGame: vi.fn(async () => {}),
}));

function verdict(gameId: string, patch: Partial<VerifyState> = {}): VerifyState {
  return {
    gameId,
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
    stopped: false,
    ...patch,
  };
}

function emit(name: string, state: VerifyState) {
  handlers[name]({ data: state });
}

function said(): { message: string; kind: string }[] {
  return get(toasts).map((t) => ({ message: t.message, kind: t.kind }));
}

function stopButton(name: string): HTMLElement {
  return screen.getByRole('button', { name });
}

beforeAll(async () => {
  await initUpdates();
});

afterEach(() => {
  cleanup();
  vi.mocked(cancelVerify).mockReset();
  vi.mocked(cancelVerify).mockResolvedValue(undefined);
  verifications.set({});
  stopping.set({});
  toasts.set([]);
});

describe('VerifyCard Stop', () => {
  it('stops a check once, stays busy until the end arrives, then shows the earlier verdict with focus on Verify', async () => {
    emit('verify:started', verdict('g', { running: true, progress: 0.4 }));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });

    const stop = stopButton(msg('verify.stopVerify'));
    expect(stop.getAttribute('aria-disabled')).toBeNull();
    expect(screen.queryByRole('button', { name: msg('verify.verifyFiles') })).toBeNull();

    await user().click(stop);
    expect(cancelVerify).toHaveBeenCalledTimes(1);
    expect(cancelVerify).toHaveBeenCalledWith('g');
    expect(stop.getAttribute('aria-busy')).toBe('true');
    await user().click(stop);
    expect(cancelVerify).toHaveBeenCalledTimes(1);
    expect(stop.getAttribute('aria-busy')).toBe('true');

    emit('verify:completed', verdict('g', { stopped: true }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });

    expect(screen.getByText(msg('verify.damageFound'))).toBeTruthy();
    const verifyFiles = screen.getByRole('button', { name: msg('verify.verifyFiles') });
    expect(screen.getByRole('button', { name: msg('verify.repair') })).toBeTruthy();
    await vi.waitFor(() => expect(document.activeElement).toBe(verifyFiles));
    expect(view.container.contains(document.activeElement)).toBe(true);
    expect(said()).toEqual([{ message: msg('state.updatesVerifyStopped'), kind: 'info' }]);
  });

  it('names Stop for a repair and says the files are as they were when it ends stopped', async () => {
    emit('repair:started', verdict('g', { repairing: true }));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });

    await user().click(stopButton(msg('verify.stopRepair')));
    expect(cancelVerify).toHaveBeenCalledWith('g');

    emit('repair:completed', verdict('g', { stopped: true }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });

    await vi.waitFor(() =>
      expect(document.activeElement).toBe(screen.getByRole('button', { name: msg('verify.verifyFiles') })),
    );
    expect(said()).toEqual([{ message: msg('state.updatesRepairStopped'), kind: 'info' }]);
  });

  it.each([
    ['updates.not_tracked', null],
    ['updates.busy', 'errUpdates.updatesBusy'],
    ['library.unknown_thing', 'errUpdates.fallback'],
  ] as const)('a refusal %s gives the control back and says %s', async (code, words) => {
    vi.mocked(cancelVerify).mockRejectedValueOnce(new Error(`typhon:${code}: refused`));
    emit('verify:started', verdict('g', { running: true }));
    renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });

    const stop = stopButton(msg('verify.stopVerify'));
    await user().click(stop);
    await vi.waitFor(() => expect(stop.getAttribute('aria-busy')).toBeNull());
    expect(said()).toEqual(words ? [{ message: sentence(msg(words)), kind: 'danger' }] : []);

    await user().click(stop);
    expect(cancelVerify).toHaveBeenCalledTimes(2);
  });

  // Go ends a run whose end it could not save with the verdict it last saved and this code.
  it.each([
    ['check', 'verify:started', 'verify:completed', { running: true }, 'verify.stopVerify', []],
    ['repair', 'repair:started', 'repair:completed', { repairing: true }, 'verify.stopRepair', ['state.updatesRepairIncomplete']],
  ] as const)('ends a stopped %s whose end Go could not save, with the words of that', async (_, started, ended, run, stopName, toastKeys) => {
    emit(started, verdict('g', run));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    await user().click(stopButton(msg(stopName)));
    expect(get(stopping)).toEqual({ g: true });

    const words = msg('errUpdates.updatesVerifyStateUnsaved');
    emit(ended, verdict('g', { error: 'typhon:updates.verify_state_unsaved: the result of the file check could not be saved: save verifications: permission denied' }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });

    expect(get(stopping)).toEqual({});
    expect(screen.getByRole('button', { name: msg('verify.verifyFiles') })).toBeTruthy();
    expect(screen.getByRole('button', { name: msg('verify.repair') })).toBeTruthy();
    expect(screen.getByText(words)).toBeTruthy();
    expect(said()).toEqual(toastKeys.map((key) => ({ message: msg(key, { error: words }), kind: 'danger' })));
  });

  it('ends the busy Stop when another event says the run is no longer running', async () => {
    emit('verify:started', verdict('g', { running: true }));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    const stop = stopButton(msg('verify.stopVerify'));
    await user().click(stop);
    expect(stop.getAttribute('aria-busy')).toBe('true');

    emit('verify:updated', verdict('g', { running: false, checkedAt: null, missingFiles: 0 }));
    emit('verify:started', verdict('g', { running: true }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });

    expect(stopButton(msg('verify.stopVerify')).getAttribute('aria-busy')).toBeNull();
  });

  it('keeps the stop to its own game when the page moves to another one', async () => {
    emit('verify:started', verdict('g', { running: true }));
    emit('verify:started', verdict('h', { running: true }));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    await user().click(stopButton(msg('verify.stopVerify')));

    await view.rerender({ gameId: 'h', state: get(verifications).h, running: false });
    expect(stopButton(msg('verify.stopVerify')).getAttribute('aria-busy')).toBeNull();

    emit('verify:completed', verdict('g', { stopped: true }));
    await view.rerender({ gameId: 'h', state: get(verifications).h, running: false });
    expect(stopButton(msg('verify.stopVerify'))).toBeTruthy();
    expect(said()).toEqual([{ message: msg('state.updatesVerifyStopped'), kind: 'info' }]);
    emit('verify:completed', verdict('h'));
  });

  it('takes a late end for a page that is gone without a throw and still says it', async () => {
    emit('repair:started', verdict('g', { repairing: true }));
    renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    await user().click(stopButton(msg('verify.stopRepair')));
    cleanup();

    expect(() => emit('repair:completed', verdict('g', { stopped: true }))).not.toThrow();
    expect(said()).toEqual([{ message: msg('state.updatesRepairStopped'), kind: 'info' }]);
    expect(get(verifications).g.repairing).toBe(false);
  });

  it('hands the focus from a pressed Verify to Stop when the check starts', async () => {
    emit('verify:completed', verdict('g'));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    const verifyFiles = screen.getByRole('button', { name: msg('verify.verifyFiles') });
    verifyFiles.focus();
    await user().keyboard('{Enter}');
    expect(verifyGame).toHaveBeenCalledWith('g');

    emit('verify:started', verdict('g', { running: true }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });
    await vi.waitFor(() => expect(document.activeElement).toBe(stopButton(msg('verify.stopVerify'))));
    emit('verify:completed', verdict('g'));
  });

  it('hands the focus from a pressed Repair to Stop when the repair starts', async () => {
    emit('verify:completed', verdict('g'));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    const repairFiles = screen.getByRole('button', { name: msg('verify.repair') });
    repairFiles.focus();
    await user().keyboard('{Enter}');
    expect(repairGame).toHaveBeenCalledWith('g');

    emit('repair:started', verdict('g', { repairing: true }));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });
    await vi.waitFor(() => expect(document.activeElement).toBe(stopButton(msg('verify.stopRepair'))));
    emit('repair:completed', verdict('g'));
  });

  it('hands the focus from an unpressed Stop to Verify when the check ends on its own', async () => {
    emit('verify:started', verdict('g', { running: true }));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    stopButton(msg('verify.stopVerify')).focus();

    emit('verify:completed', verdict('g'));
    await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });
    await vi.waitFor(() =>
      expect(document.activeElement).toBe(screen.getByRole('button', { name: msg('verify.verifyFiles') })),
    );
    expect(cancelVerify).not.toHaveBeenCalled();
  });

  it('leaves the focus alone when it is outside the card as the run starts and ends', async () => {
    const outside = document.createElement('button');
    outside.textContent = 'outside';
    document.body.append(outside);
    try {
      emit('verify:completed', verdict('g'));
      const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
      outside.focus();

      emit('verify:started', verdict('g', { running: true }));
      await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });
      await new Promise((resolve) => setTimeout(resolve, 50));
      expect(document.activeElement).toBe(outside);

      emit('verify:completed', verdict('g'));
      await view.rerender({ gameId: 'g', state: get(verifications).g, running: false });
      await new Promise((resolve) => setTimeout(resolve, 50));
      expect(document.activeElement).toBe(outside);
    } finally {
      outside.remove();
    }
  });

  it('does not hand the focus to Verify of another game the page turns to', async () => {
    emit('verify:started', verdict('g', { running: true }));
    emit('verify:completed', verdict('h'));
    const view = renderDom(VerifyCard, { gameId: 'g', state: get(verifications).g, running: false });
    const stop = stopButton(msg('verify.stopVerify'));
    stop.focus();
    await user().click(stop);
    await view.rerender({ gameId: 'h', state: get(verifications).h, running: false });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(document.activeElement).toBe(document.body);
    emit('verify:completed', verdict('g', { stopped: true }));
  });
});
