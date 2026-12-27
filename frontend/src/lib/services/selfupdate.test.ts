import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { applyLanguage } from '../i18n';

afterEach(() => applyLanguage('ru'));

const bindings = {
  GetStatus: vi.fn(),
  CheckForUpdate: vi.fn(),
  DownloadUpdate: vi.fn(),
  ApplyUpdate: vi.fn(),
  GetRollback: vi.fn(),
  ApplyRollback: vi.fn(),
  DismissUpdate: vi.fn(),
  CancelDownload: vi.fn(),
  GetOutcome: vi.fn(),
  GetReleaseNotes: vi.fn(),
  AcknowledgeReleaseNotes: vi.fn(),
  BeginHandoff: vi.fn(),
  HandoffInfo: vi.fn(),
  HandoffRendered: vi.fn(),
  PaintHiddenHandoff: vi.fn(),
};

vi.mock('../../../bindings/typhon/internal/selfupdate', () => ({ Service: bindings }));
vi.mock('./backend', () => ({ inWails: true }));

const status = {
  state: 'available',
  currentVersion: '1.0.0',
  availableVersion: '1.1.0',
};

describe('selfupdate service calls', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('returns the status from GetStatus unchanged', async () => {
    const { getStatus } = await import('./selfupdate');
    bindings.GetStatus.mockResolvedValueOnce(status);

    await expect(getStatus()).resolves.toEqual(status);
  });

  it('returns the status from CheckForUpdate unchanged', async () => {
    const { checkForUpdate } = await import('./selfupdate');
    bindings.CheckForUpdate.mockResolvedValueOnce(status);

    await expect(checkForUpdate()).resolves.toEqual(status);
    expect(bindings.CheckForUpdate).toHaveBeenCalledTimes(1);
  });

  it('returns the status from DownloadUpdate unchanged', async () => {
    const { downloadUpdate } = await import('./selfupdate');
    const ready = { ...status, state: 'ready' };
    bindings.DownloadUpdate.mockResolvedValueOnce(ready);

    await expect(downloadUpdate()).resolves.toEqual(ready);
  });

  it('passes the selected language to the separate update worker', async () => {
    const { applyUpdate } = await import('./selfupdate');
    applyLanguage('en');
    bindings.ApplyUpdate.mockResolvedValueOnce(undefined);

    await expect(applyUpdate()).resolves.toBeUndefined();
    expect(bindings.ApplyUpdate).toHaveBeenCalledTimes(1);
    expect(bindings.ApplyUpdate).toHaveBeenCalledWith('en');
  });

  it('calls DismissUpdate through the backend', async () => {
    const { dismissUpdate } = await import('./selfupdate');
    bindings.DismissUpdate.mockResolvedValueOnce(undefined);

    await expect(dismissUpdate()).resolves.toBeUndefined();
    expect(bindings.DismissUpdate).toHaveBeenCalledTimes(1);
  });
});

describe('rollback calls', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('returns what GetRollback says', async () => {
    const { getRollback } = await import('./selfupdate');
    const info = { available: true, version: '1.1.0', reason: '', reasonCode: '' };
    bindings.GetRollback.mockResolvedValueOnce(info);

    await expect(getRollback()).resolves.toEqual(info);
  });

  it('reports a failed GetRollback instead of pretending there is nothing to go back to', async () => {
    const { getRollback } = await import('./selfupdate');
    bindings.GetRollback.mockRejectedValueOnce(new Error('boom'));

    await expect(getRollback()).rejects.toMatchObject({ message: 'boom' });
  });

  it('passes the selected language to the rollback worker', async () => {
    const { applyRollback } = await import('./selfupdate');
    applyLanguage('en');
    bindings.ApplyRollback.mockResolvedValueOnce(undefined);

    await expect(applyRollback()).resolves.toBeUndefined();
    expect(bindings.ApplyRollback).toHaveBeenCalledWith('en');
  });

  it('keeps the busy sentinel of a rollback as code busy', async () => {
    const { applyRollback } = await import('./selfupdate');
    bindings.ApplyRollback.mockRejectedValueOnce(new Error('selfupdate: another update operation is in progress'));

    await expect(applyRollback()).rejects.toMatchObject({ code: 'busy' });
  });

  it.each([
    [{ available: true, version: '1.1.0', reason: '', reasonCode: '' }, true],
    [{ available: false, version: '', reason: 'x', reasonCode: 'selfupdate.rollback_none' }, false],
    [{ available: false, version: '', reason: 'x', reasonCode: 'selfupdate.rollback_unsupported' }, false],
    [{ available: false, version: '1.1.0', reason: 'x', reasonCode: 'selfupdate.rollback_broken' }, true],
    [{ available: false, version: '', reason: 'x', reasonCode: '' }, true],
  ])('decides whether to show the rollback row for %j', async (info, shown) => {
    const { rollbackShown } = await import('./selfupdate');

    expect(rollbackShown(info)).toBe(shown);
  });
});

