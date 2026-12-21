// First: services/library reaches this store back through stores/cloudsaves (see Library.state.dom.test.ts).
import { libraryGames } from '../stores/library';
import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { Download } from '../services/downloads';
import { inspectDownload, startInstall, type Installation, type PlanInfo } from '../services/install';
import { addGame, type LibraryGame } from '../services/library';
import { downloads } from '../stores/downloads';
import { installations } from '../stores/install';
import { user } from '../testing/dom';
import DownloadsPage from './components/DownloadsPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/install', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/install')>()),
  inspectDownload: vi.fn(),
  startInstall: vi.fn(),
}));
vi.mock('../services/library', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/library')>()),
  addGame: vi.fn(),
}));

function finished(): Download {
  return {
    id: 'a', name: 'Game a', type: 'torrent', source: '', infoHash: 'hash-a', destination: '/downloads/a',
    status: 'completed', progress: 1, downloaded: 1000, total: 1000, downloadSpeed: 0, uploadSpeed: 0, etaSeconds: -1,
    seeders: 0, peers: 0, files: [], seeding: false, stalled: false, stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z', completedAt: '2026-09-08T01:00:00Z', error: '', origin: {},
  };
}

const unknown: PlanInfo = {
  plan: {
    type: 'unknown', sourcePath: '/downloads/a', contentRoot: '/downloads/a', destination: '', installerPath: '', workingDir: '',
    archivePath: '', compressedSize: 0, estimatedSize: 0, requiresUserInteraction: false, canAutoInstall: false, candidates: [],
    engine: '', silent: false,
  },
  downloadId: 'a', name: 'Game a', requiredBytes: 0, freeBytes: 0, seeding: false, mode: '', sameVolume: true, roots: [],
};

