import { msg } from '../i18n';
import { platformBadge } from '../library/emulation';
import { genreLabel } from '../metadata/labels';
import type { MediaAsset, MetadataMatch, MetadataView } from '../services/metadata';

const blanks = new Set(['', '-', '--', '—', 'n/a', 'na', 'null', 'undefined', 'unknown', 'неизвестно']);

export function clean(value: unknown): string {
  if (value === null || value === undefined) return '';
  const text = String(value).trim();
  return blanks.has(text.toLowerCase()) ? '' : text;
}

/**
 * The wide picture for a game page's hero band: Go's choice, or nothing. A poster (the tall cover
 * standing in for a missing wide picture) is not a wide hero; the page draws its own fallback.
 */
export function pickHero(view: Pick<MetadataView, 'hero' | 'heroIsPoster'> | null | undefined): string {
  if (!view || view.heroIsPoster) return '';
  return clean(view.hero);
}

export function galleryShots(screenshots: MediaAsset[], heroSrc: string): MediaAsset[] {
  const hero = clean(heroSrc);
  return screenshots.filter((shot) => {
    const url = clean(shot.url);
    return url !== '' && url !== hero;
  });
}

function hasContent(view: MetadataView): boolean {
  return Boolean(
    clean(view.game.title) ||
      clean(view.game.summary) ||
      clean(view.cover) ||
      clean(view.hero) ||
      clean(view.logo) ||
      (view.screenshots?.length ?? 0) > 0,
  );
}

export function preferView(previous: MetadataView | null, next: MetadataView): MetadataView {
  if (!previous || previous.game.id !== next.game.id) return next;
  if (hasContent(next) || !hasContent(previous)) return next;
  return previous;
}

export type MetaStatus = 'ready' | 'searching' | 'unmatched' | 'failed' | 'skipped';

export interface MetaStatusInput {
  available: boolean;
  busy: boolean;
  match?: MetadataMatch | null;
  resolved?: boolean;
}

export function metaStatus(input: MetaStatusInput): MetaStatus {
  if (!input.available) return 'ready';
  if (input.busy || input.match === 'searching') return 'searching';
  if (input.match === 'failed') return 'failed';
  if (input.resolved) return 'ready';
  if (input.match === 'unmatched' || input.match === 'skipped') return input.match;
  return 'ready';
}

export interface MetaLineInput {
  year?: number | string | null;
  developer?: string | null;
  publisher?: string | null;
  genres?: string[] | null;
  platforms?: string[] | null;
}

export function metaLine(input: MetaLineInput): string[] {
  const parts: string[] = [];
  const push = (value: unknown) => {
    const text = clean(value);
    if (!text) return;
    if (parts.some((part) => part.toLowerCase() === text.toLowerCase())) return;
    parts.push(text);
  };
  push(input.year);
  push(clean(input.developer) || input.publisher);
  push(input.genres?.[0] ? genreLabel(input.genres[0]) : '');
  push(input.platforms?.[0]);
  return parts;
}

export interface Fact {
  label: string;
  value: string;
  mono?: boolean;
  full?: string;
}

export interface FactInput {
  label: string;
  value?: unknown;
  mono?: boolean;
  full?: unknown;
}

export function facts(list: FactInput[]): Fact[] {
  const out: Fact[] = [];
  for (const item of list) {
    const value = clean(item.value);
    if (!value) continue;
    const fact: Fact = { label: item.label, value };
    if (item.mono) fact.mono = true;
    const full = clean(item.full);
    if (full && full !== value) fact.full = full;
    out.push(fact);
  }
  return out;
}

export function tagList(groups: (string[] | null | undefined)[], limit = 10): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const group of groups) {
    for (const raw of group ?? []) {
      const tag = clean(raw);
      if (!tag) continue;
      const key = tag.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(tag);
      if (out.length >= limit) return out;
    }
  }
  return out;
}

const desktopPlatform = /windows|(^|[^a-z])pc([^a-z]|$)/i;

export function orderPlatforms(platforms: string[] | null | undefined): string[] {
  const list = tagList([platforms], 32);
  const index = list.findIndex((platform) => desktopPlatform.test(platform));
  if (index <= 0) return list;
  return [list[index], ...list.slice(0, index), ...list.slice(index + 1)];
}

export function joinLimited(list: string[], limit: number): string {
  if (list.length <= limit) return list.join(', ');
  return `${list.slice(0, limit).join(', ')} +${list.length - limit}`;
}

export interface SummaryView {
  text: string;
  expandable: boolean;
}

export function summaryView(raw: string, expanded: boolean, limit = 520): SummaryView {
  const text = clean(raw);
  if (!text) return { text: '', expandable: false };
  if (text.length <= limit) return { text, expandable: false };
  if (expanded) return { text, expandable: true };
  const cut = text.slice(0, limit);
  const space = cut.lastIndexOf(' ');
  const head = space > limit * 0.6 ? cut.slice(0, space) : cut;
  return { text: `${head.replace(/[\s.,;:—-]+$/, '')}…`, expandable: true };
}

export type PrimaryKind =
  | 'play'
  | 'stop'
  | 'update'
  | 'download'
  | 'progress'
  | 'resolving'
  | 'unavailable'
  | 'other-versions'
  | 'not-on-pc'
  | 'retry-download'
  | 'install-download'
  | 'choose-executable';

