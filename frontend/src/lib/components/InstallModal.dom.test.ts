import { render, screen, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest';
import { locale, msg } from '../i18n';
import { installErrorText } from '../install/installErrors';
import { confirmExecutable, deleteDownloadData, inspectDownload, planSpace, startInstall, type Installation, type PlanInfo } from '../services/install';
import { addGame, selectExecutable, type LibraryGame } from '../services/library';
import type { Download } from '../services/downloads';
import { selectFolder, type Settings } from '../services/settings';
import { downloads } from '../stores/downloads';
import { installations, installStatusLabels } from '../stores/install';
import { settings } from '../stores/settings';
import { toasts } from '../stores/toasts';
import { user } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { held, sentToGo } from '../testing/gameDialogsTesting';
import InstallModal from './InstallModal.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/install', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/install')>()),
  inspectDownload: vi.fn(),
  planSpace: vi.fn(),
  confirmExecutable: vi.fn(),
  startInstall: vi.fn(),
  deleteDownloadData: vi.fn(),
}));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  selectExecutable: vi.fn(),
  addGame: vi.fn(),
}));
vi.mock('../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/settings')>()),
  selectFolder: vi.fn(),
}));

const coded = (code: string) => new Error(`typhon:${code}`);
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const describedBy = (el: Element) =>
  (el.getAttribute('aria-describedby') ?? '')
    .split(' ')
    .filter(Boolean)
    .map((id) => document.getElementById(id)?.textContent?.trim());

function installation(patch: Partial<Installation> = {}): Installation {
  return {
    id: 'i1',
    downloadId: 'd1',
    gameId: '',
    name: 'Hades',
    type: 'exe_installer',
    status: 'waiting_for_user',
    mode: '',
    sourcePath: '',
    contentRoot: '',
    destination: 'C:/Games/Hades',
    installerPath: '',
    workingDir: '',
    archivePath: '',
    progress: 0,
    currentFile: '',
    bytesDone: 0,
    bytesTotal: 0,
    executable: '',
    candidates: [
      { path: 'C:/Games/Hades/Hades.exe', score: 1 },
      { path: 'C:/Games/Hades/x64/Hades.exe', score: 0.5 },
      { path: 'C:/Games/Hades/Config.exe', score: 0.1 },
    ],
    detectedVersion: '',
    versionSource: '',
    startedAt: '',
    completedAt: null,
    error: '',
    engine: '',
    silent: false,
    ...patch,
  };
}

const LONG_SOURCE = 'D:/Downloads/Hades Deluxe Edition with every update and the soundtrack/hades-setup.zip';

function planFor(id: string, name: string): PlanInfo {
  return {
    plan: { type: 'archive_zip', sourcePath: id === 'd1' ? LONG_SOURCE : `D:/dl/${name}.zip`, destination: `C:/Games/${name}`, installerPath: '', candidates: null } as unknown as PlanInfo['plan'],
    downloadId: id,
    name,
    requiredBytes: 10,
    freeBytes: 100,
    seeding: false,
    mode: 'copy',
    sameVolume: false,
    roots: null,
  };
}

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  vi.mocked(inspectDownload).mockImplementation(async (id: string) => planFor(id, id === 'd1' ? 'Hades' : 'Celeste'));
  vi.mocked(planSpace).mockImplementation(async () => ({ requiredBytes: 10, freeBytes: 100, sameVolume: false, mode: 'copy', enough: true, destinationBusy: false, suggested: '', reusable: false }));
});

afterEach(() => {
  const sent = sentToGo();
  resetBindings();
  installations.set([]);
  toasts.set([]);
  vi.clearAllMocks();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
});

function openDialog(downloadId = 'd1') {
  const view = render(InstallModal, { target: app, props: { open: true, downloadId } });
  return { view, dialog: screen.getByRole('dialog', { name: msg('modals.installTitle') }) };
}

async function openPlan() {
  const opened = openDialog();
  const install = await within(opened.dialog).findByRole('button', { name: msg('modals.installExtractAndInstall') });
  await vi.waitFor(() => expect(install.getAttribute('aria-disabled')).toBeNull());
  return { ...opened, install };
}

