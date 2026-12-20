import { render, screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t, type MessageKey } from '../../i18n';
import { proposeLibraryPath, selectFolder } from '../../services/settings';
import { createLibrary } from '../../stores/settings';
import { user } from '../../testing/dom';
import type { RequestText } from '../contracts';
import LibrarySetup from './LibrarySetup.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../testing/gameDialogsTesting')).goRuntime());
vi.mock('../../services/backend', () => ({ inWails: true }));
vi.mock('../../services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../services/settings')>()),
  selectFolder: vi.fn(),
  proposeLibraryPath: vi.fn(),
}));
vi.mock('../../stores/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../stores/settings')>()),
  createLibrary: vi.fn(),
}));

const words = (key: MessageKey) => get(t)(key);

afterEach(() => {
  for (const mock of [selectFolder, proposeLibraryPath, createLibrary]) vi.mocked(mock).mockReset();
  document.body.replaceChildren();
});

function open(typed: string | null = null) {
  const requestText = vi.fn<RequestText>().mockResolvedValue(typed);
  render(LibrarySetup, { props: { focusPrefix: 'game:dialog:', requestText, next: () => null } });
  return {
    keys: user(),
    requestText,
    type: () => screen.getByRole('button', { name: words('modals.librarySetupTypePath') }),
    browse: () => screen.getByRole('button', { name: words('modals.librarySetupBrowse') }),
    create: () => screen.queryByRole('button', { name: words('modals.librarySetupCreate') }),
  };
}

describe('the library setup in Big Picture', () => {
  it('offers nothing to create before a folder is chosen', () => {
    const { create } = open();
    expect(create()).toBeNull();
    expect(screen.getByText(words('modals.librarySetupFolderPlaceholder'))).toBeTruthy();
    expect(createLibrary).not.toHaveBeenCalled();
  });

  it('shows the folder a typed path would give, and creates it only when asked', async () => {
    vi.mocked(proposeLibraryPath).mockResolvedValue('D:\\Games\\Typhon Library');
    vi.mocked(createLibrary).mockResolvedValue(undefined as never);
    const { keys, type, create } = open(' D:\\Games ');
    await keys.click(type());
    expect(proposeLibraryPath).toHaveBeenCalledWith('D:\\Games');
    expect(await screen.findByText('D:\\Games\\Typhon Library')).toBeTruthy();
    expect(createLibrary).not.toHaveBeenCalled();
    await keys.click(create()!);
    expect(createLibrary).toHaveBeenCalledExactlyOnceWith('D:\\Games');
  });

  it('shows the folder a picked one would give', async () => {
    vi.mocked(selectFolder).mockResolvedValue('E:\\Stuff');
    vi.mocked(proposeLibraryPath).mockResolvedValue('E:\\Stuff\\Typhon Library');
    const { keys, browse, create } = open();
    await keys.click(browse());
    expect(await screen.findByText('E:\\Stuff\\Typhon Library')).toBeTruthy();
    expect(create()).not.toBeNull();
    expect(createLibrary).not.toHaveBeenCalled();
  });

  it('says a folder is unsuitable and offers nothing to create', async () => {
    vi.mocked(proposeLibraryPath).mockRejectedValue(new Error('boom'));
    const { keys, type, create } = open('games');
    await keys.click(type());
    expect((await screen.findByRole('alert')).textContent).toBe(words('modals.librarySetupFolderUnsuitable'));
    expect(create()).toBeNull();
    expect(screen.getByText(words('modals.librarySetupFolderPlaceholder'))).toBeTruthy();
  });

  it('keeps the last choice when the answer for an earlier one comes late', async () => {
    let early: (path: string) => void = () => {};
    vi.mocked(proposeLibraryPath)
      .mockImplementationOnce(() => new Promise<string>((resolve) => { early = resolve; }))
      .mockResolvedValueOnce('E:\\Stuff\\Typhon Library');
    vi.mocked(selectFolder).mockResolvedValue('E:\\Stuff');
    vi.mocked(createLibrary).mockResolvedValue(undefined as never);
    const { keys, type, browse, create } = open('D:\\Games');
    await keys.click(type());
    await keys.click(browse());
    expect(await screen.findByText('E:\\Stuff\\Typhon Library')).toBeTruthy();
    early('D:\\Games\\Typhon Library');
    await Promise.resolve();
    expect(screen.queryByText('D:\\Games\\Typhon Library')).toBeNull();
    await keys.click(create()!);
    expect(createLibrary).toHaveBeenCalledExactlyOnceWith('E:\\Stuff');
  });

  it('says why the library was not created and keeps the choice', async () => {
    vi.mocked(proposeLibraryPath).mockResolvedValue('D:\\Games\\Typhon Library');
    vi.mocked(createLibrary).mockRejectedValue(new Error('boom'));
    const { keys, type, create } = open('D:\\Games');
    await keys.click(type());
    await keys.click(create()!);
    expect((await screen.findByRole('alert')).textContent).toBe(words('modals.librarySetupCreateFailed'));
    expect(screen.getByText('D:\\Games\\Typhon Library')).toBeTruthy();
    expect(create()).not.toBeNull();
  });
});
