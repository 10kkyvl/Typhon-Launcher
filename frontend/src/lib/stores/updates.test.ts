import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import type { Update, VerifyState } from '../services/updates';

const handlers: Record<string, (event: { data: unknown }) => void> = {};

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: (event: { data: unknown }) => void) => {
      handlers[name] = cb;
      return vi.fn();
    }),
  },
}));

vi.mock('../services/backend', () => ({ inWails: true }));

vi.mock('../services/updates', () => ({
  buildManifest: vi.fn(),
  cancelUpdate: vi.fn(),
  cancelVerify: vi.fn(),
  listUpdates: vi.fn(async () => []),
  prepareUpdatePlan: vi.fn(),
  repairGame: vi.fn(),
  rollbackUpdate: vi.fn(),
  startUpdate: vi.fn(),
  verifyGame: vi.fn(),
}));

function makeVerify(gameId: string, patch: Partial<VerifyState> = {}): VerifyState {
  return {
    gameId,
    method: 'manifest',
    running: false,
    repairing: false,
    progress: 1,
    processedBytes: 0,
    ratio: 1,
    totalBytes: 0,
    okBytes: 0,
    missingFiles: 0,
    corruptedPieces: 0,
    unreadableFiles: 0,
    repairable: false,
    checkedAt: '2026-09-08T00:00:00Z',
    stopped: false,
    ...patch,
  };
}

async function load() {
  vi.resetModules();
  for (const key of Object.keys(handlers)) delete handlers[key];
  const store = await import('./updates');
  const i18n = await import('../i18n');
  const toastsModule = await import('./toasts');
  await store.initUpdates();
  return { store, i18n, toastsModule };
}

function makeUpdate(patch: Partial<Update> = {}): Update {
  return {
    gameId: 'g1',
    title: 'Game One',
    state: 'update_failed',
    availability: {
      available: false,
      kind: 'none',
      gameId: 'g1',
      installedReleaseId: '',
      targetReleaseId: '',
      installedVersion: '',
      targetVersion: '',
      confidence: 0,
      strategy: '',
      estimatedDownloadBytes: 0,
      requiresFullInstall: false,
      patchCount: 0,
      targetSize: 0,
    },
    planning: false,
    progress: 0,
    canRollback: false,
    checkedAt: '2026-09-08T00:00:00Z',
    ...patch,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('verifications store', () => {
  it('does not grow without bound as more and more games get verified over a session', async () => {
    const { store } = await load();

    for (let i = 0; i < 200; i++) {
      handlers['verify:completed']({ data: makeVerify(`game-${i}`) });
    }

    expect(Object.keys(get(store.verifications)).length).toBeLessThan(200);
  });

  it('never evicts a verification that is still running, however many other games finish afterwards', async () => {
    const { store } = await load();

    handlers['verify:started']({ data: makeVerify('active', { running: true, progress: 0.4 }) });

    for (let i = 0; i < 200; i++) {
      handlers['verify:completed']({ data: makeVerify(`game-${i}`) });
    }

    expect(get(store.verifications).active?.running).toBe(true);
  });
});

describe('update error toasts', () => {
  it('translates a known backend error code into the active locale instead of showing the raw message', async () => {
    const { store, i18n, toastsModule } = await load();
    i18n.locale.set('en');

    handlers['update:failed']({
      data: makeUpdate({ error: 'typhon:updates.update_failed: не удалось применить обновление' }),
    });

    const messages = get(toastsModule.toasts).map((t) => t.message);
    expect(messages).toContain('Failed to update "Game One": Failed to apply the update');
    void store;
  });

  it('shows a translated generic fallback, not the raw backend message, when the error code is unknown', async () => {
    const { store, i18n, toastsModule } = await load();
    i18n.locale.set('en');

    handlers['update:failed']({ data: makeUpdate({ error: 'connection reset by peer' }) });

    const messages = get(toastsModule.toasts).map((t) => t.message);
    expect(messages).toContain('Failed to update "Game One": Could not complete the update');
    void store;
  });
});

describe('an update error said alone', () => {
  it.each(['verify', 'stopVerify'] as const)('opens a sentence in Russian when a refused %s is all the toast says', async (action) => {
    const { store, i18n, toastsModule } = await load();
    i18n.locale.set('ru');
    const api = await import('../services/updates');
    const refused = new Error('typhon:updates.busy: операция уже выполняется');
    vi.mocked(api.verifyGame).mockRejectedValueOnce(refused);
    vi.mocked(api.cancelVerify).mockRejectedValueOnce(refused);

    await store[action]('g');

    expect(get(toastsModule.toasts).map((t) => t.message)).toEqual(['Операция уже выполняется']);
  });
});

describe('a stopped check or repair', () => {
  async function said(event: string, patch: Partial<VerifyState>) {
    const { i18n, toastsModule } = await load();
    i18n.locale.set('en');
    handlers[event]({ data: makeVerify('g1', patch) });
    return { i18n, shown: get(toastsModule.toasts).map((t) => ({ message: t.message, kind: t.kind, count: t.count ?? 1 })) };
  }

  it('says a stopped repair once, in a neutral tone, never as complete or incomplete', async () => {
    const { i18n, shown } = await said('repair:completed', { stopped: true, missingFiles: 2, repairable: true });
    expect(shown).toEqual([{ message: i18n.msg('state.updatesRepairStopped'), kind: 'info', count: 1 }]);
  });

  it("reads stopped first: a stopped repair carrying the earlier verdict's error is still said as stopped", async () => {
    const { i18n, shown } = await said('repair:completed', { stopped: true, error: 'typhon:updates.swap_failed: old' });
    expect(shown).toEqual([{ message: i18n.msg('state.updatesRepairStopped'), kind: 'info', count: 1 }]);
  });

  it('keeps calling a repair that ended with an error incomplete', async () => {
    const { i18n, shown } = await said('repair:completed', { error: 'typhon:updates.swap_failed: put back failed' });
    expect(shown).toEqual([
      {
        message: i18n.msg('state.updatesRepairIncomplete', { error: i18n.msg('errUpdates.updatesSwapFailed') }),
        kind: 'danger',
        count: 1,
      },
    ]);
  });

  it("says the download's own words for a repair whose download was refused", async () => {
    const { i18n, shown } = await said('repair:completed', { error: 'typhon:download.duplicate_download: a download with this infohash is already added' });
    expect(shown).toEqual([
      {
        message: i18n.msg('state.updatesRepairIncomplete', { error: i18n.msg('errInstall.downloadDuplicateDownload') }),
        kind: 'danger',
        count: 1,
      },
    ]);
  });

  it('keeps calling a repair that ended without an error complete', async () => {
    const { i18n, shown } = await said('repair:completed', {});
    expect(shown).toEqual([{ message: i18n.msg('state.updatesRepairComplete'), kind: 'success', count: 1 }]);
  });

  it('says a stopped check once', async () => {
    const { i18n, shown } = await said('verify:completed', { stopped: true, missingFiles: 3 });
    expect(shown).toEqual([{ message: i18n.msg('state.updatesVerifyStopped'), kind: 'info', count: 1 }]);
  });

  it('says nothing for a check that ran to its end', async () => {
    const { shown } = await said('verify:completed', {});
    expect(shown).toEqual([]);
  });
});
