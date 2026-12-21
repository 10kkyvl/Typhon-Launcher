import * as AppEvents from '../../../bindings/events';
import { Events } from '@wailsio/runtime';
import { derived, get, writable } from 'svelte/store';
import { TakePending } from '../../../bindings/typhon/pendinglaunchservice';
import type { PendingLaunch } from '../../../bindings/typhon/models';
import { isSavesHoldCode } from '../cloudsaves/hold';
import { errorCode } from '../i18n';
import { EMULATOR_PROMPT_CODES } from '../library/emulation';
import { lateGameErrorText } from '../library/errors';
import { inWails } from '../services/backend';
import { launchGame, playGameProfile } from '../services/library';
import { askForEmulator } from './emulatorPrompt';
import { libraryGamesById, libraryLoaded } from './library';
import { toast } from './toasts';

type LaunchSession = (id: string, start: () => Promise<boolean>) => Promise<boolean>;
let session: LaunchSession | undefined;

// A mounted shell can own the return from a game it resumes. The pending
// request still chooses the exact binding, including an empty profile id.
export function bindPendingLaunchSession(launch: LaunchSession) {
  session = launch;
  return () => { if (session === launch) session = undefined; };
}

function resume(id: string, start: () => Promise<boolean>) {
  return session ? session(id, start) : start();
}

// The window can put a question to the player: past the sign-in, legal and
// consent screens (App.svelte's linksReady) and with the library loaded, which
// the conflict dialog looks the game up in.
const signedIn = writable(false);
const windowReady = derived([signedIn, libraryLoaded], ([$signedIn, $loaded]) => $signedIn && $loaded);

// Drops the held-back launch still waiting for the window; a newer launch
// taken from the slot replaces it, whatever its kind.
let dropWaiting: (() => void) | null = null;

function waitForWindow(): Promise<boolean> {
  return new Promise((resolve) => {
    let settled = false;
    let stop = () => {};
    const settle = (go: boolean) => {
      if (settled) return;
      settled = true;
      if (dropWaiting === drop) dropWaiting = null;
      stop();
      resolve(go);
    };
    const drop = () => settle(false);
    dropWaiting = drop;
    stop = windowReady.subscribe((ready) => {
      if (ready) settle(true);
    });
    if (settled) stop();
  });
}

// The launch was asked for outside the window: its failure names the game when the library knows it.
function showLaunchError(err: unknown, gameId: string) {
  toast(lateGameErrorText(err, get(libraryGamesById).get(gameId)?.title, 'games.errorPlayFailedFor', 'games.errorPlayFailed'), 'danger');
}

// The same launch the tray or the shortcut made, through the in-window path:
// its answer is the current state, handled as for Play pressed in the window.
async function resumeHeldLaunch(held: PendingLaunch): Promise<void> {
  if (!(await waitForWindow())) return;
  try {
    // An empty profile from a shortcut is the game's own executable, not the last profile used.
    await resume(held.gameId, () => held.profileLaunch
      ? playGameProfile(held.gameId, held.profileId ?? '')
      : launchGame(held.gameId));
  } catch (err) {
    if (errorCode(err) === 'library.already_running') return;
    console.error('resume a held-back launch', err);
    showLaunchError(err, held.gameId);
  }
}

export async function takePendingLaunch(): Promise<void> {
  let gameId = '';
  try {
    const pending = await TakePending();
    if (!pending?.gameId) return;
    gameId = pending.gameId;
    dropWaiting?.();
    if (isSavesHoldCode(pending.code)) {
      await resumeHeldLaunch(pending);
      return;
    }
    if (!EMULATOR_PROMPT_CODES.includes(pending.code)) {
      console.error('pending launch with an unknown code', pending.code);
      return;
    }
    if (!pending.platform) return;
    await resume(pending.gameId, async () => {
      if (!(await askForEmulator(pending.platform, pending.code))) return false;
      return launchGame(pending.gameId);
    });
  } catch (err) {
    console.error('emulator needed', err);
    showLaunchError(err, gameId);
  }
}

export function setWindowReady(next: boolean) {
  signedIn.set(next);
}

// An emulator prompt is asked at once, before the window is ready, as it
// always was; a launch held back by save checks waits for the window.
export function initPendingLaunch() {
  if (!inWails) return () => {};
  void takePendingLaunch();
  const off = Events.On(AppEvents.LaunchPending, () => void takePendingLaunch());
  return () => {
    off();
    dropWaiting?.();
  };
}
