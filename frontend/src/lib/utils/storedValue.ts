/**
 * A choice kept in browser storage: a per-viewer convenience, never state. Storage may throw or be
 * missing, and then the choice lives in memory for this run.
 */
import { writable, type Writable } from 'svelte/store';

type Area = 'localStorage' | 'sessionStorage';

function storage(area: Area): Storage | undefined {
  try {
    return globalThis[area] ?? undefined;
  } catch {
    // Reading the property itself throws where storage is blocked: no storage, choices stay in memory.
    return undefined;
  }
}

function readStored(area: Area, key: string): unknown {
  try {
    const text = storage(area)?.getItem(key);
    return text ? JSON.parse(text) : undefined;
  } catch {
    // Unreadable or not JSON: the caller falls back to its default.
    return undefined;
  }
}

function writeStored(area: Area, key: string, value: unknown) {
  try {
    storage(area)?.setItem(key, JSON.stringify(value));
  } catch {
    // Full or blocked storage: the choice stays in memory for this run.
  }
}

/** A writable that starts from what `area` holds under `key` (through `parse`) and writes every change back. */
export function storedValue<T>(area: Area, key: string, parse: (raw: unknown) => T): Writable<T> {
  const store = writable(parse(readStored(area, key)));
  store.subscribe((value) => writeStored(area, key, value));
  return store;
}

/** `value` when it is one of `list`, else `fallback`. */
export function oneOf<T extends string>(list: readonly T[], value: unknown, fallback: T): T {
  return typeof value === 'string' && (list as readonly string[]).includes(value) ? (value as T) : fallback;
}