function running(): Installation {
  return {
    id: 'i1', downloadId: 'a', gameId: '', name: 'Game a', type: 'exe_installer', status: 'installing', mode: '',
    sourcePath: '/downloads/a', contentRoot: '', destination: '', installerPath: '/downloads/a/setup.exe', workingDir: '', archivePath: '',
    progress: 0.1, currentFile: '', bytesDone: 0, bytesTotal: 0, executable: '', candidates: [], detectedVersion: '',
    versionSource: '', startedAt: '2026-09-08T01:00:01Z', completedAt: null, error: '', engine: '', silent: true,
  };
}

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]`);

beforeEach(() => {
  // jsdom has no layout, and the navigator takes an element without client rects for hidden.
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(function (this: Element) {
    return [{ left: 0, top: 0, right: 10, bottom: 10, width: 10, height: 10, x: 0, y: 0, toJSON: () => ({}) }] as unknown as DOMRectList;
  });
  downloads.set([finished()]);
  vi.mocked(inspectDownload).mockResolvedValue(unknown);
});

afterEach(() => {
  downloads.set([]);
  installations.set([]);
  libraryGames.set([]);
  vi.mocked(inspectDownload).mockReset();
  vi.mocked(startInstall).mockReset();
  vi.mocked(addGame).mockReset();
  vi.restoreAllMocks();
});

async function openPlan(requestText: () => Promise<string | null>) {
  const ongame = vi.fn();
  render(DownloadsPage, { props: { onback: vi.fn(), ongame, requestText } });
  const keys = user();
  await keys.click(await vi.waitFor(() => control('download:a:install')!));
  await vi.waitFor(() => expect(screen.getByRole('dialog').textContent).toContain(msg('bp.transfers.unknownType')));
  return { keys, ongame };
}

describe('Big Picture downloads: held install commands', () => {
  it.each([
    ['folder', 'install:start', 'modals.installChooseFolder'],
    ['space', 'install:start', 'bp.transfers.notEnoughSpace'],
    ['installer', 'install:cancel', 'bp.transfers.waitingExternal'],
    ['executable', 'executable:confirm', 'bp.transfers.chooseExecutable'],
  ] as const)('keeps a command reachable and explains a missing or busy %s', async (kind, target, reason) => {
    let action = 'download:a:install';
    if (kind === 'installer' || kind === 'executable') {
      action = kind === 'installer' ? 'download:a:install-progress' : 'download:a:continue-install';
      installations.set([{ ...running(), silent: false, status: kind === 'installer' ? 'installing' : 'waiting_for_user' }]);
    } else {
      vi.mocked(inspectDownload).mockResolvedValueOnce({
        ...unknown, requiredBytes: 100, freeBytes: kind === 'space' ? 50 : 200,
        plan: { ...unknown.plan, type: 'portable', destination: kind === 'folder' ? '' : '/library/a' },
      });
    }
    render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
    const keys = user();
    await keys.click(control(action)!);
    await vi.waitFor(() => expect(control(target)).not.toBeNull());
    const button = control(target)!;
    expect(button.disabled).toBe(false);
    expect(button.getAttribute('aria-disabled')).toBe('true');
    const reasonText = document.getElementById(button.getAttribute('aria-describedby')!);
    expect(reasonText?.hidden).toBe(false);
    expect(reasonText?.textContent).toBe(msg(reason));
    await keys.click(button);
    expect(document.activeElement).toBe(button);
    expect(startInstall).not.toHaveBeenCalled();
    expect(control('confirm:accept')).toBeNull();
  });
});

describe('Big Picture downloads: an install of a type Typhon does not know', () => {
  it('takes the installer path from the on-screen keyboard and starts that installer', async () => {
    const requestText = vi.fn(async () => '/downloads/a/setup.exe');
    vi.mocked(startInstall).mockResolvedValue(running());
    const { keys } = await openPlan(requestText);

    const enter = control('install:enter-installer')!;
    enter.focus();
    await keys.keyboard('{Enter}');

    expect(requestText).toHaveBeenCalledWith(expect.objectContaining({ title: msg('modals.installChooseInstaller'), initialValue: '/downloads/a' }));
    await vi.waitFor(() => expect(startInstall).toHaveBeenCalledWith('a', { type: 'exe_installer', installerPath: '/downloads/a/setup.exe' }));
    const dialog = screen.getByRole('dialog');
    await vi.waitFor(() => expect(dialog.textContent).toContain(msg('bp.transfers.installProgressTitle')));
    await vi.waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
  });

  it('takes the game executable path from the on-screen keyboard and opens the game it adds', async () => {
    const requestText = vi.fn(async () => '/downloads/a/game.exe');
    vi.mocked(addGame).mockResolvedValue({ id: 'g1', title: 'Game a' } as LibraryGame);
    const { keys, ongame } = await openPlan(requestText);

    const enter = control('install:enter-executable')!;
    enter.focus();
    await keys.keyboard('{Enter}');

    expect(requestText).toHaveBeenCalledWith(expect.objectContaining({ title: msg('modals.installChooseGameExecutable'), initialValue: '/downloads/a' }));
    await vi.waitFor(() => expect(addGame).toHaveBeenCalledWith('/downloads/a/game.exe', 'Game a'));
    expect(ongame).toHaveBeenCalledWith('g1');
  });

  it('does nothing when the keyboard is closed without a path', async () => {
    const { keys } = await openPlan(vi.fn(async () => null));

    const enter = control('install:enter-installer')!;
    enter.focus();
    await keys.keyboard('{Enter}');

    expect(startInstall).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog').textContent).toContain(msg('bp.transfers.unknownType'));
  });

  it('says an installer Go refused and keeps the choice', async () => {
    vi.mocked(startInstall).mockRejectedValue(new Error('typhon:install.installer_failed: no such file'));
    const { keys } = await openPlan(vi.fn(async () => '/downloads/a/missing.exe'));

    await keys.click(control('install:enter-installer')!);

    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(control('install:enter-installer')).not.toBeNull();
  });
});
