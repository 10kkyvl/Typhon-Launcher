import { hasEnumFields } from '../utils/enumFields';
import * as AppEvents from '../../../bindings/events';
import { get, writable } from 'svelte/store';
import { listenFirst } from './listenFirst';
import { inWails } from '../services/backend';
import {
  addSource as addSourceRequest,
  addSourceFile as addSourceFileRequest,
  listSources,
  refreshAllSources,
  refreshSource,
  removeSource as removeSourceRequest,
  setSourceEnabled,
  type Source,
  type SourceType,
} from '../services/sources';
import { addedRefreshFailure, addedSourceId, sourceErrorText } from '../sources/sourceErrors';
import { errorCode } from '../i18n/errors';
import { errorMessage } from '../utils/errors';
import { msg } from '../i18n';
import { toast } from './toasts';

export { errorMessage, sourceErrorText };

export const sources = writable<Source[]>([]);
/** Until a whole list arrives, `sources` holds only what events said: not the list of sources. */
export const sourcesLoaded = writable(false);
/** Why the first list could not be read; null once a list has arrived. */
export const sourcesLoadError = writable<unknown>(null);
export const refreshingAll = writable(false);

interface SourceErrorEvent {
  sourceId: string;
  name: string;
  message: string;
  scheduled: boolean;
}

interface ReleaseBatchEvent {
  sourceId: string;
  count: number;
}

const announcedLimit = 20;
const announced: { seq: number; sourceId?: string; code: string; degraded: boolean }[] = [];
let announcedSeq = 0;

function announce(sourceId: string | undefined, code: string, degraded = false) {
  announced.push({ seq: ++announcedSeq, sourceId, code, degraded });
  if (announced.length > announcedLimit) announced.shift();
}

export function errorMark() {
  return announcedSeq;
}

export function toastUnannounced(err: unknown, since: number, id?: string) {
  const sourceId = id ?? addedSourceId(err);
  const code = errorCode(addedRefreshFailure(err) ?? err);
  if (announced.some((item) => {
    if (item.seq <= since || item.code !== code) return false;
    if (sourceId !== undefined) return sourceId === item.sourceId;
    // A legacy add reply has no ID. An uncoded error is only covered
    // by an unscoped persistence notice, never by a refresh of another row.
    return code !== '' || (item.degraded && !item.sourceId);
  })) return;
  toast(sourceErrorText(err), 'danger');
}

// The adds still waiting for Go's answer, each with the ids listed at its press. The source an add
// saves is one whose id is not among them: Go saves the location in its own spelling, so no string
// the frontend derives from the typed one names it. The error of a first refresh is said by the add,
// once, not by the event as well: an error event for an id one of them did not list is held, and
// said when the last such add ends without having said it itself.
interface Adding {
  before: Set<string>;
  // New ids an event showed past their first refresh while the add was out.
  settled: Set<string>;
}
const adding = new Set<Adding>();
const heldErrors = new Map<string, { text: string; code: string }>();
const holdsError = (id: string) => [...adding].some((item) => !item.before.has(id));
const locationOf = (item: Source) => (item.type === 'file' ? (item.path ?? '') : item.url);

// One toast for a first refresh that failed: the add's answer speaks, the error event does not. The
// answer is the reply to the player's press, says by its code that the source was saved, and the
// dialog closes on it with the source's name; the event knows only that a refresh failed. Its words
// are never compared: the add's error wraps the refresh's, and either may be worded anew.
// The event of an add that said its failure before the event came is swallowed once, whatever its
// words. Go sends a refresh as `updating`, then the settled source, then the error, so an `updating`
// after a settled state starts another refresh and ends the wait.
const saidByAdd = new Map<string, { settled: boolean }>();

function noteStatus(item: { id: string; name: string; status: string }) {
  const settled = item.status !== 'updating';
  if (settled) for (const run of adding) if (!run.before.has(item.id)) run.settled.add(item.id);
  const said = saidByAdd.get(item.id);
  if (!said) return;
  if (!item.name || (said.settled && !settled)) saidByAdd.delete(item.id);
  else if (settled) said.settled = true;
}

