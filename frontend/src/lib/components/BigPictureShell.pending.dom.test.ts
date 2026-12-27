import { render, screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { setWindowReady, takePendingLaunch } from '../stores/pendingLaunch';
import { biosPrompt } from '../stores/biosPrompt';
import { emulatorPrompt } from '../stores/emulatorPrompt';
import { libraryLoaded, runningGames } from '../stores/library';
import { toasts } from '../stores/toasts';
import { stubResizeObserver } from '../testing/resizeObserver';
import BigPictureHarness from '../testing/BigPictureHarness.svelte';

const { take, play, profile, restore } = vi.hoisted(() => ({
  take: vi.fn(), play: vi.fn(), profile: vi.fn(), restore: vi.fn(async () => {}),
}));

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('../../../bindings/typhon/pendinglaunchservice', () => ({ TakePending: take }));
vi.mock('../../../bindings/typhon/internal/library', () => ({ Service: {
  PlayGame: play, PlayGameProfile: profile,
  GetGames: async () => [{ id: 'game-1', title: 'Waves', emulation: { platform: 'ps2' } }],
} }));
vi.mock('../../../bindings/typhon/internal/metadata', () => ({ Service: { SetLanguage: vi.fn(async () => {}) } }));
vi.mock('../services/emulators', () => ({
  listPlatforms: async () => [{ id: 'ps2', name: 'PlayStation 2', emulator: 'PCSX2' }],
  biosFolder: async () => '/test/bios',
  selectEmulatorFile: async () => '/test/emulator',
  setEmulatorPath: async () => {},
  openOfficialPage: vi.fn(), openBiosFolder: vi.fn(),
}));
vi.mock('../bigpicture/mode', async (original) => ({
  ...(await original<typeof import('../bigpicture/mode')>()), restoreBigPictureWindow: restore,
}));
vi.mock('../bigpicture/components/HomePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));

const held = { gameId: 'game-1', code: 'cloud.conflict_unresolved' };
const emulator = { gameId: 'game-1', code: 'emulators.not_configured', platform: 'ps2' };
let pad: { pressed: boolean; value: number }[];
let app: HTMLDivElement;

beforeEach(() => {
  stubResizeObserver();
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(() => [{}] as unknown as DOMRectList);
  pad = Array.from({ length: 16 }, () => ({ pressed: false, value: 0 }));
  const controller = { id: 'Gamepad', connected: true, index: 0, mapping: 'standard', buttons: pad, axes: [0, 0, 0, 0] };
  Object.defineProperty(navigator, 'getGamepads', { value: () => [controller], configurable: true });
  setWindowReady(true);
  libraryLoaded.set(true);
});

afterEach(() => {
  vi.unstubAllGlobals();
  setWindowReady(false);
  libraryLoaded.set(false);
  get(biosPrompt)?.settle(false);
  get(emulatorPrompt)?.settle(false);
  runningGames.set(new Set());
  toasts.set([]);
  take.mockReset();
  play.mockReset();
  profile.mockReset();
  restore.mockClear();
  app.remove();
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, 'getGamepads');
});

async function press(index: number) {
  for (const pressed of [true, false]) {
    pad[index] = { pressed, value: Number(pressed) };
    await new Promise((done) => requestAnimationFrame(done));
    await new Promise((done) => requestAnimationFrame(done));
  }
}

async function useButton(dialog: HTMLElement, name: string) {
  const button = await within(dialog).findByRole('button', { name });
  await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
  for (let i = 0; i < 7 && button !== document.activeElement; i++) await press(15);
  expect(document.activeElement === button).toBe(true);
  await press(0);
}

async function show() {
  const result = render(BigPictureHarness, { target: app });
  const first = await screen.findByRole('button', { name: 'Play' });
  await vi.waitFor(() => expect(document.activeElement === first).toBe(true));
  const details = screen.getByRole('button', { name: 'Details' });
  details.focus();
  return { first, details, ...result };
}

async function finish(pending: Promise<void>, first: HTMLElement, details: HTMLElement) {
  runningGames.set(new Set(['game-1']));
  await pending;
  expect(restore).not.toHaveBeenCalled();
  first.focus();
  runningGames.set(new Set());
  await vi.waitFor(() => expect(restore).toHaveBeenCalledTimes(1));
  await vi.waitFor(() => expect(document.activeElement === details).toBe(true));
  expect(get(toasts)).toEqual([]);
}

describe('Big Picture owns the launches it resumes for the tray and shortcuts', () => {
  it.each([undefined, '', 'alternate'])('returns to the same control after a save hold (profile %s)', async (profileId) => {
    const { first, details } = await show();
    take.mockResolvedValue({ ...held, profileLaunch: profileId !== undefined, profileId });
    const pending = takePendingLaunch();
    await vi.waitFor(() => expect(play.mock.calls.length + profile.mock.calls.length).toBe(1));
    if (profileId === undefined) expect(play).toHaveBeenCalledWith(held.gameId);
    else expect(profile).toHaveBeenCalledWith(held.gameId, profileId);
    await finish(pending, first, details);
  });

  it('keeps both emulator and BIOS questions above the shell and owns the successful retry', async () => {
    const { first, details } = await show();
    const missing = new Error('typhon:emulators.bios_missing: still missing');
    play.mockRejectedValueOnce(missing).mockRejectedValueOnce(missing).mockResolvedValueOnce(undefined);
    take.mockResolvedValueOnce(emulator);
    const pending = takePendingLaunch();
    const shell = document.querySelector('[data-big-picture]')!;
    const setup = await screen.findByRole('dialog', { name: msg('emul.neededTitle') });
    expect(shell.hasAttribute('inert')).toBe(true);
    expect(shell.contains(setup)).toBe(false);
    await useButton(setup, msg('emul.neededChoose'));
    const bios = await screen.findByRole('dialog', { name: msg('emul.biosTitle') });
    expect(shell.hasAttribute('inert')).toBe(true);
    expect(shell.contains(bios)).toBe(false);
    expect(await within(bios).findByText('/test/bios')).toBeTruthy();
    await useButton(bios, msg('emul.biosRetry'));
    await within(bios).findByText(msg('emul.biosStillMissing'));
    await useButton(bios, msg('emul.biosRetry'));
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(play).toHaveBeenCalledTimes(3);
    await finish(pending, first, details);
  });

  it('cancels the setup with B and never claims a subsequent external launch', async () => {
    await show();
    take.mockResolvedValueOnce(emulator);
    const pending = takePendingLaunch();
    await screen.findByRole('dialog', { name: msg('emul.neededTitle') });
    await press(1);
    await pending;
    runningGames.set(new Set(['game-1']));
    runningGames.set(new Set());
    expect(restore).not.toHaveBeenCalled();
    expect(play).not.toHaveBeenCalled();
  });

  it('drops a duplicate without replacing the original return point, and releases the session on exit', async () => {
    const { first, details, unmount } = await show();
    take.mockResolvedValue(held);
    const pending = takePendingLaunch();
    await vi.waitFor(() => expect(play).toHaveBeenCalledTimes(1));
    first.focus();
    const repeat = takePendingLaunch();
    await vi.waitFor(() => expect(take).toHaveBeenCalledTimes(2));
    await finish(Promise.all([pending, repeat]).then(() => {}), first, details);
    expect(play).toHaveBeenCalledTimes(1);
    await unmount();
    await takePendingLaunch();
    expect(play).toHaveBeenCalledTimes(2);
    expect(restore).toHaveBeenCalledTimes(1);
  });
});