describe("InstallModal: choosing the game's executable", () => {
  it('is a radio group with one Tab stop whose arrows move the choice; "confirm" stays focused and busy while it is sent', async () => {
    installations.set([installation()]);
    const sent = held<void>();
    vi.mocked(confirmExecutable).mockReturnValueOnce(sent.promise);
    const { dialog } = openDialog();
    const keys = user();
    const group = within(dialog).getByRole('radiogroup', { name: msg('modals.installExecutablesAriaLabel') });
    const radios = within(group).getAllByRole('radio');
    await vi.waitFor(() => expect(radios[0].getAttribute('aria-checked')).toBe('true'));
    expect(radios.map((radio) => radio.tabIndex)).toEqual([0, -1, -1]);

    radios[0].focus();
    await keys.keyboard('{ArrowDown}');

    expect(radios[1].getAttribute('aria-checked')).toBe('true');
    expect(document.activeElement).toBe(radios[1]);
    expect(radios.map((radio) => radio.tabIndex)).toEqual([-1, 0, -1]);

    const confirm = within(dialog).getByRole('button', { name: msg('modals.installConfirm') });
    confirm.focus();
    await keys.keyboard('{Enter}');

    expect(vi.mocked(confirmExecutable).mock.calls).toEqual([['i1', 'C:/Games/Hades/x64/Hades.exe']]);
    expect(confirm.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(confirm);
    sent.resolve();
  });

  it('reads each candidate with its whole path, with no native title', async () => {
    installations.set([installation()]);
    const { dialog } = openDialog();
    const radios = within(dialog).getAllByRole('radio');
    expect(describedBy(radios[1])).toEqual(['C:/Games/Hades/x64/Hades.exe']);
    expect(dialog.querySelector('[title]')).toBeNull();
  });

  it('holds the list, Close and the cancel with a reason while the choice is sent', async () => {
    installations.set([installation()]);
    const sent = held<void>();
    vi.mocked(confirmExecutable).mockReturnValueOnce(sent.promise);
    const { dialog } = openDialog();
    const keys = user();
    await keys.click(within(dialog).getByRole('button', { name: msg('modals.installConfirm') }));

    expect(within(dialog).getByRole('radiogroup').getAttribute('aria-disabled')).toBe('true');
    for (const name of [msg('common.close'), msg('modals.installCancelInstall')]) {
      const button = within(dialog).getAllByRole('button', { name }).at(-1) as HTMLElement;
      expect(button.getAttribute('aria-disabled')).toBe('true');
      expect(button).toHaveProperty('disabled', false);
      expect(describedBy(button)).toContain(msg('modals.actionRunning'));
    }
    sent.resolve();
  });

  it('says a refused choice in the dialog by its code, not in a toast', async () => {
    installations.set([installation()]);
    vi.mocked(confirmExecutable).mockRejectedValueOnce(coded('install.not_found'));
    const { dialog } = openDialog();
    const confirm = within(dialog).getByRole('button', { name: msg('modals.installConfirm') });
    confirm.focus();
    await user().keyboard('{Enter}');

    const alert = await within(dialog).findByRole('alert');
    expect(alert.textContent?.trim()).toBe(msg('errInstall.installNotFound'));
    await vi.waitFor(() => expect(document.activeElement).toBe(alert.closest('[data-tone="danger"]')));
    expect(get(toasts)).toEqual([]);
  });
});

describe('InstallModal: the plan', () => {
  it('shows the source whole', async () => {
    const { dialog } = await openPlan();
    expect(within(dialog).getByText(LONG_SOURCE)).toBeTruthy();
  });

  it('says a failed space check by the destination field, which is named by its label and marked wrong', async () => {
    vi.mocked(planSpace).mockRejectedValue(new Error('typhon:install.destination_invalid: bad'));
    const { dialog } = openDialog();

    const field = await within(dialog).findByRole('textbox', { name: msg('modals.installDestinationFolder') });
    const alert = await within(dialog).findByRole('alert');
    expect(field.getAttribute('aria-invalid')).toBe('true');
    expect((field.getAttribute('aria-describedby') ?? '').split(' ')).toContain(alert.id);
  });

  it('sends one Start with the plan for any number of presses', async () => {
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { install } = await openPlan();
    install.focus();
    const keys = user();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');
    await keys.click(install);

    expect(vi.mocked(startInstall).mock.calls).toEqual([['d1', { destination: 'C:/Games/Hades', mode: '', type: 'archive_zip', installerPath: '' }]]);
    started.resolve(installation({ type: 'archive_zip', status: 'installing', candidates: null }));
  });

  it('holds Cancel and the destination with a reason while the install starts', async () => {
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, install } = await openPlan();
    await user().click(install);

    const cancel = within(dialog).getByRole('button', { name: msg('common.cancel') });
    expect(cancel.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(cancel)).toContain(msg('modals.actionRunning'));
    const browse = within(dialog).getByRole('button', { name: msg('modals.installBrowse') });
    expect(browse.getAttribute('aria-disabled')).toBe('true');
    started.reject(new Error('stop'));
    await vi.waitFor(() => expect(cancel.getAttribute('aria-disabled')).toBeNull());
  });

  it('says a refused start in the dialog by its code, and focus goes there', async () => {
    vi.mocked(startInstall).mockRejectedValueOnce(coded('install.not_enough_space'));
    const { dialog, install } = await openPlan();
    install.focus();
    await user().keyboard('{Enter}');

    const alerts = await within(dialog).findAllByRole('alert');
    const alert = alerts.find((a) => a.textContent?.trim() === msg('errInstall.installNotEnoughSpace'));
    expect(alert).toBeTruthy();
    await vi.waitFor(() => expect(document.activeElement).toBe(alert?.closest('[data-tone="danger"]')));
    expect(get(toasts)).toEqual([]);
  });

  it('says a package it could not read in the dialog, with a Retry, and stays open', async () => {
    vi.mocked(inspectDownload).mockRejectedValueOnce(coded('install.unrecognized_source'));
    const { dialog } = openDialog();

    const alert = await within(dialog).findByRole('alert');
    expect(alert.textContent).toContain(msg('errInstall.installUnrecognizedSource'));
    expect(get(toasts)).toEqual([]);

    await user().click(within(dialog).getByRole('button', { name: msg('common.retry') }));

    await within(dialog).findByRole('button', { name: msg('modals.installExtractAndInstall') });
    expect(vi.mocked(inspectDownload).mock.calls).toEqual([['d1'], ['d1']]);
  });
});