function swallowed(sourceId: string) {
  return saidByAdd.delete(sourceId);
}

function settleAdd(run: Adding, saidFor?: string) {
  adding.delete(run);
  if (saidFor !== undefined && !heldErrors.delete(saidFor)) {
    saidByAdd.set(saidFor, { settled: run.settled.has(saidFor) });
  }
  for (const [id, { text, code }] of heldErrors) {
    if (holdsError(id)) continue;
    heldErrors.delete(id);
    announce(id, code);
    toast(text, 'danger');
  }
}

function upsert(item: Source) {
  sources.update((list) => {
    const index = list.findIndex((s) => s.id === item.id);
    if (index < 0) return [...list, item];
    const next = [...list];
    next[index] = item;
    return next;
  });
}

function received(list: Source[]) {
  sources.set(list);
  sourcesLoaded.set(true);
  sourcesLoadError.set(null);
}

// Every source event Go sent: a list asked for before one of them may predate it.
let heard = 0;

/**
 * Reads the list; answers whether a list is there. A failure before any list is kept as state. After
 * an action Go did, a failed read is the list's trouble, not the action's: Go sent the change as a
 * `source:updated`, and the list shows it from there.
 */
async function readList(read: () => Promise<Source[]>, signal?: AbortSignal): Promise<boolean> {
  try {
    const value = await read();
    if (signal?.aborted) return false;
    received(value);
  } catch (err) {
    if (!signal?.aborted && !get(sourcesLoaded)) sourcesLoadError.set(err);
    return false;
  }
  return true;
}

/**
 * Reads the list again, as the page's Retry after a failed first read does; answers whether a list is
 * there. An event that arrives meanwhile gets the list asked once more, as the first read does.
 */
export function reloadSources(): Promise<boolean> {
  return readList(async () => {
    const before = heard;
    const list = await listSources();
    return heard === before ? list : listSources();
  });
}

/**
 * Subscribes first, then reads the list; never rejects: a failed first read is `sourcesLoadError`.
 * Events before a list arrived still go into `sources` (a download row names its source from there);
 * the whole list replaces them when it comes.
 */
export async function initSources(signal?: AbortSignal): Promise<() => void> {
  const first = listenFirst(signal);
  if (!inWails) {
    await readList(listSources, signal);
    return first.dispose;
  }
  const on: typeof first.on = (name, handler) =>
    first.on(name, (event) => {
      heard += 1;
      handler(event);
    });

  on(AppEvents.SourceUpdated, (event) => {
    const item = event.data;
    noteStatus(item);
    if (!item.name) {
      sources.update((list) => list.filter((s) => s.id !== item.id));
      return;
    }
    if (hasEnumFields(item, 'type', 'status', 'health')) upsert({ ...item, warnings: item.warnings ?? undefined });
  });
  on(AppEvents.SourceError, (event) => {
    const { sourceId, name, message, scheduled } = event.data;
    if (scheduled) return;
    if (swallowed(sourceId)) return;
    const code = errorCode(message);
    const text = msg('state.sourcesErrorToast', { name, message: sourceErrorText(new Error(message)) });
    if (holdsError(sourceId)) heldErrors.set(sourceId, { text, code });
    else {
      if (message) announce(sourceId, code);
      toast(text, 'danger');
    }
  });
  on(AppEvents.SourceDegraded, (event) => {
    const status = event.data;
    if (status?.degraded) announce(status.sourceId, status.code ?? errorCode(status.message), true);
  });
  on(AppEvents.ReleaseAdded, (event) => {
    const { count } = event.data;
    if (count > 0) toast(msg('state.sourcesNewEntries', { count }));
  });
  await readList(() => first.load(listSources), signal);
  return first.dispose;
}

export async function refresh(id: string) {
  const mark = errorMark();
  try {
    const summary = await refreshSource(id);
    await readList(listSources);
    toast(
      msg('state.sourcesRefreshResult', {
        entries: summary.entries,
        added: summary.added,
        review: summary.review,
      }),
      'success',
    );
  } catch (err) {
    toastUnannounced(err, mark, id);
  }
}