describe('selfupdate service errors', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it.each([
    ['CheckForUpdate', 'checkForUpdate'],
    ['DownloadUpdate', 'downloadUpdate'],
  ] as const)('normalizes a %s failure into a SelfUpdateError instead of losing it', async (bindingName, fnName) => {
    const module = await import('./selfupdate');
    const { SelfUpdateError } = module;
    bindings[bindingName].mockRejectedValueOnce(new Error('selfupdate: manifest exceeds the size limit'));

    let err: InstanceType<typeof SelfUpdateError> | undefined;
    try {
      await (module[fnName] as () => Promise<unknown>)();
    } catch (e) {
      err = e as InstanceType<typeof SelfUpdateError>;
    }
    expect(err).toBeInstanceOf(SelfUpdateError);
    expect(err?.message).toBe('selfupdate: manifest exceeds the size limit');
    expect(err?.code).toBe('unknown');
  });

  it('maps the busy sentinel message to code busy', async () => {
    const { SelfUpdateError, checkForUpdate } = await import('./selfupdate');
    bindings.CheckForUpdate.mockRejectedValueOnce(new Error('selfupdate: another update operation is in progress'));

    const err = await checkForUpdate().catch((e) => e);
    expect(err).toBeInstanceOf(SelfUpdateError);
    expect(err.code).toBe('busy');
  });

  it('maps the not-ready sentinel message to code not_ready', async () => {
    const { SelfUpdateError, applyUpdate } = await import('./selfupdate');
    bindings.ApplyUpdate.mockRejectedValueOnce(new Error('selfupdate: no verified update is ready to apply'));

    const err = await applyUpdate().catch((e) => e);
    expect(err).toBeInstanceOf(SelfUpdateError);
    expect(err.code).toBe('not_ready');
  });

  it('maps a call cancelled by another action to code canceled', async () => {
    const { SelfUpdateError, checkForUpdate } = await import('./selfupdate');
    bindings.CheckForUpdate.mockRejectedValueOnce(
      new Error('fetch manifest: Get "https://x/launcher/manifest": context canceled'),
    );

    const err = await checkForUpdate().catch((e) => e);
    expect(err).toBeInstanceOf(SelfUpdateError);
    expect(err.code).toBe('canceled');
  });

  it('calls CancelDownload through the backend', async () => {
    const { cancelDownload } = await import('./selfupdate');
    bindings.CancelDownload.mockResolvedValueOnce(undefined);

    await expect(cancelDownload()).resolves.toBeUndefined();
    expect(bindings.CancelDownload).toHaveBeenCalledTimes(1);
  });

  it('does not swallow a DismissUpdate failure', async () => {
    const { dismissUpdate } = await import('./selfupdate');
    bindings.DismissUpdate.mockRejectedValueOnce(new Error('boom'));

    await expect(dismissUpdate()).rejects.toMatchObject({ code: 'unknown', message: 'boom' });
  });
});

