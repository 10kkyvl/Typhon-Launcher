import { render, screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { launchGame } from '../services/library';
import { biosFolder, listPlatforms, openBiosFolder, type PlatformStatus } from '../services/emulators';
import { askForBios, biosPrompt } from '../stores/biosPrompt';
import { toasts } from '../stores/toasts';
import { user } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { held, sentToGo } from '../testing/gameDialogsTesting';
import BiosNeededModal from './BiosNeededModal.svelte';

const { play, games } = vi.hoisted(() => ({ play: vi.fn(), games: vi.fn() }));
vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());
vi.mock('../../../bindings/typhon/internal/library', async (importOriginal) => {
  const real = await importOriginal<typeof import('../../../bindings/typhon/internal/library')>();
  return { ...real, Service: { ...real.Service, PlayGame: play, GetGames: games } };
});
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('../services/emulators', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/emulators')>()),
  listPlatforms: vi.fn(),
  biosFolder: vi.fn(),
  openBiosFolder: vi.fn(),
}));

const ps2 = { id: 'ps2', name: 'PlayStation 2', emulator: 'PCSX2' } as PlatformStatus;
const ps1 = { id: 'ps1', name: 'PlayStation', emulator: 'DuckStation' } as PlatformStatus;

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  vi.mocked(listPlatforms).mockResolvedValue([ps2, ps1]);
  vi.mocked(biosFolder).mockImplementation(async (platform: string) => `/bios/${platform}`);
});

afterEach(() => {
  const sent = sentToGo();
  resetBindings();
  get(biosPrompt)?.settle(false);
  toasts.set([]);
  vi.clearAllMocks();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
});

const toastTexts = () => get(toasts).map((item) => [item.kind, item.message]);

async function ask(platform = 'ps2', stillMissing = false) {
  const answer = askForBios(platform, stillMissing);
  const dialog = await screen.findByRole('dialog', { name: msg('emul.biosTitle') });
  return { answer, dialog };
}

const button = (dialog: HTMLElement, key: Parameters<typeof msg>[0]) => within(dialog).getByRole('button', { name: msg(key) });

