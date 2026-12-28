import { AppEvents, on } from '../events';
import { writable } from 'svelte/store';
import { inWails } from '../services/backend';
import { EMPTY_SNAPSHOT, getProfileSnapshot, type ProfileSnapshot } from '../services/profile';
import { subscriptions } from './listenFirst';
import { currentUser } from './user';
import type { CurrentUser, ProfileSettings } from '../services/account';

export const profileSnapshot = writable<ProfileSnapshot>(EMPTY_SNAPSHOT);
// A successful read may itself be an empty snapshot. Until then, zeroes are placeholders.
export const profileLoaded = writable(false);
export const profileFailed = writable(false);

export interface ProfileDraft {
  owner: string;
  draft: ProfileSettings;
  reset: boolean;
}

export const profileDraft = writable<ProfileDraft | null>(null);

/** The header editor's typed text, kept when the page went while the player was still on it. */
export interface HeaderDraft {
  owner: string;
  displayName: string;
  username: string;
  bio: string;
}

export const profileHeaderDraft = writable<HeaderDraft | null>(null);

let readers = 0;
let unsubscribe: (() => void) | undefined;
let seq = 0;
let newest: Promise<boolean> = Promise.resolve(true);

/**
 * Reads the snapshot again. Answers whether the read came (true) or failed (false); a read that a newer
 * one replaced answers with the newest read's result, so a caller waits for what the page will show.
 */
export function refreshProfile(): Promise<boolean> {
  const id = ++seq;
  const read = (async (): Promise<boolean> => {
    try {
      const snap = await getProfileSnapshot();
      if (id !== seq) return newest;
      profileSnapshot.set(snap);
      profileLoaded.set(true);
      profileFailed.set(false);
      return true;
    } catch {
      if (id !== seq) return newest;
      profileFailed.set(true);
      return false;
    }
  })();
  newest = read;
  return read;
}

function snapshotKey(user: CurrentUser | null): string | null {
  return user ? JSON.stringify([user.profile?.showcase ?? [], user.profile?.layout ?? null]) : null;
}

// The snapshot outlives its readers. A sign-out while the page is closed must still discard it.
let owner: string | undefined;
let seen: string | null = null;
currentUser.subscribe((user) => {
  const changed = owner !== user?.id;
  if (changed) {
    owner = user?.id;
    seq += 1;
    newest = Promise.resolve(false);
    profileLoaded.set(false);
    profileSnapshot.set(EMPTY_SNAPSHOT);
    profileFailed.set(false);
  }
  const key = snapshotKey(user);
  const refresh = changed || key !== seen;
  seen = key;
  if (refresh && readers && inWails) void refreshProfile();
});

function listenForProfileChanges() {
  const { track, dispose } = subscriptions();
  for (const name of [AppEvents.LibraryUpdated, AppEvents.GameStarted, AppEvents.GameStopped, AppEvents.PlaylogRecorded] as const) {
    track(on(name, () => void refreshProfile()));
  }
  return dispose;
}

// The profile, activity and Big Picture views can overlap during navigation.
export function initProfile() {
  if (inWails && !unsubscribe) unsubscribe = listenForProfileChanges();
  readers += 1;
  void refreshProfile();
  let active = true;
  return () => {
    if (!active) return;
    active = false;
    readers -= 1;
    if (readers !== 0) return;
    unsubscribe?.();
    unsubscribe = undefined;
    seq += 1;
    newest = Promise.resolve(false);
  };
}
