import { get } from 'svelte/store';
import { locale } from '../i18n/locale';
import {
  Service as SelfUpdateService,
  type ReleaseNotes as WireReleaseNotes,
  type ReleaseTranslation,
} from '../../../bindings/typhon/internal/selfupdate';
import { desktopCall, requireDesktop } from './bridge';

export type UpdateChannel = 'beta' | 'stable';

export type SelfUpdateState = 'idle' | 'checking' | 'available' | 'downloading' | 'ready' | 'applying' | 'failed';

export interface SelfUpdateStatus {
  state: SelfUpdateState;
  currentVersion: string;
  availableVersion?: string;
  notes?: string;
  publishedAt?: string;
  totalBytes?: number;
  downloadedBytes?: number;
  checkedAt?: string;
  error?: string;
  errorCode?: string;
  delta?: boolean;
  channel?: UpdateChannel;
  stableOffer?: string;
}

export interface SelfUpdateProgress {
  version: string;
  totalBytes: number;
  downloadedBytes: number;
}

export type ReleaseChangeKind = 'added' | 'changed' | 'fixed' | 'removed';

export interface ReleaseChange {
  kind: ReleaseChangeKind;
  text: string;
}

export interface ReleaseNote {
  version: string;
  publishedAt: string;
  summary?: string;
  changes: ReleaseChange[];
  translations?: Partial<Record<string, ReleaseTranslation>> | null;
}

export interface ReleaseNotes {
  currentVersion: string;
  unseen: ReleaseNote[];
  history: ReleaseNote[];
}

export interface SelfUpdateOutcome {
  kind?: 'rolled_back';
  version: string;
  from?: string;
  to?: string;
  ok: boolean;
  error?: string;
  snapshotError?: string;
  finishedAt: string;
}

export interface RollbackInfo {
  available: boolean;
  version: string;
  reason: string;
  reasonCode: string;
}

export function noRollback(): RollbackInfo {
  return { available: false, version: '', reason: '', reasonCode: 'selfupdate.rollback_none' };
}

const QUIET_ROLLBACK_CODES = ['selfupdate.rollback_none', 'selfupdate.rollback_unsupported'];

export function rollbackShown(info: RollbackInfo): boolean {
  return info.available || !QUIET_ROLLBACK_CODES.includes(info.reasonCode);
}

const SENTINEL_CODES: Record<string, string> = {
  'selfupdate: another update operation is in progress': 'busy',
  'selfupdate: no verified update is ready to apply': 'not_ready',
  'selfupdate: check for an update before downloading': 'not_checked',
};

export class SelfUpdateError extends Error {
  code: string;

  constructor(message: string, code = SENTINEL_CODES[message] ?? 'unknown') {
    super(message);
    this.name = 'SelfUpdateError';
    this.code = code;
  }
}

function toSelfUpdateError(err: unknown): SelfUpdateError {
  if (err instanceof SelfUpdateError) return err;
  const raw = err instanceof Error ? err.message : String(err);
  if (raw.includes('context canceled')) return new SelfUpdateError(raw, 'canceled');
  return new SelfUpdateError(raw);
}

const unavailable = () => new SelfUpdateError('unavailable in browser', 'unavailable');

function idleStatus(): SelfUpdateStatus {
  return { state: 'idle', currentVersion: '' };
}

export function getStatus(): Promise<SelfUpdateStatus> {
  return desktopCall(
    async () => {
      try {
        return (await SelfUpdateService.GetStatus()) as unknown as SelfUpdateStatus;
      } catch (err) {
        throw toSelfUpdateError(err);
      }
    },
    async () => idleStatus(),
  );
}

export function getOutcome(): Promise<SelfUpdateOutcome | null> {
  return desktopCall(
    async () => {
      try {
        const outcome = (await SelfUpdateService.GetOutcome()) as unknown as SelfUpdateOutcome;
        return outcome?.version ? outcome : null;
      } catch (err) {
        throw toSelfUpdateError(err);
      }
    },
    async () => null,
  );
}