export async function refreshAll() {
  refreshingAll.set(true);
  try {
    await refreshAllSources();
    await readList(listSources);
  } catch (err) {
    toast(sourceErrorText(err), 'danger');
  } finally {
    refreshingAll.set(false);
  }
}

export async function toggle(id: string, enabled: boolean) {
  try {
    await setSourceEnabled(id, enabled);
    await readList(listSources);
  } catch (err) {
    toast(sourceErrorText(err), 'danger');
  }
}

/**
 * Why a source cannot be removed now, '' when it can: the one rule of the row menu and the details
 * dialog. The service checks again at removal in case a refresh began after the confirmation opened.
 */
export function removeHeldReason(source: Source | undefined): string {
  return source?.status === 'updating' ? msg('modals.sourceDetailsRemoveHeldUpdating') : '';
}

/** Rejects when the backend refused: both callers ask through a confirmation, which shows the reason. */
export async function remove(id: string) {
  await removeSourceRequest(id);
  sources.update((list) => list.filter((s) => s.id !== id));
}

/** What an add did: the source Go saved and, when its first refresh failed, that refresh's own error. */
export interface AddResult {
  source: Source;
  failure?: unknown;
}

/**
 * Go's add saves the source and then answers its first refresh's error under the code
 * `sources.added_refresh_failed`; a refusal before the save carries a code of its own, saved nothing
 * and rejects. An answer with no code at all (a panic Wails recovered, a failed save) may come before
 * or after the save, so the list tells. The saved ID identifies the source even if the event and
 * the answer arrive out of order. For older replies without it, look for a new source of that kind.
 * `place` is Go's own spelling of the
 * location, from the check's preview: it tells this add's source from one that arrived meanwhile, and
 * is compared as it is, never re-derived. A saved source the list cannot name rejects with Go's error.
 */
async function addAt(kind: SourceType, place: string | undefined, send: () => Promise<Source>): Promise<AddResult> {
  const whole = get(sourcesLoaded);
  const run: Adding = { before: new Set(get(sources).map((s) => s.id)), settled: new Set() };
  adding.add(run);
  let said: string | undefined;
  try {
    let source: Source;
    try {
      source = await send();
    } catch (err) {
      const failure = addedRefreshFailure(err) ?? (errorCode(err) === '' ? err : undefined);
      const id = addedSourceId(err);
      const saved = failure !== undefined ? await savedBy(kind, place, whole, run.before, id) : undefined;
      if (!saved) {
        // Even without a list, the dialog or its background toast will
        // speak for this ID. Suppress its matching event in either order.
        said = id;
        throw err;
      }
      said = saved.id;
      return { source: saved, failure };
    }
    // Go answered with the source: a list that cannot be read now is the list's trouble, and the
    // source is shown from its events or, when none came yet, from the answer.
    if (!(await readList(listSources)) && !get(sources).some((s) => s.id === source.id)) upsert(source);
    return { source };
  } finally {
    settleAdd(run, said);
  }
}

async function savedBy(kind: SourceType, place: string | undefined, whole: boolean, before: Set<string>, id?: string) {
  // A list that cannot be read leaves the one the events built: a source they brought is still Go's
  // word that it was saved; without one the add's own reason stands.
  await readList(listSources);
  if (id !== undefined) return get(sources).find((s) => s.id === id && s.type === kind);
  const fresh = get(sources).filter((s) => s.type === kind && !before.has(s.id));
  // Without Go's spelling, a lone new source is this add's only when the press saw the whole list.
  const mine = place !== undefined ? fresh.filter((s) => locationOf(s) === place) : whole ? fresh : [];
  return mine.length === 1 ? mine[0] : undefined;
}

/** `place`: the URL as Go spelt it in the check's preview. */
export function add(url: string, place?: string): Promise<AddResult> {
  return addAt('url', place, () => addSourceRequest(url));
}

/** `place`: the path as Go spelt it in the check's preview. */
export function addFile(path: string, place?: string): Promise<AddResult> {
  return addAt('file', place, () => addSourceFileRequest(path));
}