describe('InstallModal: an install under way', () => {
  it('with no known total, the bar draws an unknown amount and says the stage it waits on', async () => {
    vi.mocked(startInstall).mockResolvedValueOnce(installation({ type: 'archive_zip', status: 'installing', candidates: null, bytesTotal: 0 }));
    const { dialog, install } = await openPlan();
    await user().click(install);

    const bar = await within(dialog).findByRole('progressbar');
    expect(bar.hasAttribute('aria-valuenow')).toBe(false);
    expect(bar.getAttribute('aria-valuetext')).toBe(installStatusLabels('installing'));
  });
});

describe('InstallModal: an answer after the dialog moved on', () => {
  it('never shows an install started for one download as the next one’s, and names the one it started', async () => {
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, view, install } = await openPlan();
    await user().click(install);
    await view.rerender({ downloadId: 'd2' });
    await within(dialog).findByText('Celeste');

    started.resolve(installation({ type: 'archive_zip', status: 'installing', candidates: null }));
    await settle();

    expect(within(dialog).queryByRole('progressbar')).toBeNull();
    expect(within(dialog).getByText('Celeste')).toBeTruthy();
    expect(get(toasts).map((t) => t.message)).toEqual([msg('modals.installStartedFor', { title: 'Hades' })]);
  });

  it('says a start refused after the dialog moved on once, naming the package, with the reason by code', async () => {
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, view, install } = await openPlan();
    await user().click(install);
    await view.rerender({ downloadId: 'd2' });
    await within(dialog).findByText('Celeste');

    started.reject(coded('install.game_busy'));
    await settle();

    expect(within(dialog).queryByRole('alert')).toBeNull();
    expect(get(toasts).map((t) => [t.message, t.kind])).toEqual([
      [msg('modals.installRefusedFor', { title: 'Hades', reason: msg('errInstall.installGameBusy') }), 'danger'],
    ]);
  });

  it('a destroyed dialog paints nothing and says a late start once', async () => {
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { view, install } = await openPlan();
    await user().click(install);
    view.unmount();

    started.resolve(installation({ type: 'archive_zip', status: 'installing', candidates: null }));
    await settle();

    expect(get(toasts).map((t) => t.message)).toEqual([msg('modals.installStartedFor', { title: 'Hades' })]);
    expect(get(installations).map((i) => i.id)).toEqual(['i1']);
  });
});

