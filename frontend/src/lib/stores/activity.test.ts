import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import type { Download, DownloadStatus } from '../services/downloads';
import type { Installation, InstallStatus } from '../services/install';
import type { LibraryGame } from '../services/library';
import type { MoveJob } from '../services/relocate';
import type { VerifyState } from '../services/updates';
import { msg } from '../i18n';
import { stageLabel } from '../relocate/moveText';
import { bytesSize } from '../utils/format';

vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/downloads', () => ({
  listDownloads: vi.fn(async () => []),
  getDownload: vi.fn(),
  pauseDownload: vi.fn(),
  resumeDownload: vi.fn(),
  cancelDownload: vi.fn(),
  removeDownload: vi.fn(),
  forceStartDownload: vi.fn(),
  moveDownloadUp: vi.fn(),
  moveDownloadDown: vi.fn(),
}));
vi.mock('../services/install', () => ({ listInstallations: vi.fn(async () => []) }));

function makeDownload(overrides: Partial<Download> = {}): Download {
  return {
    id: 'd1',
    name: 'Game',
    type: 'torrent',
    source: '',
    infoHash: '',
    destination: 'D:/games',
    status: 'downloading' as DownloadStatus,
    progress: 0.5,
    downloaded: 512,
    total: 1024,
    downloadSpeed: 1024 * 1024,
    uploadSpeed: 0,
    etaSeconds: 60,
    seeders: 1,
    peers: 1,
    files: [],
    seeding: false,
    addedAt: '2026-01-01T00:00:00Z',
    completedAt: null,
    error: '',
    origin: {},
    ...overrides,
  };
}

function makeInstall(overrides: Partial<Installation> = {}): Installation {
  return {
    id: 'i1',
    downloadId: 'd1',
    gameId: '',
    name: 'Game',
    type: 'archive_zip',
    status: 'extracting' as InstallStatus,
    mode: 'copy',
    sourcePath: '',
    contentRoot: '',
    destination: '',
    installerPath: '',
    workingDir: '',
    archivePath: '',
    progress: 0.25,
    currentFile: 'data/pak0.bin',
    bytesDone: 0,
    bytesTotal: 0,
    executable: '',
    candidates: null,
    detectedVersion: '',
    versionSource: '',
    startedAt: '2026-01-01T00:00:00Z',
    completedAt: null,
    error: '',
    engine: '',
    silent: false,
    ...overrides,
  };
}

function makeVerify(overrides: Partial<VerifyState> = {}): VerifyState {
  return {
    gameId: 'g1',
    method: 'manifest',
    running: true,
    repairing: false,
    progress: 0.27,
    processedBytes: 256,
    currentFile: 'Hollow Knight/fontsmenu_assets_all.bundle',
    ratio: 0,
    totalBytes: 1024,
    okBytes: 0,
    missingFiles: 0,
    corruptedPieces: 0,
    unreadableFiles: 0,
    repairable: false,
    checkedAt: null,
    stopped: false,
    ...overrides,
  };
}