describe('the seamless restart calls', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('hands Go the moment the show began, with the selected language', async () => {
    const { beginHandoff } = await import('./selfupdate');
    applyLanguage('en');
    bindings.BeginHandoff.mockResolvedValueOnce(undefined);

    await expect(beginHandoff(1_700_000_000_123)).resolves.toBeUndefined();
    expect(bindings.BeginHandoff).toHaveBeenCalledExactlyOnceWith(1_700_000_000_123);
  });

  it('passes a refused hand-over on as an error, so the caller can restart instead', async () => {
    const { beginHandoff, SelfUpdateError } = await import('./selfupdate');
    bindings.BeginHandoff.mockRejectedValueOnce(new Error('selfupdate: updating without a restart is not available here'));

    await expect(beginHandoff(1)).rejects.toBeInstanceOf(SelfUpdateError);
  });

  it('reads what a successor is handed, and nothing in an ordinary start', async () => {
    const { getHandoffInfo } = await import('./selfupdate');
    bindings.HandoffInfo.mockResolvedValueOnce({ active: true, phaseStart: 42, version: '1.5.0', background: '#101418' });
    await expect(getHandoffInfo()).resolves.toEqual({ active: true, phaseStart: 42, version: '1.5.0', background: '#101418', waiting: false });

    bindings.HandoffInfo.mockResolvedValueOnce({ active: false, phaseStart: 0, version: '', background: '' });
    await expect(getHandoffInfo()).resolves.toMatchObject({ active: false });
  });

  it('reads that Go is still waiting for the old launcher, and only a true as such', async () => {
    const { getHandoffInfo } = await import('./selfupdate');
    bindings.HandoffInfo.mockResolvedValueOnce({ active: true, phaseStart: 42, version: '1.5.0', background: '#101418', waiting: true });
    await expect(getHandoffInfo()).resolves.toMatchObject({ active: true, waiting: true });

    bindings.HandoffInfo.mockResolvedValueOnce({ active: true, phaseStart: 42, version: '1.5.0', background: '#101418', waiting: 'yes' });
    await expect(getHandoffInfo()).resolves.toMatchObject({ active: true, waiting: false });
  });

  it('requires an explicit successful paint from the hidden window', async () => {
    const { paintHiddenHandoff } = await import('./selfupdate');
    bindings.PaintHiddenHandoff.mockResolvedValueOnce(true).mockResolvedValueOnce(false).mockResolvedValueOnce('true');
    await expect(paintHiddenHandoff()).resolves.toBe(true);
    await expect(paintHiddenHandoff()).resolves.toBe(false);
    await expect(paintHiddenHandoff()).resolves.toBe(false);
  });

  it('tells Go the successor has drawn its first frame, and reports a failure', async () => {
    const { handoffRendered } = await import('./selfupdate');
    bindings.HandoffRendered.mockResolvedValueOnce(undefined);
    await expect(handoffRendered()).resolves.toBeUndefined();
    expect(bindings.HandoffRendered).toHaveBeenCalledTimes(1);

    bindings.HandoffRendered.mockRejectedValueOnce(new Error('selfupdate: no window to reveal'));
    await expect(handoffRendered()).rejects.toThrow('no window to reveal');
  });
});

describe('getOutcome', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('returns the outcome recorded by the update worker', async () => {
    const { getOutcome } = await import('./selfupdate');
    const outcome = { version: '1.2.0', ok: false, error: 'boom', finishedAt: '2026-08-25T12:00:00Z' };
    bindings.GetOutcome.mockResolvedValueOnce(outcome);

    await expect(getOutcome()).resolves.toEqual(outcome);
  });

  it('returns null when no update has run', async () => {
    const { getOutcome } = await import('./selfupdate');
    bindings.GetOutcome.mockResolvedValueOnce({ version: '', ok: false, finishedAt: '0001-01-01T00:00:00Z' });

    await expect(getOutcome()).resolves.toBeNull();
  });
});

