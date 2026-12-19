import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { Download } from '../services/downloads';
import { dismissInstall, inspectDownload, type Installation, type PlanInfo } from '../services/install';
import { downloads } from '../stores/downloads';
import { installations } from '../stores/install';
import { user } from '../testing/dom';
import DownloadsPage from './components/DownloadsPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/install', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/install')>()),
  dismissInstall: vi.fn(),
  inspectDownload: vi.fn(),
}));

function finished(): Download {
  return {
    id: 'a', name: 'Game a', type: 'torrent', source: '', infoHash: 'hash-a', destination: '/games/a',
    status: 'completed', progress: 1, downloaded: 1000, total: 1000, downloadSpeed: 0, uploadSpeed: 0, etaSeconds: -1,
    seeders: 0, peers: 0, files: [], seeding: false, stalled: false, stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z', completedAt: '2026-09-08T01:00:00Z', error: '', origin: {},
  };
}

function cancelled(): Installation {
  return {
    id: 'i1', downloadId: 'a', gameId: '', name: 'Game a', type: 'portable', status: 'cancelled', mode: '',
    sourcePath: '', contentRoot: '', destination: '', installerPath: '', workingDir: '', archivePath: '',
    progress: 0, currentFile: '', bytesDone: 0, bytesTotal: 0, executable: '', candidates: [], detectedVersion: '',
    versionSource: '', startedAt: '2026-09-08T01:00:01Z', completedAt: null, error: '', engine: '', silent: false,
  };
}

const plan: PlanInfo = {
  plan: {
    type: 'portable', sourcePath: '/games/a', contentRoot: '/games/a', destination: '/library/a', installerPath: '', workingDir: '',
    archivePath: '', compressedSize: 0, estimatedSize: 1000, requiresUserInteraction: false, canAutoInstall: true, candidates: [],
    engine: '', silent: false,
  },
  downloadId: 'a', name: 'Game a', requiredBytes: 0, freeBytes: 0, seeding: false, mode: 'copy', sameVolume: true, roots: [],
};

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]`);

beforeEach(() => {
  // jsdom has no layout, and the navigator takes an element without client rects for hidden.
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(function (this: Element) {
    return [{ left: 0, top: 0, right: 10, bottom: 10, width: 10, height: 10, x: 0, y: 0, toJSON: () => ({}) }] as unknown as DOMRectList;
  });
  downloads.set([finished()]);
  installations.set([cancelled()]);
  vi.mocked(dismissInstall).mockResolvedValue();
  vi.mocked(inspectDownload).mockResolvedValue(plan);
});

afterEach(() => {
  downloads.set([]);
  installations.set([]);
  vi.mocked(dismissInstall).mockReset();
  vi.mocked(inspectDownload).mockReset();
  vi.restoreAllMocks();
});

async function dismissFromDialog() {
  render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
  const keys = user();
  const open = await vi.waitFor(() => {
    const found = control('download:a:retry-install') ?? control('download:a:open-install');
    expect(found).not.toBeNull();
    return found!;
  });
  await keys.click(open);
  await keys.click(await vi.waitFor(() => control('install:dismiss')!));
  await keys.click(await vi.waitFor(() => control('confirm:accept')!));
  return keys;
}

describe('Big Picture downloads: an install dismissed from its dialog', () => {
  it('goes on to the download\'s install plan once Go has removed the attempt', async () => {
    await dismissFromDialog();
    expect(dismissInstall).toHaveBeenCalledWith('i1');
    // Go removes the attempt with install:removed after it answered the dismiss.
    installations.set([]);

    const dialog = await screen.findByRole('dialog');
    await vi.waitFor(() => expect(dialog.textContent).toContain(msg('bp.transfers.installPlanTitle')));
    expect(dialog.textContent).not.toContain(msg('bp.transfers.installAnalyze'));
    expect(inspectDownload).toHaveBeenCalledWith('a');
    await vi.waitFor(() => expect(document.activeElement).toBe(control('install:start')));
  });

  it('goes on to the plan when Go removed the attempt before it answered', async () => {
    vi.mocked(dismissInstall).mockImplementation(async () => { installations.set([]); });
    await dismissFromDialog();

    const dialog = await screen.findByRole('dialog');
    await vi.waitFor(() => expect(dialog.textContent).toContain(msg('bp.transfers.installPlanTitle')));
    expect(inspectDownload).toHaveBeenCalledWith('a');
  });

  it('closes the dialog of an attempt whose download is gone: there is nothing left to install', async () => {
    downloads.set([]);
    render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
    const keys = user();
    await keys.click(await vi.waitFor(() => control('install-history:i1:details')!));
    await keys.click(await vi.waitFor(() => control('install:dismiss')!));
    await keys.click(await vi.waitFor(() => control('confirm:accept')!));
    installations.set([]);

    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(dismissInstall).toHaveBeenCalledWith('i1');
    expect(inspectDownload).not.toHaveBeenCalled();
  });
});