describe('InstallModal: done', () => {
  it('opens on Done, never on deleting the downloaded files', async () => {
    settings.set({ installCleanupPolicy: 'ask' } as Settings);
    installations.set([installation({ status: 'completed', type: 'archive_zip', candidates: null })]);
    const { dialog } = openDialog();
    const done = within(dialog).getByRole('button', { name: msg('common.done') });
    expect(within(dialog).getByRole('button', { name: msg('modals.installDeleteDownloadedFiles') })).toBeTruthy();
    await vi.waitFor(() => expect(document.activeElement).toBe(done));
    settings.set(null);
  });

  it('keeps the downloaded files on "Keep": the choice goes and nothing is sent', async () => {
    settings.set({ installCleanupPolicy: 'ask' } as Settings);
    onTestFinished(() => settings.set(null));
    installations.set([installation({ status: 'completed', type: 'archive_zip', candidates: null })]);
    const { dialog } = openDialog();

    await user().click(within(dialog).getByRole('button', { name: msg('modals.installKeep') }));

    expect(within(dialog).queryByRole('button', { name: msg('modals.installDeleteDownloadedFiles') })).toBeNull();
    expect(within(dialog).queryByRole('button', { name: msg('modals.installKeep') })).toBeNull();
    expect(deleteDownloadData).not.toHaveBeenCalled();
  });

  // The dialog stays mounted between openings: what the stores say later is what it shows.
  it('asks about the downloaded files once the setting to ask arrives after the dialog was made', async () => {
    onTestFinished(() => settings.set(null));
    installations.set([installation({ status: 'completed', type: 'archive_zip', candidates: null })]);
    const { dialog } = openDialog();
    expect(within(dialog).getByRole('button', { name: msg('common.done') })).toBeTruthy();
    expect(within(dialog).queryByRole('button', { name: msg('modals.installDeleteDownloadedFiles') })).toBeNull();

    settings.set({ installCleanupPolicy: 'ask' } as Settings);

    expect(await within(dialog).findByRole('button', { name: msg('modals.installDeleteDownloadedFiles') })).toBeTruthy();
  });

  it('warns that deleting stops seeding once the download starts seeding after the dialog was made', async () => {
    settings.set({ installCleanupPolicy: 'ask' } as Settings);
    onTestFinished(() => {
      settings.set(null);
      downloads.set([]);
    });
    downloads.set([{ id: 'd1', status: 'completed', seeding: false } as Download]);
    installations.set([installation({ status: 'completed', type: 'archive_zip', candidates: null })]);
    const { dialog } = openDialog();
    expect(within(dialog).getByRole('button', { name: msg('modals.installDeleteDownloadedFiles') })).toBeTruthy();
    expect(within(dialog).queryByText(msg('modals.installSeedingDeleteWarning'))).toBeNull();

    downloads.set([{ id: 'd1', status: 'completed', seeding: true } as Download]);

    expect(await within(dialog).findByText(msg('modals.installSeedingDeleteWarning'))).toBeTruthy();
  });
});

