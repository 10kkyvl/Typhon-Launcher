import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { Download } from '../services/downloads';
import type { Installation, InstallStatus } from '../services/install';
import { downloads } from '../stores/downloads';
import { installations } from '../stores/install';
import { user } from '../testing/dom';
import DownloadsPage from './components/DownloadsPage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

function finished(id: string): Download {
  return {
    id, name: `Game ${id}`, type: 'torrent', source: '', infoHash: `hash-${id}`, destination: `/games/${id}`,
    status: 'completed', progress: 1, downloaded: 1000, total: 1000, downloadSpeed: 0, uploadSpeed: 0, etaSeconds: -1,
    seeders: 0, peers: 0, files: [], seeding: false, stalled: false, stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z', completedAt: '2026-09-08T01:00:00Z', error: '', origin: {},
  };
}

function install(id: string, status: InstallStatus, error = ''): Installation {
  return {
    id, downloadId: `download-${id}`, gameId: '', name: `Game ${id}`, type: 'portable', status, mode: '',
    sourcePath: '', contentRoot: '', destination: '', installerPath: '', workingDir: '', archivePath: '',
    progress: 0, currentFile: '', bytesDone: 0, bytesTotal: 0, executable: '', candidates: [], detectedVersion: '',
    versionSource: '', startedAt: '2026-09-08T01:00:01Z', completedAt: null, error, engine: '', silent: false,
  };
}

const card = (heading: string) => [...document.querySelectorAll('article')].find((node) => node.querySelector('h3')?.textContent === heading);
const errorIn = (heading: string) => card(heading)?.querySelector('[role="alert"]')?.textContent?.trim() ?? null;

afterEach(() => {
  downloads.set([]);
  installations.set([]);
});

function show() {
  render(DownloadsPage, { props: { onback: vi.fn(), ongame: vi.fn(), requestText: vi.fn(async () => null) } });
}

describe('Big Picture downloads: install history', () => {
  it('draws a cancelled install without an error box', async () => {
    installations.set([install('stopped', 'cancelled')]);
    show();

    await vi.waitFor(() => expect(card('Game stopped')).toBeDefined());
    expect(errorIn('Game stopped')).toBeNull();
  });

  it.each([
    ['cancelled', 'state.installStatusCancelled', 'downloads.done.cancelled'],
    ['interrupted', 'state.installStatusInterrupted', 'downloads.done.interrupted'],
  ] as const)('says a %s install once in its history card', async (status, label, sentence) => {
    installations.set([install('stopped', status)]);
    show();

    await vi.waitFor(() => expect(card('Game stopped')).toBeDefined());
    const text = card('Game stopped')!.textContent ?? '';
    expect(text).toContain(msg(label));
    expect(text).not.toContain(msg(sentence));
  });

  it('says a failed install as the desktop rows do: a known code in its words, an uncoded error with the fallback', async () => {
    installations.set([
      install('coded', 'failed', 'typhon:install.installer_failed: установщик завершился с ошибкой: код 4'),
      install('plain', 'failed', 'exit status 4'),
    ]);
    show();

    await vi.waitFor(() => expect(card('Game coded')).toBeDefined());
    expect(errorIn('Game coded')).toBe(msg('downloads.done.failed', { error: msg('errInstall.installInstallerFailed') }));
    expect(errorIn('Game plain')).toBe(msg('downloads.done.failed', { error: msg('errInstall.fallback') }));
  });

  it('opens a cancelled install without an error box in its dialog', async () => {
    installations.set([install('stopped', 'cancelled')]);
    show();
    await vi.waitFor(() => expect(card('Game stopped')).toBeDefined());

    await user().click(document.querySelector<HTMLButtonElement>('[data-bp-focus="install-history:stopped:details"]')!);

    const dialog = await screen.findByRole('dialog');
    expect(dialog.querySelector('[role="alert"]')).toBeNull();
    expect(dialog.textContent).toContain(msg('downloads.done.cancelled'));
  });

  it('draws a cancelled install of a finished download without an error box', async () => {
    downloads.set([finished('a')]);
    installations.set([{ ...install('stopped', 'cancelled'), downloadId: 'a', name: 'Game a' }]);
    show();

    await vi.waitFor(() => expect(card('Game a')).toBeDefined());
    expect(errorIn('Game a')).toBeNull();
  });
});
