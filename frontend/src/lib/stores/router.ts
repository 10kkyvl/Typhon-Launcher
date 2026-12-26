import { derived, get, writable } from 'svelte/store';
import type { ConfirmPrompt } from '../confirm/prompts';

export type RouteName =
  | 'library'
  | 'catalog'
  | 'game'
  | 'downloads'
  | 'sources'
  | 'installed'
  | 'diskusage'
  | 'history'
  | 'lan'
  | 'friends'
  | 'activity'
  | 'stats'
  | 'user'
  | 'profile'
  | 'support'
  | 'settings'
  // Development builds only (lib/navigation/showcase.ts).
  | 'showcase';

export interface Route {
  name: RouteName;
  params: Record<string, string>;
  key: number;
}

let nextKey = 0;

const memory = new Map<number, Record<string, unknown> | undefined>();

function entry(name: RouteName, params: Record<string, string>): Route {
  const key = ++nextKey;
  memory.set(key, undefined);
  return { name, params, key };
}

// Keep the stack private. Subscribers get a snapshot, even if another subscriber navigates again.
const stack = [entry('library', {})];
const position = (index: number) => ({ current: stack[index], index, length: stack.length });
const history = writable(position(0));

export const route = derived(history, ($h) => $h.current);
export const canGoBack = derived(history, ($h) => $h.index > 0);
export const canGoForward = derived(history, ($h) => $h.index < $h.length - 1);

export interface LeaveGuard {
  dirty: () => boolean;
  prompt: () => ConfirmPrompt;
}

export interface LeaveRequest {
  prompt: () => ConfirmPrompt;
  proceed: () => void;
  guard: LeaveGuard;
}

let leaveGuard: LeaveGuard | null = null;
let proceeding = false;
const pendingLeave = writable<LeaveRequest | null>(null);

export const leaveRequest = { subscribe: pendingLeave.subscribe };

export function registerLeaveGuard(guard: LeaveGuard): () => void {
  leaveGuard = guard;
  return () => {
    if (leaveGuard === guard) leaveGuard = null;
    if (get(pendingLeave)?.guard === guard && !guard.dirty()) confirmLeave();
  };
}

function heldByGuard(action: () => void): boolean {
  if (proceeding) return false;
  if (get(pendingLeave)) return true;
  if (!leaveGuard?.dirty()) return false;
  pendingLeave.set({ prompt: leaveGuard.prompt, proceed: action, guard: leaveGuard });
  return true;
}

export function confirmLeave() {
  const request = get(pendingLeave);
  if (!request) return;
  pendingLeave.set(null);
  proceeding = true;
  try {
    request.proceed();
  } finally {
    proceeding = false;
  }
}

export function stayHere() {
  pendingLeave.set(null);
}

export function navigate(name: RouteName, params: Record<string, string> = {}) {
  const h = get(history);
  const current = h.current;
  if (current.name === name && JSON.stringify(current.params) === JSON.stringify(params)) return;
  if (heldByGuard(() => navigate(name, params))) return;
  // Only a new branch after Back can discard entries. An ordinary visit just appends.
  while (stack.length > h.index + 1) memory.delete(stack.pop()!.key);
  stack.push(entry(name, params));
  history.set(position(stack.length - 1));
}

export function goBack() {
  if (get(history).index > 0 && heldByGuard(goBack)) return;
  history.update((h) => (h.index > 0 ? position(h.index - 1) : h));
}

export function goForward() {
  const h = get(history);
  if (h.index < h.length - 1 && heldByGuard(goForward)) return;
  history.update((h) => (h.index < h.length - 1 ? position(h.index + 1) : h));
}

export function resetHistory() {
  pendingLeave.set(null);
  memory.clear();
  stack.length = 0;
  stack.push(entry('library', {}));
  history.set(position(0));
}

export function currentRouteKey(): number {
  return get(route).key;
}

export function stashRoute(key: number, slot: string, value: unknown) {
  // A page may unmount after reset or after its forward branch has already gone.
  const slots = memory.get(key);
  // Most visits have zero or one slot. Allocate on the first write and update scroll in place.
  if (slots && Object.hasOwn(slots, slot)) slots[slot] = value;
  else if (memory.has(key)) memory.set(key, { ...slots, [slot]: value });
}

export function recallRoute<T>(key: number, slot: string): T | undefined {
  const slots = memory.get(key);
  return slots && Object.hasOwn(slots, slot) ? slots[slot] as T : undefined;
}