describe('BiosNeededModal: the standing prompt', () => {
  it('says what is missing and where it goes, with Cancel focused first; Check again answers the launch with yes', async () => {
    render(BiosNeededModal, { target: app });
    const { answer, dialog } = await ask();
    const keys = user();

    expect(await within(dialog).findByText('/bios/ps2')).toBeTruthy();
    expect(dialog.textContent).toContain(msg('emul.biosText', { emulator: 'PCSX2', console: 'PlayStation 2' }));
    expect(document.activeElement).toBe(button(dialog, 'common.cancel'));

    await keys.click(button(dialog, 'emul.biosRetry'));
    const check = await answer;
    expect(check).not.toBeNull();
    check?.done();
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('opens the folder once per press, busy while it opens', async () => {
    const opening = held<void>();
    vi.mocked(openBiosFolder).mockReturnValueOnce(opening.promise);
    render(BiosNeededModal, { target: app });
    const { dialog } = await ask();
    const keys = user();
    await within(dialog).findByText('/bios/ps2');
    const open = button(dialog, 'emul.biosOpenFolder');
    open.focus();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');

    expect(open.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(open);
    expect(vi.mocked(openBiosFolder).mock.calls).toEqual([['ps2']]);
    opening.resolve();
  });

  it('holds Open folder with a reason while the folder is read: it stays reachable', async () => {
    vi.mocked(biosFolder).mockReturnValueOnce(new Promise(() => {}));
    render(BiosNeededModal, { target: app });
    const { dialog } = await ask();

    const open = button(dialog, 'emul.biosOpenFolder');
    expect(open).toHaveProperty('disabled', false);
    expect(open.getAttribute('aria-disabled')).toBe('true');
  });

  it('says a refused open that is a whole sentence alone', async () => {
    vi.mocked(openBiosFolder).mockRejectedValueOnce(new Error('typhon:emulators.bios_dir_unknown: no'));
    render(BiosNeededModal, { target: app });
    const { dialog } = await ask();
    const keys = user();
    await within(dialog).findByText('/bios/ps2');

    await keys.click(button(dialog, 'emul.biosOpenFolder'));

    expect((await within(dialog).findByRole('alert')).textContent?.trim()).toBe(msg('emulators.bios_dir_unknown'));
    expect(toastTexts()).toEqual([]);
  });

  it('says a refused open by code, after what failed', async () => {
    vi.mocked(openBiosFolder).mockRejectedValueOnce(new Error('typhon:emulators.not_configured: none'));
    render(BiosNeededModal, { target: app });
    const { dialog } = await ask();
    const keys = user();
    await within(dialog).findByText('/bios/ps2');

    await keys.click(button(dialog, 'emul.biosOpenFolder'));

    expect((await within(dialog).findByRole('alert')).textContent?.trim()).toBe(
      msg('common.failedReason', { action: msg('emul.biosOpenFailed'), reason: msg('emulators.not_configured') }),
    );
  });

  it('says a folder that could not be found by code, after saying the lookup failed, not the open', async () => {
    vi.mocked(biosFolder).mockRejectedValueOnce(new Error('typhon:emulators.unknown_platform: x'));
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    render(BiosNeededModal, { target: app });
    const { dialog } = await ask();

    expect((await within(dialog).findByRole('alert')).textContent?.trim()).toBe(
      msg('common.failedReason', { action: msg('emul.biosFolderFindFailed'), reason: msg('emulators.unknown_platform') }),
    );
  });

  it('says a failed lookup and a failed open in different words', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    vi.mocked(biosFolder).mockRejectedValueOnce(new Error('disk'));
    render(BiosNeededModal, { target: app });
    const lookup = await ask();
    const lookupText = (await within(lookup.dialog).findByRole('alert')).textContent?.trim();
    get(biosPrompt)?.settle(false);
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    vi.mocked(openBiosFolder).mockRejectedValueOnce(new Error('disk'));
    const opened = await ask();
    await within(opened.dialog).findByText('/bios/ps2');
    await user().click(button(opened.dialog, 'emul.biosOpenFolder'));
    const openText = (await within(opened.dialog).findByRole('alert')).textContent?.trim();

    expect(lookupText).toBe(msg('emul.biosFolderFindFailed'));
    expect(openText).toBe(msg('emul.biosOpenFailed'));
  });
});

describe('BiosNeededModal: replaced by another launch while the folder opens', () => {
  async function replaced() {
    const opening = held<void>();
    vi.mocked(openBiosFolder).mockReturnValueOnce(opening.promise);
    render(BiosNeededModal, { target: app });
    const first = await ask();
    const keys = user();
    await within(first.dialog).findByText('/bios/ps2');
    await keys.click(button(first.dialog, 'emul.biosOpenFolder'));
    const second = await ask('ps1');
    await within(second.dialog).findByText('/bios/ps1');
    return { opening, second };
  }

  it('a late refusal paints nothing in the new prompt and is said once in a toast naming the emulator, after what failed', async () => {
    const { opening, second } = await replaced();
    const open = button(second.dialog, 'emul.biosOpenFolder');
    expect(open.getAttribute('aria-busy')).toBeNull();

    opening.reject(new Error('typhon:emulators.not_configured: none'));

    await vi.waitFor(() =>
      expect(toastTexts()).toEqual([
        ['danger', msg('common.failedReason', { action: msg('emul.biosOpenFailedFor', { emulator: 'PCSX2' }), reason: msg('emulators.not_configured') })],
      ]),
    );
    expect(within(second.dialog).queryByRole('alert')).toBeNull();
    expect(open.getAttribute('aria-busy')).toBeNull();
  });

  it('a late refusal that is a whole sentence is said after the emulator it concerns', async () => {
    const { opening } = await replaced();

    opening.reject(new Error('typhon:emulators.bios_dir_unknown: no'));

    await vi.waitFor(() =>
      expect(toastTexts()).toEqual([['danger', 'Не удалось открыть папку BIOS для PCSX2. Не удалось определить папку BIOS этого эмулятора']]),
    );
  });
});

describe('BiosNeededModal: Check again', () => {
  const missing = () => new Error('typhon:emulators.bios_missing: none');

  async function launch() {
    games.mockResolvedValue([{ id: 'g1', emulation: { platform: 'ps2' } }]);
    play.mockRejectedValueOnce(missing());
    render(BiosNeededModal, { target: app });
    const launched = launchGame('g1');
    const dialog = await screen.findByRole('dialog', { name: msg('emul.biosTitle') });
    await within(dialog).findByText('/bios/ps2');
    return { launched, dialog };
  }

  it('keeps the dialog, busy, with the focus on the button, and tries the launch once per press; a BIOS still missing is said in place', async (context) => {
    const checked = held<void>();
    const { launched, dialog } = await launch();
    const shown: Element[] = [];
    const previous = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function () { shown.push(this); };
    context.onTestFinished(() => {
      if (previous) Element.prototype.scrollIntoView = previous;
      else delete (Element.prototype as Partial<Element>).scrollIntoView;
    });
    play.mockReturnValueOnce(checked.promise);
    const keys = user();
    const retry = button(dialog, 'emul.biosRetry');
    retry.focus();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');

    expect(screen.getByRole('dialog', { name: msg('emul.biosTitle') })).toBe(dialog);
    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(retry);
    expect(play).toHaveBeenCalledTimes(2);

    checked.reject(missing());

    expect((await within(dialog).findByRole('alert')).textContent?.trim()).toBe(msg('emul.biosStillMissing'));
    expect(screen.getByRole('dialog', { name: msg('emul.biosTitle') })).toBe(dialog);
    expect(shown.some((element) => element.contains(within(dialog).getByRole('alert')))).toBe(true);
    expect(retry.getAttribute('aria-busy')).toBeNull();
    expect(document.activeElement).toBe(retry);
    expect(play).toHaveBeenCalledTimes(2);

    await keys.click(button(dialog, 'common.cancel'));
    await expect(launched).resolves.toBe(false);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(play).toHaveBeenCalledTimes(2);
  });

  // The launch goes on past the BIOS check and has no cancel: the player can always leave the dialog.
  describe('closed while the check runs', () => {
    type Close = (dialog: HTMLElement, keys: ReturnType<typeof user>) => Promise<void>;
    const ways: [string, Close][] = [
      ['Cancel', async (dialog, keys) => keys.click(button(dialog, 'common.cancel'))],
      ['Escape', async (_dialog, keys) => keys.keyboard('{Escape}')],
      ['the close button', async (dialog, keys) => keys.click(button(dialog, 'common.close'))],
      ['the scrim', async (dialog, keys) => keys.click(dialog.parentElement as HTMLElement)],
    ];

    async function closedWhileChecking(close: Close) {
      const checked = held<void>();
      const { launched, dialog } = await launch();
      play.mockReturnValueOnce(checked.promise);
      const keys = user();
      await keys.click(button(dialog, 'emul.biosRetry'));
      expect(button(dialog, 'emul.biosRetry').getAttribute('aria-busy')).toBe('true');

      await close(dialog, keys);

      await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
      expect(play).toHaveBeenCalledTimes(2);
      return { checked, launched, keys };
    }

    it.each(ways)('by %s: the launch goes on, and "still missing" asks again in a new prompt', async (_way, close) => {
      const { checked, launched, keys } = await closedWhileChecking(close);

      checked.reject(missing());

      const again = await screen.findByRole('dialog', { name: msg('emul.biosTitle') });
      expect((await within(again).findByRole('alert')).textContent?.trim()).toBe(msg('emul.biosStillMissing'));
      expect(play).toHaveBeenCalledTimes(2);
      await keys.click(button(again, 'common.cancel'));
      await expect(launched).resolves.toBe(false);
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(play).toHaveBeenCalledTimes(2);
    });

    it('by Cancel: a launch that then starts opens nothing', async () => {
      const { checked, launched } = await closedWhileChecking(ways[0][1]);

      checked.resolve();

      await expect(launched).resolves.toBe(true);
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(play).toHaveBeenCalledTimes(2);
    });
  });

  it('closes the dialog once the launch starts', async () => {
    const { launched, dialog } = await launch();
    play.mockResolvedValueOnce(undefined);

    await user().click(button(dialog, 'emul.biosRetry'));

    await expect(launched).resolves.toBe(true);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(play).toHaveBeenCalledTimes(2);
  });

  it('closes the dialog before another failure of the check is shown', async () => {
    const failure = new Error('typhon:library.launch_failed: x');
    const { launched, dialog } = await launch();
    play.mockRejectedValueOnce(failure);
    const outcome = launched.then(
      () => 'started',
      (err: unknown) => err,
    );

    await user().click(button(dialog, 'emul.biosRetry'));

    await expect(outcome).resolves.toBe(failure);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