export interface PrimaryAction {
  kind: PrimaryKind;
  label: string;
  disabled: boolean;
  progress?: number;
}

export interface BusyState {
  indeterminate?: boolean;
  label: string;
  progress: number;
}

export interface GameStatus {
  installed: boolean;
  running: boolean;
  updateAvailable: boolean;
  releaseCount: number;
  releasesLoading: boolean;
  consoleCount?: number;
  consolePlatform?: string;
  relatedWithReleases?: boolean;
  notOnPc?: boolean;
  busy?: BusyState | null;
  /** Whether an installed game has something to start (`lib/library/launch.ts::canPlay`); unset means yes. */
  launchable?: boolean;
}

export function primaryAction(status: GameStatus): PrimaryAction {
  if (status.busy) {
    return { kind: 'progress', label: status.busy.label, disabled: true, progress: status.busy.progress };
  }
  if (status.running) return { kind: 'stop', label: msg('games.stop'), disabled: false };
  if (status.installed) {
    if (status.launchable === false) {
      return { kind: 'choose-executable', label: msg('games.mainActionChooseExecutable'), disabled: false };
    }
    if (status.updateAvailable) return { kind: 'update', label: msg('games.mainActionUpdate'), disabled: false };
    return { kind: 'play', label: msg('games.play'), disabled: false };
  }
  if (status.releaseCount > 0) return { kind: 'download', label: msg('games.primaryDownload'), disabled: false };
  if ((status.consoleCount ?? 0) > 0) {
    const label = status.consolePlatform
      ? msg('games.primaryDownloadFor', { platform: platformBadge(status.consolePlatform) })
      : msg('games.primaryDownloadImage');
    return { kind: 'download', label, disabled: false };
  }
  if (status.releasesLoading) return { kind: 'resolving', label: msg('games.primaryResolving'), disabled: true };
  if (status.relatedWithReleases) return { kind: 'other-versions', label: msg('games.primaryOtherVersions'), disabled: false };
  if (status.notOnPc) return { kind: 'not-on-pc', label: msg('games.primaryNotOnPc'), disabled: true };
  return { kind: 'unavailable', label: msg('games.primaryUnavailable'), disabled: true };
}

const pcPlatforms = ['PC (Microsoft Windows)', 'DOS'];

export function onPC(platforms: readonly string[] | null | undefined): boolean {
  if (!platforms || platforms.length === 0) return true;
  return platforms.some((name) => pcPlatforms.includes(name));
}

export interface NotOnPcInput {
  ownOnPc: boolean;
  relatedOk: boolean;
  hasPcRelative: boolean;
  installed: boolean;
  releaseCount: number;
}

export type NotOnPcBadge = "never" | "other-platform" | null;

export function notOnPcBadge(input: NotOnPcInput): NotOnPcBadge {
  if (input.ownOnPc || !input.relatedOk || input.installed || input.releaseCount > 0) return null;
  return input.hasPcRelative ? "other-platform" : "never";
}

export type TerminalDownloadStatus = 'failed' | 'completed';

export interface TerminalDownload {
  status: TerminalDownloadStatus;
}

export interface HubStatus extends GameStatus {
  terminalDownload?: TerminalDownload | null;
}

export function hubAction(status: HubStatus): PrimaryAction {
  if (status.installed || status.running || status.busy) return primaryAction(status);
  if (status.terminalDownload) {
    if (status.terminalDownload.status === 'failed') {
      return { kind: 'retry-download', label: msg('games.hubRetryDownload'), disabled: false };
    }
    return { kind: 'install-download', label: msg('games.primaryInstall'), disabled: false };
  }
  return primaryAction(status);
}

export interface MissingStatus {
  hasLocalGame: boolean;
  hasCatalogGame: boolean;
  catalogLoading: boolean;
  hasOwnDownload: boolean;
}

export function isGameMissing(status: MissingStatus): boolean {
  return !status.hasLocalGame && !status.hasCatalogGame && !status.catalogLoading && !status.hasOwnDownload;
}

// Mirrors download.Manager.discard: it purges content only for a download that
// never completed, so a completed one needs DeleteData to free the disk.
export function cancelFreesDisk(status: TerminalDownloadStatus): boolean {
  return status !== 'completed';
}

export function busyState(
  entries: (({ active: boolean; label: string; progress: number; indeterminate?: boolean }) | null | undefined)[],
): BusyState | null {
  for (const entry of entries) {
    if (!entry || !entry.active) continue;
    const label = clean(entry.label);
    if (!label) continue;
    const progress = Number.isFinite(entry.progress) ? Math.min(1, Math.max(0, entry.progress)) : 0;
    return { label, progress, ...(entry.indeterminate ? { indeterminate: true } : {}) };
  }
  return null;
}

export function stepIndex(index: number, length: number, delta: number): number {
  if (length <= 0) return 0;
  const base = Number.isFinite(index) ? Math.trunc(index) : 0;
  return (((base + delta) % length) + length) % length;
}

export function languageLabel(languages: string[] | undefined, limit = 3): string {
  const list = tagList([languages], 32);
  if (list.length === 0) return '';
  const shown = list.slice(0, limit).map((lang) => (lang.length <= 3 ? lang.toUpperCase() : lang));
  const rest = list.length - shown.length;
  return rest > 0 ? `${shown.join(', ')} +${rest}` : shown.join(', ');
}
