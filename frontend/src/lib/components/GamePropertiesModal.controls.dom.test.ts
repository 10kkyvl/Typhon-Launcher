import { render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { executableCandidates } from '../services/install';
import { getLaunchArgsLine, setExecutable, setLaunchArgsLine, type LibraryGame } from '../services/library';
import { disableWrapper, disableWrapperKeepChanged, inspectWrapper, type WrapperInfo } from '../services/wrappers';
import { closeGameProperties, openGameProperties } from '../stores/gameProperties';
import { libraryGames } from '../stores/library';
import { toasts } from '../stores/toasts';
import { get } from 'svelte/store';
import { user } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { sentToGo } from '../testing/gameDialogsTesting';
import { description, tabbable } from '../testing/hints';
import { fileWrites } from '../game/fileWrites.svelte';
import GamePropertiesModal from './GamePropertiesModal.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/install', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/install')>()),
  executableCandidates: vi.fn(),
}));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  getLaunchArgsLine: vi.fn(),
  setLaunchArgsLine: vi.fn(),
  setExecutable: vi.fn(),
  getProfiles: vi.fn(async () => []),
}));
vi.mock('../services/wrappers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/wrappers')>()),
  inspectWrapper: vi.fn(),
  disableWrapper: vi.fn(),
  disableWrapperKeepChanged: vi.fn(),
}));

function wrapper(patch: Partial<WrapperInfo> = {}): WrapperInfo {
  return { supported: true, arch: 'x86', imports: ['d3d9.dll'], suggested: 'dgvoodoo', active: null, problem: null, ...patch } as WrapperInfo;
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  libraryGames.set([{ id: 'g1', title: 'Hades', uninstalled: false, installDir: '/games/hades', executable: '/games/hades/Hades.exe' } as LibraryGame]);
  vi.mocked(executableCandidates).mockResolvedValue([
    { path: '/games/hades/Hades.exe', score: 1 },
    { path: '/games/hades/x64/Hades.exe', score: 0.5 },
  ]);
  vi.mocked(getLaunchArgsLine).mockResolvedValue('');
  vi.mocked(inspectWrapper).mockResolvedValue(wrapper());
});

afterEach(() => {
  const sent = sentToGo();
  // The file writes are the session's, shared by every mount: a test leaves none running.
  const left = ['g1', 'g2'].filter((id) => fileWrites.of(id) !== null);
  resetBindings();
  closeGameProperties();
  libraryGames.set([]);
  toasts.set([]);
  vi.mocked(executableCandidates).mockReset();
  vi.mocked(getLaunchArgsLine).mockReset();
  vi.mocked(setLaunchArgsLine).mockReset();
  vi.mocked(setExecutable).mockReset();
  vi.mocked(inspectWrapper).mockReset();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
  expect(left).toEqual([]);
});

async function openDialog() {
  render(GamePropertiesModal, { target: app });
  openGameProperties('g1');
  return screen.findByRole('dialog', { name: msg('modals.propertiesTitle', { title: 'Hades' }) });
}

describe('GamePropertiesModal: the found executables', () => {
  it('say which one is current by its whole path, and the pressed one keeps the focus while it is set', async () => {
    const saved = deferred<LibraryGame>();
    vi.mocked(setExecutable).mockReturnValueOnce(saved.promise);
    const dialog = await openDialog();
    const keys = user();
    const current = await within(dialog).findByRole('radio', { name: '/games/hades/Hades.exe' });
    const other = within(dialog).getByRole('radio', { name: '/games/hades/x64/Hades.exe' });
    expect(current.getAttribute('aria-checked')).toBe('true');
    expect(other.getAttribute('aria-checked')).toBe('false');
    other.focus();

    await keys.keyboard('{Enter}');

    expect(vi.mocked(setExecutable)).toHaveBeenCalledWith('g1', '/games/hades/x64/Hades.exe');
    expect(other).toHaveProperty('disabled', false);
    expect(other.getAttribute('aria-disabled')).toBe('true');
    expect(document.activeElement).toBe(other);
    saved.resolve({} as LibraryGame);
  });

  it('say a failed load in a danger notice', async () => {
    vi.mocked(executableCandidates).mockRejectedValue(new Error('disk'));
    const dialog = await openDialog();

    const text = await within(dialog).findByText(msg('modals.propertiesExeLoadFailed'));
    expect(text.closest('[data-tone="danger"]')).not.toBeNull();
    expect(text.closest('[role="alert"]')).not.toBeNull();
  });
});