describe('release notes calls', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('returns the notes from GetReleaseNotes', async () => {
    const { getReleaseNotes } = await import('./selfupdate');
    const notes = {
      currentVersion: '1.1.0',
      unseen: [{ version: '1.1.0', publishedAt: '2026-08-28T12:00:00Z', changes: [{ kind: 'fixed', text: 'x' }] }],
      history: [{ version: '1.1.0', publishedAt: '2026-08-28T12:00:00Z', changes: [{ kind: 'fixed', text: 'x' }] }],
    };
    bindings.GetReleaseNotes.mockResolvedValueOnce(notes);

    await expect(getReleaseNotes()).resolves.toEqual(notes);
  });

  it('turns the nil slices Go sends into empty lists', async () => {
    const { getReleaseNotes } = await import('./selfupdate');
    bindings.GetReleaseNotes.mockResolvedValueOnce({ currentVersion: '1.0.0', unseen: null, history: null });

    await expect(getReleaseNotes()).resolves.toEqual({ currentVersion: '1.0.0', unseen: [], history: [] });
  });

  it('normalizes missing change lists for both the RPC and the event without mutating Wails data', async () => {
    const { getReleaseNotes, toReleaseNotes } = await import('./selfupdate');
    const entry = { version: '2.0', publishedAt: '2026-12-20' };
    const populated = { ...entry, changes: [{ kind: 'added', text: 'A feature' }] };
    const empty = { ...entry, changes: [] };
    const raw = { currentVersion: '2.0', history: [populated, { ...entry, changes: null }], unseen: [entry] };
    const expected = { currentVersion: '2.0', history: [populated, empty], unseen: [empty] };
    bindings.GetReleaseNotes.mockResolvedValueOnce(raw);
    await expect(getReleaseNotes()).resolves.toEqual(expected);
    expect(toReleaseNotes(raw)).toEqual(expected);
    expect(raw.history[1].changes).toBeNull();
  });

  it('reports a failed GetReleaseNotes instead of returning empty notes', async () => {
    const { getReleaseNotes } = await import('./selfupdate');
    bindings.GetReleaseNotes.mockRejectedValueOnce(new Error('selfupdate: state failed to load, refusing to persist'));

    await expect(getReleaseNotes()).rejects.toThrow('refusing to persist');
  });

  it('calls AcknowledgeReleaseNotes through the backend', async () => {
    const { acknowledgeReleaseNotes } = await import('./selfupdate');
    bindings.AcknowledgeReleaseNotes.mockResolvedValueOnce(undefined);

    await expect(acknowledgeReleaseNotes()).resolves.toBeUndefined();
    expect(bindings.AcknowledgeReleaseNotes).toHaveBeenCalledTimes(1);
  });

  it('reports a failed acknowledgement', async () => {
    const { acknowledgeReleaseNotes } = await import('./selfupdate');
    bindings.AcknowledgeReleaseNotes.mockRejectedValueOnce(new Error('selfupdate: state failed to load, refusing to persist'));

    await expect(acknowledgeReleaseNotes()).rejects.toThrow('refusing to persist');
  });
});

describe('selfupdate service outside Wails', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.resetModules();
  });

  it('getStatus returns an idle default instead of throwing', async () => {
    vi.doMock('./backend', () => ({ inWails: false }));
    const { getStatus } = await import('./selfupdate');

    await expect(getStatus()).resolves.toEqual({ state: 'idle', currentVersion: '' });
  });

  it('getReleaseNotes returns empty notes instead of throwing', async () => {
    vi.doMock('./backend', () => ({ inWails: false }));
    const { getReleaseNotes } = await import('./selfupdate');

    await expect(getReleaseNotes()).resolves.toEqual({ currentVersion: '', unseen: [], history: [] });
  });

  it.each(['checkForUpdate', 'downloadUpdate', 'applyUpdate', 'dismissUpdate', 'acknowledgeReleaseNotes'] as const)(
    '%s throws instead of pretending to succeed',
    async (fnName) => {
      vi.doMock('./backend', () => ({ inWails: false }));
      const module = await import('./selfupdate');

      await expect((module[fnName] as () => Promise<unknown>)()).rejects.toMatchObject({ code: 'unavailable' });
    },
  );
});