describe('InstallModal: messages', () => {
  it('says why an install stopped in a danger notice', () => {
    installations.set([installation({ status: 'failed', error: 'typhon:install.disk_full: full' })]);
    const { dialog } = openDialog();

    const text = within(dialog).getByText(installErrorText('typhon:install.disk_full: full'));
    expect(text.closest('[data-tone="danger"]')).not.toBeNull();
  });

  it.each(['ru', 'en'] as const)('says an install that left a warning in its own words, never Go’s (%s)', (language) => {
    const goText = 'игра установлена, но запись загрузки не удалена: remove D:\\dl\\Hades: access is denied';
    const before = get(locale);
    onTestFinished(() => locale.set(before));
    locale.set(language);
    installations.set([installation({ status: 'completed', type: 'portable', candidates: null, warning: goText })]);
    const { dialog } = openDialog();

    const notice = within(dialog).getByText(msg('modals.installWarningDownloadLeft')).closest('[data-tone="warning"]');
    expect(notice).not.toBeNull();
    expect(dialog.textContent).not.toContain('запись загрузки');
    expect(dialog.textContent).not.toContain('access is denied');
  });
});

describe('InstallModal: what a running Start sent is what the plan shows', () => {
  const portable = (id: string): PlanInfo => ({
    ...planFor(id, 'Hades'),
    plan: { type: 'portable', sourcePath: 'D:/dl/Hades', destination: 'C:/Games/Hades', installerPath: '', candidates: null } as unknown as PlanInfo['plan'],
    mode: 'move',
  });
  const twoRoots = (id: string): PlanInfo => ({ ...planFor(id, 'Hades'), roots: ['C:/Games', 'D:/Games'] });
  const sent = () => vi.mocked(startInstall).mock.calls.map(([, request]) => request);
  const destinationField = (dialog: HTMLElement) =>
    within(dialog).getByRole('textbox', { name: msg('modals.installDestinationFolder') }) as HTMLInputElement;

  it('holds move / copy while the install of a portable package starts, and shows the mode it sent', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => portable(id));
    vi.mocked(planSpace).mockImplementation(async () => ({ requiredBytes: 10, freeBytes: 100, sameVolume: false, mode: 'move', enough: true, destinationBusy: false, suggested: '', reusable: false }));
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog } = openDialog();
    const install = await within(dialog).findByRole('button', { name: msg('modals.installMoveAndInstall') });
    await vi.waitFor(() => expect(install.getAttribute('aria-disabled')).toBeNull());
    await user().click(install);

    const copy = within(dialog).getByRole('radio', { name: msg('modals.installModeCopy') });
    await user().click(copy);

    expect(sent().map((request) => request.mode)).toEqual(['move']);
    expect(within(dialog).getByRole('radio', { checked: true }).textContent?.trim()).toBe(msg('modals.installModeMove'));
    expect(copy.getAttribute('aria-disabled')).toBe('true');
    started.reject(new Error('stop'));
    await settle();
  });

  it('holds the library folder while the install starts, and shows the destination it sent', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => twoRoots(id));
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, install } = await openPlan();
    await user().click(install);

    const root = within(dialog).getByRole('combobox', { name: msg('modals.installRootLabel') });
    await user().click(root);

    expect(within(document.body).queryByRole('listbox')).toBeNull();
    expect(root.getAttribute('aria-disabled')).toBe('true');
    expect(sent().map((request) => request.destination)).toEqual([destinationField(dialog).value]);
    started.reject(new Error('stop'));
    await settle();
  });

  // WebKit does not focus a clicked button: a pointer press on Install leaves focus where the player
  // set the plan last, which Chromium would drop to the page if that control turned natively disabled.
  it('the chosen mode the player is on keeps the focus as the install starts, held with the reason', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => portable(id));
    vi.mocked(planSpace).mockImplementation(async () => ({ requiredBytes: 10, freeBytes: 100, sameVolume: false, mode: 'move', enough: true, destinationBusy: false, suggested: '', reusable: false }));
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog } = openDialog();
    const install = await within(dialog).findByRole('button', { name: msg('modals.installMoveAndInstall') });
    await vi.waitFor(() => expect(install.getAttribute('aria-disabled')).toBeNull());
    const move = within(dialog).getByRole('radio', { name: msg('modals.installModeMove') });
    move.focus();

    install.click();
    await vi.waitFor(() => expect(sent()).toHaveLength(1));

    const group = within(dialog).getByRole('radiogroup', { name: msg('modals.installModeLabel') });
    expect(document.activeElement).toBe(move);
    expect(move).toHaveProperty('disabled', false);
    expect(move.tabIndex).toBe(0);
    expect(group.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(group)).toEqual([msg('modals.actionRunning')]);
    await user().keyboard('{ArrowRight}');
    expect(document.activeElement).toBe(move);
    expect(move.getAttribute('aria-checked')).toBe('true');
    started.reject(new Error('stop'));
    await settle();
  });

  it('the library folder field the player is on keeps the focus as the install starts, held with the reason', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => twoRoots(id));
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, install } = await openPlan();
    const root = within(dialog).getByRole('combobox', { name: msg('modals.installRootLabel') });
    root.focus();

    install.click();
    await vi.waitFor(() => expect(sent()).toHaveLength(1));

    expect(document.activeElement).toBe(root);
    expect(root).toHaveProperty('disabled', false);
    expect(root.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(root)).toEqual([msg('modals.actionRunning')]);
    await user().keyboard('{ArrowDown}');
    expect(within(document.body).queryByRole('listbox')).toBeNull();
    started.reject(new Error('stop'));
    await settle();
  });

  it('a folder picked in Browse that answers while the install starts changes nothing it shows', async () => {
    const picked = held<string>();
    vi.mocked(selectFolder).mockReturnValueOnce(picked.promise);
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, install } = await openPlan();
    await user().click(within(dialog).getByRole('button', { name: msg('modals.installBrowse') }));
    await user().click(install);

    picked.resolve('E:/Elsewhere');
    await settle();

    expect(sent().map((request) => request.destination)).toEqual(['C:/Games/Hades']);
    expect(destinationField(dialog).value).toBe('C:/Games/Hades');
    started.reject(new Error('stop'));
    await settle();
  });

  it('holds "Use suggested" with a reason while the install starts, and a press changes nothing it shows', async () => {
    vi.mocked(planSpace).mockImplementation(async () => ({ requiredBytes: 10, freeBytes: 100, sameVolume: false, mode: 'copy', enough: true, destinationBusy: true, suggested: 'C:/Games/Hades (2)', reusable: false }));
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, install } = await openPlan();
    const suggested = await within(dialog).findByRole('button', { name: msg('modals.installUseSuggested') });
    expect(suggested.getAttribute('aria-disabled')).toBeNull();
    await user().click(install);
    const checks = vi.mocked(planSpace).mock.calls.length;

    expect(suggested.getAttribute('aria-disabled')).toBe('true');
    expect(describedBy(suggested)).toContain(msg('modals.actionRunning'));
    await user().click(suggested);
    await settle();

    expect(destinationField(dialog).value).toBe('C:/Games/Hades');
    expect(within(dialog).getByText(msg('modals.installDestinationBusy', { path: 'C:/Games/Hades (2)' }))).toBeTruthy();
    expect(vi.mocked(planSpace).mock.calls.length).toBe(checks);
    expect(sent().map((request) => request.destination)).toEqual(['C:/Games/Hades']);
    started.reject(new Error('stop'));
    await settle();
  });

  it('a space check that answers while the install starts does not move the destination it sent', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => twoRoots(id));
    const { dialog, install } = await openPlan();
    const checking = held<Awaited<ReturnType<typeof planSpace>>>();
    vi.mocked(planSpace).mockReturnValueOnce(checking.promise);
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    await user().click(within(dialog).getByRole('combobox', { name: msg('modals.installRootLabel') }));
    await user().click(within(document.body).getByRole('option', { name: 'D:/Games' }));
    const chosen = destinationField(dialog).value;
    await user().click(install);

    checking.resolve({ requiredBytes: 10, freeBytes: 100, sameVolume: false, mode: 'copy', enough: true, destinationBusy: true, suggested: 'D:/Games/Hades (2)', reusable: false });
    await settle();

    expect(sent().map((request) => request.destination)).toEqual([chosen]);
    expect(destinationField(dialog).value).toBe(chosen);
    started.reject(new Error('stop'));
    await settle();
  });
});