function makeGame(overrides: Partial<LibraryGame> = {}): LibraryGame {
  return {
    id: 'g1',
    title: 'Hollow Knight',
    executable: '',
    installDir: 'D:/games/hk',
    cover: '',
    version: '1.0',
    sizeBytes: 0,
    lastPlayed: null,
    playtimeSeconds: 0,
    installedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

function makeMove(overrides: Partial<MoveJob> = {}): MoveJob {
  return {
    id: 'm1',
    scope: 'game',
    stage: 'copy',
    gameId: 'g1',
    title: 'Hades',
    source: '/a',
    target: '/b',
    staging: '/b/.staging',
    renamed: false,
    totalBytes: 100,
    copiedBytes: 42,
    phase: '',
    currentFile: '',
    startedAt: '',
    updatedAt: '',
    ...overrides,
  };
}

async function load() {
  vi.resetModules();
  const downloadsStore = await import('./downloads');
  const installStore = await import('./install');
  const updatesStore = await import('./updates');
  const libraryStore = await import('./library');
  const relocateStore = await import('./relocate');
  const activityStore = await import('./activity');
  return { downloadsStore, installStore, updatesStore, libraryStore, relocateStore, activityStore };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('activity', () => {
  it('is empty when nothing is running', async () => {
    const { activityStore } = await load();
    expect(get(activityStore.activity)).toEqual([]);
    expect(get(activityStore.activitySummary).primary).toBeNull();
  });

  it('skips finished downloads and keeps running ones', async () => {
    const { downloadsStore, activityStore } = await load();
    downloadsStore.downloads.set([
      makeDownload({ id: 'd1' }),
      makeDownload({ id: 'd2', status: 'completed' }),
      makeDownload({ id: 'd3', status: 'failed' }),
      makeDownload({ id: 'd4', status: 'paused', progress: 0.1 }),
    ]);
    const items = get(activityStore.activity);
    expect(items.map((i) => i.downloadId)).toEqual(['d1', 'd4']);
    expect(items[0].detail).toBe('1,0 МБ/с · осталось 1 мин 0 сек');
    expect(items[1].tone).toBe('muted');
    expect(items[1].resumable).toBe(true);
  });

  it('offers on a download only what Go accepts for its status', async () => {
    const { downloadsStore, activityStore } = await load();
    downloadsStore.downloads.set([
      makeDownload({ id: 'running' }),
      makeDownload({ id: 'queued', status: 'queued' }),
      makeDownload({ id: 'paused', status: 'paused' }),
      makeDownload({ id: 'metadata', status: 'metadata' }),
      makeDownload({ id: 'verifying', status: 'verifying' }),
    ]);
    const offers = Object.fromEntries(get(activityStore.activity).map((i) => [i.downloadId, [i.pausable, i.resumable]]));
    expect(offers).toEqual({
      running: [true, false],
      queued: [true, false],
      paused: [false, true],
      metadata: [false, false],
      verifying: [false, false],
    });
  });

  it('marks a queued or paused download as standing still, whatever it offers', async () => {
    const { downloadsStore, activityStore } = await load();
    downloadsStore.downloads.set([
      makeDownload({ id: 'running' }),
      makeDownload({ id: 'queued', status: 'queued' }),
      makeDownload({ id: 'paused', status: 'paused' }),
    ]);
    expect(get(activityStore.activity).map((i) => [i.downloadId, i.idle])).toEqual([
      ['running', false],
      ['queued', true],
      ['paused', true],
    ]);
  });

  it('replaces a download row with its installation', async () => {
    const { downloadsStore, installStore, activityStore } = await load();
    downloadsStore.downloads.set([makeDownload({ id: 'd1', status: 'verifying' })]);
    installStore.installations.set([makeInstall({ downloadId: 'd1' })]);
    const items = get(activityStore.activity);
    expect(items).toHaveLength(1);
    expect(items[0].kind).toBe('install');
    expect(items[0].status).toBe('Распаковка');
    expect(items[0].detail).toBe('data/pak0.bin');
  });

  it('puts an installation waiting for the user first', async () => {
    const { downloadsStore, installStore, activityStore } = await load();
    downloadsStore.downloads.set([makeDownload({ id: 'd2', name: 'Other' })]);
    installStore.installations.set([
      makeInstall({ id: 'i1', downloadId: 'd1', status: 'installing', progress: 0.5 }),
      makeInstall({ id: 'i2', downloadId: 'd3', status: 'waiting_for_user', progress: 0 }),
    ]);
    const items = get(activityStore.activity);
    expect(items.map((i) => i.key)).toEqual(['install:i2', 'install:i1', 'download:d2']);
    expect(get(activityStore.activitySummary).attention).toBe(true);
  });

  it('averages progress across every running item', async () => {
    const { downloadsStore, installStore, activityStore } = await load();
    downloadsStore.downloads.set([makeDownload({ id: 'd2', progress: 0.75 })]);
    installStore.installations.set([makeInstall({ downloadId: 'd1', progress: 0.25 })]);
    const summary = get(activityStore.activitySummary);
    expect(summary.count).toBe(2);
    expect(summary.progress).toBeCloseTo(0.5);
    expect(summary.primary?.kind).toBe('install');
  });

  it('shows a running verification with the game title', async () => {
    const { updatesStore, libraryStore, activityStore } = await load();
    libraryStore.libraryGames.set([makeGame()]);
    updatesStore.verifications.set({ g1: makeVerify() });
    const items = get(activityStore.activity);
    expect(items).toHaveLength(1);
    expect(items[0].key).toBe('verify:g1');
    expect(items[0].kind).toBe('verify');
    expect(items[0].name).toBe('Hollow Knight');
    expect(items[0].status).toBe('Проверка файлов');
    expect(items[0].detail).toBe('Hollow Knight/fontsmenu_assets_all.bundle');
    expect(items[0].progress).toBeCloseTo(0.27);
  });

  it('falls back to bytes and a generic name for an unknown game', async () => {
    const { updatesStore, activityStore } = await load();
    updatesStore.verifications.set({ g1: makeVerify({ currentFile: '' }) });
    const items = get(activityStore.activity);
    expect(items[0].name).toBe('Игра');
    expect(items[0].detail).toBe('256 Б / 1 КБ');
  });

  it('drops verifications that are not running', async () => {
    const { updatesStore, activityStore } = await load();
    updatesStore.verifications.set({
      g1: makeVerify({ running: false, checkedAt: '2026-01-01T00:00:00Z' }),
      g2: makeVerify({ gameId: 'g2', running: false, repairing: true }),
    });
    expect(get(activityStore.activity)).toEqual([]);
  });

  it('shows the running move of a game as an item of its own, after the rest, and drops it once it ends', async () => {
    const { downloadsStore, relocateStore, activityStore } = await load();
    downloadsStore.downloads.set([makeDownload({ id: 'd1' })]);
    relocateStore.moves.set([makeMove({ id: 'm0', stage: 'done' }), makeMove()]);

    const items = get(activityStore.activity);
    expect(items.map((i) => i.key)).toEqual(['download:d1', 'move:m1']);
    const move = items[1];
    expect(move.kind).toBe('move');
    expect(move.name).toBe('Hades');
    expect(move.status).toBe(stageLabel('copy'));
    expect(move.detail).toBe(`${bytesSize(42)} / ${bytesSize(100)}`);
    expect(move.progress).toBeCloseTo(0.42);
    expect(move.attention).toBe(false);
    expect(move.pausable || move.resumable).toBe(false);

    relocateStore.moves.set([makeMove({ stage: 'failed' })]);
    expect(get(activityStore.activity).map((i) => i.key)).toEqual(['download:d1']);
  });

  it('lists every running move, each as an item of its own', async () => {
    const { relocateStore, activityStore } = await load();
    relocateStore.moves.set([makeMove({ id: 'm1' }), makeMove({ id: 'm2', gameId: 'g2', title: 'Celeste' })]);
    expect(get(activityStore.activity).map((i) => [i.key, i.name])).toEqual([['move:m1', 'Hades'], ['move:m2', 'Celeste']]);
  });

  it('names a library move by the library and shows the file it copies', async () => {
    const { relocateStore, activityStore } = await load();
    relocateStore.moves.set([makeMove({ scope: 'library', title: '', gameId: undefined, currentFile: 'Hades/Content/a.pak' })]);
    const [move] = get(activityStore.activity);
    expect(move.name).toBe(msg('ui.library'));
    expect(move.detail).toBe('Hades/Content/a.pak');
  });

  it('ignores installations that already finished', async () => {
    const { installStore, activityStore } = await load();
    installStore.installations.set([
      makeInstall({ id: 'i1', status: 'completed' }),
      makeInstall({ id: 'i2', status: 'failed' }),
      makeInstall({ id: 'i3', status: 'cancelled' }),
    ]);
    expect(get(activityStore.activity)).toEqual([]);
  });
});


it('retranslates a subscribed activity list without a new download event', async () => {
  const { downloadsStore, activityStore } = await load();
  const { applyLanguage } = await import('../i18n');
  downloadsStore.downloads.set([makeDownload()]);
  const stop = activityStore.activity.subscribe(() => {});
  try {
    applyLanguage('en');
    expect(get(activityStore.activity)[0].detail).toBe('1.0 MB/s · 1 min 0 s left');
    applyLanguage('ru');
    expect(get(activityStore.activity)[0].detail).toBe('1,0 МБ/с · осталось 1 мин 0 сек');
  } finally { stop(); applyLanguage('ru'); }
});
