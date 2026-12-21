import * as AppEvents from '../../../bindings/events';
import { writable } from 'svelte/store';
import { Events } from '@wailsio/runtime';
import { inWails } from '../services/backend';
import { subscriptions } from './listenFirst';
import { isRefreshStage, type RefreshStage, type SourceProgress } from '../sources/progress';

export const sourceProgress = writable<Record<string, SourceProgress>>({});

export const clearDelayMs = 10_000;

interface ProgressEvent {
  sourceId: string;
  stage: string;
  done: number;
  total: number;
}

interface SourceEvent {
  id: string;
  name?: string;
  status?: string;
}

interface SourceErrorEvent {
  sourceId: string;
}

const timers = new Map<string, ReturnType<typeof setTimeout>>();

function cancelTimer(id: string) {
  const timer = timers.get(id);
  if (timer === undefined) return;
  clearTimeout(timer);
  timers.delete(id);
}

export function clearSourceProgress(id: string) {
  cancelTimer(id);
  sourceProgress.update((map) => {
    if (!(id in map)) return map;
    const next = { ...map };
    delete next[id];
    return next;
  });
}

export function applyProgress(event: ProgressEvent, now: number = Date.now()) {
  if (!event.sourceId || !isRefreshStage(event.stage)) return;
  const stage: RefreshStage = event.stage;
  cancelTimer(event.sourceId);
  sourceProgress.update((map) => {
    const prev = map[event.sourceId];
    return {
      ...map,
      [event.sourceId]: {
        stage,
        done: event.done,
        total: event.total,
        startedAt: prev?.startedAt ?? now,
        sawMatch: stage === 'match' || (prev?.sawMatch ?? false),
      },
    };
  });
  if (stage === 'save' && event.done >= event.total) {
    timers.set(
      event.sourceId,
      setTimeout(() => clearSourceProgress(event.sourceId), clearDelayMs),
    );
  }
}

export function initSourceProgress() {
  if (!inWails) return () => {};
  const { track, dispose } = subscriptions();
  track(Events.On(AppEvents.SourcesProgress, (event) => applyProgress(event.data)));
  track(Events.On(AppEvents.SourceUpdated, (event) => {
    const item = event.data;
    if (!item.name || item.status !== 'updating') clearSourceProgress(item.id);
  }));
  track(Events.On(AppEvents.SourceError, (event) => clearSourceProgress(event.data.sourceId)));
  track(() => {
    for (const id of timers.keys()) cancelTimer(id);
    sourceProgress.set({});
  });
  return dispose;
}
