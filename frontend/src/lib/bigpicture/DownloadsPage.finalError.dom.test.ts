import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { installErrorText } from '../install/installErrors';
import type { Download } from '../services/downloads';
import type { Installation } from '../services/install';
import { downloads } from '../stores/downloads';
import { installations } from '../stores/install';
import { user } from '../testing/dom';
import DownloadsPage from './components/DownloadsPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

const MISMATCH = 'typhon:install.image_release_mismatch: another game';
const DISK_FULL = 'typhon:install.disk_full: full';

function finished(): Download {
  return {
    id: 'a',
    name: 'Game a',
    type: 'torrent',
    source: '',
    infoHash: 'hash-a',
    destination: '/games/a',
    status: 'completed',
    progress: 1,
    downloaded: 1000,
    total: 1000,
    downloadSpeed: 0,
    uploadSpeed: 0,
    etaSeconds: -1,
    seeders: 0,
    peers: 0,
    files: [],
    seeding: false,
    stalled: false,
    stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z',
    completedAt: '2026-09-08T01:00:00Z',
    error: '',
    origin: {},
  };
}

function failed(error: string): Installation {
  return {
    id: 'i1',
    downloadId: 'a',
    gameId: '',
    name: 'Game a',
    type: 'console_image',
    status: 'failed',
    mode: '',
    sourcePath: '',
    contentRoot: '',
    destination: '',
    installerPath: '',
    workingDir: '',
    archivePath: '',
    progress: 0,
    currentFile: '',
    bytesDone: 0,
    bytesTotal: 0,
    executable: '',
    candidates: [],
    detectedVersion: '',
    versionSource: '',
    startedAt: '2026-09-08T01:00:01Z',
    completedAt: null,
    error,
    engine: '',
    silent: false,
  };
}

const control = (key: string) => document.querySelector<HTMLButtonElement>(`[data-bp-focus="${key}"]`);

function renderWith(error: string) {
  downloads.set([finished()]);
  installations.set([failed(error)]);
  render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
}

afterEach(() => {
  downloads.set([]);
  installations.set([]);
});

describe('Big Picture downloads: an install that failed', () => {
  it('offers no retry for an error a retry cannot fix, and Close takes the default', async () => {
    renderWith(MISMATCH);

    expect(control('download:a:retry-install')).toBeNull();
    const open = control('download:a:open-install');
    expect(open?.textContent).toContain(msg('bp.transfers.installProgress'));

    await user().click(open!);
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain(installErrorText(MISMATCH));
    expect(control('install:retry')).toBeNull();
    expect(control('install:error-close')?.hasAttribute('data-bp-default')).toBe(true);
    expect(control('install:dismiss')).not.toBeNull();
  });

  it('keeps the retry, as the default, for an error a retry can fix', async () => {
    renderWith(DISK_FULL);

    const retry = control('download:a:retry-install');
    expect(retry?.textContent).toContain(msg('bp.transfers.retryInstall'));
    expect(control('download:a:open-install')).toBeNull();

    await user().click(retry!);
    await screen.findByRole('dialog');
    expect(control('install:retry')?.hasAttribute('data-bp-default')).toBe(true);
    expect(control('install:error-close')?.hasAttribute('data-bp-default')).toBe(false);
  });
});