export async function checkForUpdate(): Promise<SelfUpdateStatus> {
  requireDesktop(unavailable);
  try {
    return (await SelfUpdateService.CheckForUpdate()) as unknown as SelfUpdateStatus;
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export async function downloadUpdate(): Promise<SelfUpdateStatus> {
  requireDesktop(unavailable);
  try {
    return (await SelfUpdateService.DownloadUpdate()) as unknown as SelfUpdateStatus;
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export async function applyUpdate(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.ApplyUpdate(get(locale));
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export async function installStable(): Promise<SelfUpdateStatus> {
  requireDesktop(unavailable);
  try {
    return (await SelfUpdateService.InstallStable(get(locale))) as unknown as SelfUpdateStatus;
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export function getRollback(): Promise<RollbackInfo> {
  return desktopCall(
    async () => {
      try {
        return (await SelfUpdateService.GetRollback()) as unknown as RollbackInfo;
      } catch (err) {
        throw toSelfUpdateError(err);
      }
    },
    async () => noRollback(),
  );
}

export async function applyRollback(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.ApplyRollback(get(locale));
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export async function cancelDownload(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.CancelDownload();
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export function emptyReleaseNotes(): ReleaseNotes {
  return { currentVersion: '', unseen: [], history: [] };
}

function normalizeNotes(entries: WireReleaseNotes['history'] | undefined): ReleaseNote[] {
  return (entries ?? []).map((note) => {
    const changes: ReleaseChange[] = [];
    for (const { kind, text } of note.changes ?? []) {
      if (kind) changes.push({ kind, text });
    }
    return { ...note, changes };
  });
}

export function toReleaseNotes(value: unknown): ReleaseNotes {
  const notes = value as Partial<WireReleaseNotes> | null;
  return {
    currentVersion: notes?.currentVersion ?? '',
    unseen: normalizeNotes(notes?.unseen),
    history: normalizeNotes(notes?.history),
  };
}

export function getReleaseNotes(): Promise<ReleaseNotes> {
  return desktopCall(
    async () => {
      try {
        return toReleaseNotes(await SelfUpdateService.GetReleaseNotes());
      } catch (err) {
        throw toSelfUpdateError(err);
      }
    },
    async () => emptyReleaseNotes(),
  );
}

export async function acknowledgeReleaseNotes(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.AcknowledgeReleaseNotes();
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

export async function dismissUpdate(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.DismissUpdate();
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

/**
 * The seamless restart (hand-over): the old launcher swaps itself on disk and starts its successor
 * beside it; the successor draws the same update show and takes the window's place once its first
 * frame is on screen. Go's side: internal/selfupdate/handoff_{old,new}.go.
 */
export interface HandoffInfo {
  /** This launcher is a successor whose old launcher has not exited yet. */
  active: boolean;
  /** When the show began in the old launcher, ms since the epoch. */
  phaseStart: number;
  version: string;
  /** The theme's page colour the old launcher was showing, `#rrggbb`. */
  background: string;
  /** Go has said the old launcher is still shutting down well after the reveal. */
  waiting: boolean;
}

export function inactiveHandoff(): HandoffInfo {
  return { active: false, phaseStart: 0, version: '', background: '', waiting: false };
}

export function toHandoffInfo(value: unknown): HandoffInfo {
  const raw = (value ?? {}) as Partial<HandoffInfo>;
  return {
    active: raw.active === true,
    phaseStart: Number(raw.phaseStart) || 0,
    version: typeof raw.version === 'string' ? raw.version : '',
    background: typeof raw.background === 'string' ? raw.background : '',
    waiting: raw.waiting === true,
  };
}

export function getHandoffInfo(): Promise<HandoffInfo> {
  return desktopCall(
    async () => {
      try {
        return toHandoffInfo(await SelfUpdateService.HandoffInfo());
      } catch (err) {
        throw toSelfUpdateError(err);
      }
    },
    async () => inactiveHandoff(),
  );
}

/** An error means nothing changed and `applyUpdate` (the restart through the worker) is still open. */
export async function beginHandoff(phaseStart: number): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.BeginHandoff(phaseStart);
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

/** Closes this launcher while it is a successor still waiting for the old one; refused in any other state. */
export async function quitWaitingSuccessor(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.QuitWaitingSuccessor();
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}

// The optional native draw may be unavailable. The two real animation frames
// remain a valid way to finish a hand-over in that case.
export async function paintHiddenHandoff(): Promise<boolean> {
  return desktopCall(
    async () => (await SelfUpdateService.PaintHiddenHandoff()) === true,
    async () => false,
  );
}

export async function handoffRendered(): Promise<void> {
  requireDesktop(unavailable);
  try {
    await SelfUpdateService.HandoffRendered();
  } catch (err) {
    throw toSelfUpdateError(err);
  }
}