describe('GamePropertiesModal: the launch arguments', () => {
  it('are a field named by their heading; a failed save is said at the field, the save button stays focused and busy while it runs', async () => {
    const saved = deferred<LibraryGame>();
    vi.mocked(setLaunchArgsLine).mockReturnValueOnce(saved.promise);
    const dialog = await openDialog();
    const keys = user();
    const field = await within(dialog).findByRole('textbox', { name: msg('modals.propertiesArgsTitle') });
    await vi.waitFor(() => expect(field).toHaveProperty('disabled', false));
    await keys.type(field, '-windowed');
    const save = within(dialog).getByRole('button', { name: msg('modals.propertiesArgsSave') });
    save.focus();

    await keys.keyboard('{Enter}');

    expect(save.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(save);

    saved.reject(new Error('disk'));
    const text = await within(dialog).findByRole('alert');
    expect(text.textContent?.trim()).toBe(msg('modals.propertiesArgsSaveFailed'));
    expect((field.getAttribute('aria-describedby') ?? '').split(' ')).toContain(text.id);
    expect(field.getAttribute('aria-invalid')).toBe('true');
    expect(get(toasts).map((item) => item.message)).not.toContain(msg('modals.propertiesArgsSaveFailed'));
  });
});

describe('GamePropertiesModal: the launch arguments failing to load', () => {
  it('say so in a danger notice that announces, since no toast says it', async () => {
    vi.mocked(getLaunchArgsLine).mockRejectedValue(new Error('disk'));
    const dialog = await openDialog();

    const text = await within(dialog).findByText(msg('modals.propertiesArgsLoadFailed'), { selector: '[data-tone] *' });
    expect(text.closest('[data-tone="danger"]')).not.toBeNull();
    expect(text.closest('[role="alert"]')).not.toBeNull();
    expect(get(toasts).map((item) => item.message)).not.toContain(msg('modals.propertiesArgsLoadFailed'));
  });
});

describe('GamePropertiesModal: saving the launch arguments', () => {
  it('with nothing to save, Save stays in the Tab order, says why and sends nothing', async () => {
    const dialog = await openDialog();
    const keys = user();
    const field = await within(dialog).findByRole('textbox', { name: msg('modals.propertiesArgsTitle') });
    await vi.waitFor(() => expect(field).toHaveProperty('disabled', false));
    const save = within(dialog).getByRole('button', { name: msg('modals.propertiesArgsSave') });

    expect(tabbable(save)).toBe(true);
    expect(save.getAttribute('aria-disabled')).toBe('true');
    expect(description(save)).toBe(msg('state.accountErrorNoChanges'));
    save.focus();
    await keys.keyboard('{Enter}');
    await keys.click(save);

    expect(vi.mocked(setLaunchArgsLine)).not.toHaveBeenCalled();
  });

  it('saved, Save has nothing left to save: it keeps the focus, held, and says why', async () => {
    const saved = deferred<LibraryGame>();
    vi.mocked(setLaunchArgsLine).mockReturnValueOnce(saved.promise);
    const dialog = await openDialog();
    const keys = user();
    const field = await within(dialog).findByRole('textbox', { name: msg('modals.propertiesArgsTitle') });
    await vi.waitFor(() => expect(field).toHaveProperty('disabled', false));
    await keys.type(field, '-windowed');
    const save = within(dialog).getByRole('button', { name: msg('modals.propertiesArgsSave') });
    expect(save.hasAttribute('aria-disabled')).toBe(false);
    save.focus();

    await keys.keyboard('{Enter}');
    saved.resolve({} as LibraryGame);

    await vi.waitFor(() => expect(save.getAttribute('aria-busy')).toBeNull());
    await vi.waitFor(() => expect(save.getAttribute('aria-disabled')).toBe('true'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    // Chromium drops the focus of a control that turns natively disabled; jsdom does not.
    expect(save).toHaveProperty('disabled', false);
    expect(document.activeElement).toBe(save);
    expect(description(save)).toBe(msg('state.accountErrorNoChanges'));
    expect(vi.mocked(setLaunchArgsLine)).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['saved', (saved: ReturnType<typeof deferred<LibraryGame>>) => saved.resolve({} as LibraryGame)],
    ['refused', (saved: ReturnType<typeof deferred<LibraryGame>>) => saved.reject(new Error('disk'))],
  ] as const)('leaves the focus alone when the pressed Save did not hold it (%s)', async (_how, answer) => {
    const saved = deferred<LibraryGame>();
    vi.mocked(setLaunchArgsLine).mockReturnValueOnce(saved.promise);
    const dialog = await openDialog();
    const keys = user();
    const field = await within(dialog).findByRole('textbox', { name: msg('modals.propertiesArgsTitle') });
    await vi.waitFor(() => expect(field).toHaveProperty('disabled', false));
    await keys.type(field, '-windowed');
    const save = within(dialog).getByRole('button', { name: msg('modals.propertiesArgsSave') });
    field.blur();
    expect(document.activeElement).toBe(document.body);

    save.click();
    await vi.waitFor(() => expect(save.getAttribute('aria-busy')).toBe('true'));
    answer(saved);

    await vi.waitFor(() => expect(save.getAttribute('aria-busy')).toBeNull());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.activeElement).toBe(document.body);
  });
});

describe('GamePropertiesModal: compatibility mode', () => {
  it('says it is reading the game with a labelled spinner', async () => {
    const read = deferred<WrapperInfo>();
    vi.mocked(inspectWrapper).mockReturnValueOnce(read.promise);
    const dialog = await openDialog();

    const statuses = within(dialog).getAllByRole('status').map((status) => status.textContent?.trim());
    expect(statuses).toContain(msg('modals.compatLoading'));
    read.resolve(wrapper());
  });

  it('offers to force it with a disclosure that says whether the choice of wrapper is shown', async () => {
    vi.mocked(inspectWrapper).mockResolvedValue(wrapper({ suggested: '' }));
    const dialog = await openDialog();
    const keys = user();
    const force = await within(dialog).findByRole('button', { name: msg('modals.compatForce') });
    expect(force.getAttribute('aria-expanded')).toBe('false');
    const controls = force.getAttribute('aria-controls') ?? '';
    expect(document.getElementById(controls)).not.toBeNull();

    await keys.click(force);

    expect(force.getAttribute('aria-expanded')).toBe('true');
    const shown = document.getElementById(controls) as HTMLElement;
    expect(within(shown).getByRole('combobox', { name: msg('modals.compatWrapper') })).toBeTruthy();
  });

  it('states a problem in a titled danger notice that holds its actions', async () => {
    vi.mocked(inspectWrapper).mockResolvedValue(
      wrapper({ active: { wrapper: 'dgvoodoo', version: '2.8', preset: 'default', files: ['d3d9.dll'] }, problem: { code: 'wrappers.tampered', file: 'd3d9.dll' } } as Partial<WrapperInfo>),
    );
    const dialog = await openDialog();

    const title = await within(dialog).findByText(msg('modals.compatProblemTitle'));
    const notice = title.closest('[data-tone="danger"]') as HTMLElement;
    expect(notice).not.toBeNull();
    expect(within(notice).getByRole('button', { name: msg('modals.compatRevert') })).toBeTruthy();
    expect(within(notice).getByRole('button', { name: msg('modals.compatKeepChanged') })).toBeTruthy();
  });

  const tampered = () =>
    wrapper({ active: { wrapper: 'dgvoodoo', version: '2.8', preset: 'default', files: ['d3d9.dll'] }, problem: { code: 'wrappers.tampered', file: 'd3d9.dll' } } as Partial<WrapperInfo>);

  it.each([
    ['compatRevert', () => vi.mocked(disableWrapper)],
    ['compatKeepChanged', () => vi.mocked(disableWrapperKeepChanged)],
  ] as const)('moves the focus from %s, gone with the problem it solved, to the compatibility switch', async (label, call) => {
    vi.mocked(inspectWrapper).mockResolvedValueOnce(tampered()).mockResolvedValue(wrapper());
    call().mockResolvedValueOnce(undefined);
    const dialog = await openDialog();
    const keys = user();
    const button = await within(dialog).findByRole('button', { name: msg(`modals.${label}`) });
    button.focus();

    await keys.keyboard('{Enter}');

    await vi.waitFor(() => expect(button.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement).toBe(within(dialog).getByRole('switch', { name: msg('modals.compatToggle') }));
  });

  it('leaves the focus alone when the pressed Revert did not hold it', async () => {
    vi.mocked(inspectWrapper).mockResolvedValueOnce(tampered()).mockResolvedValue(wrapper());
    vi.mocked(disableWrapper).mockResolvedValueOnce(undefined);
    const dialog = await openDialog();
    const button = await within(dialog).findByRole('button', { name: msg('modals.compatRevert') });
    (document.activeElement as HTMLElement | null)?.blur();
    expect(document.activeElement).toBe(document.body);

    button.click();

    await vi.waitFor(() => expect(button.isConnected).toBe(false));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.activeElement).toBe(document.body);
  });
});