describe('InstallModal: late answers name what they are for', () => {
  it('a plan read for the earlier download, answered after the dialog turned to the next, paints nothing, and Install sends the next one', async () => {
    const first = held<PlanInfo>();
    vi.mocked(inspectDownload).mockReturnValueOnce(first.promise);
    const started = held<Installation>();
    vi.mocked(startInstall).mockReturnValueOnce(started.promise);
    const { dialog, view } = openDialog('d1');
    await view.rerender({ downloadId: 'd2' });
    const install = await within(dialog).findByRole('button', { name: msg('modals.installExtractAndInstall') });
    await within(dialog).findByText('Celeste');

    first.resolve(planFor('d1', 'Hades'));
    await settle();

    expect(within(dialog).queryByText('Hades')).toBeNull();
    expect(within(dialog).getByText('Celeste')).toBeTruthy();
    await vi.waitFor(() => expect(install.getAttribute('aria-disabled')).toBeNull());
    await user().click(install);
    expect(vi.mocked(startInstall).mock.calls.map(([id]) => id)).toEqual(['d2']);
    started.reject(new Error('stop'));
    await settle();
  });

  it('a game added by hand after the dialog moved on is named in its toast', async () => {
    vi.mocked(inspectDownload).mockImplementation(async (id: string) => ({
      ...planFor(id, id === 'd1' ? 'Hades' : 'Celeste'),
      plan: { type: 'unknown', sourcePath: 'D:/dl/x', destination: '', installerPath: '', candidates: null } as unknown as PlanInfo['plan'],
    }));
    vi.mocked(selectExecutable).mockResolvedValueOnce('D:/dl/Hades/Hades.exe');
    const adding = held<LibraryGame>();
    vi.mocked(addGame).mockReturnValueOnce(adding.promise);
    const { dialog, view } = openDialog('d1');
    await user().click(await within(dialog).findByRole('button', { name: msg('modals.installPickExecutableButton') }));
    await vi.waitFor(() => expect(vi.mocked(addGame).mock.calls).toEqual([['D:/dl/Hades/Hades.exe', 'Hades']]));
    view.unmount();

    adding.resolve({ id: 'g1', title: 'Hades' } as LibraryGame);
    await settle();

    expect(get(toasts).map((t) => [t.message, t.kind])).toEqual([[msg('modals.installGameAddedFor', { title: 'Hades' }), 'success']]);
  });

  it('downloaded files deleted after the dialog moved on are named in its toast', async () => {
    settings.set({ installCleanupPolicy: 'ask' } as Settings);
    onTestFinished(() => settings.set(null));
    installations.set([installation({ status: 'completed', type: 'archive_zip', candidates: null })]);
    const deleting = held<void>();
    vi.mocked(deleteDownloadData).mockReturnValueOnce(deleting.promise);
    const { dialog, view } = openDialog();
    await user().click(within(dialog).getByRole('button', { name: msg('modals.installDeleteDownloadedFiles') }));
    expect(vi.mocked(deleteDownloadData).mock.calls).toEqual([['d1']]);
    view.unmount();

    deleting.resolve();
    await settle();

    expect(get(toasts).map((t) => [t.message, t.kind])).toEqual([[msg('modals.installDownloadDataDeletedFor', { title: 'Hades' }), 'success']]);
  });
});

describe('InstallModal: while the download is being read', () => {
  it('gives the focus to Cancel, and the same button keeps it once the plan is drawn', async () => {
    let answer: (plan: PlanInfo) => void = () => {};
    vi.mocked(inspectDownload).mockImplementation(() => new Promise<PlanInfo>((resolve) => (answer = resolve)));
    const { dialog } = openDialog();
    await settle();

    const cancel = within(dialog).getByRole('button', { name: msg('common.cancel') });
    expect(document.activeElement).toBe(cancel);

    answer(planFor('d1', 'Hades'));
    await within(dialog).findByRole('button', { name: msg('modals.installExtractAndInstall') });
    expect(cancel.isConnected).toBe(true);
    expect(document.activeElement).toBe(cancel);
  });
});
