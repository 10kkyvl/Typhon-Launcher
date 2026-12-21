import { AppEvents, on } from '../events';
import { writable, type Readable } from 'svelte/store';
import { inWails } from '../services/backend';
import { getHandoffInfo, handoffRendered, paintHiddenHandoff, type HandoffInfo } from '../services/selfupdate';
import { announceUpdated } from './selfupdate';
import { releaseShow, takeOverShow } from './updateShow';

/**
 * The successor's side of a seamless restart. Go starts it hidden beside the old launcher, holds its
 * services back until the old one has exited, and shows its window in the old one's place once told
 * the first frame is on screen (HandoffRendered). In order:
 *
 * 1. `loadHandoff` (main.ts, before the app mounts): Go says whether this launcher is a successor;
 *    if so the show is taken over on the old launcher's clock and held.
 * 2. `curtainDrawn` (UpdateShow, every frame drawn with the curtain closed): after two more animation
 *    frames and a bounded wait for the caption fonts, Go is told once. A hidden WKWebView can
 *    confirm a native paint when animation frames are suspended.
 * 3. The show is released when both have happened: Go says the old launcher is gone and the
 *    held-back services have started (`launcher:handoff_done`), and the shell has its first data
 *    (`setShellReady`, App.svelte). Then the show plays its finish and the result is said.
 *
 * Until `launcher:handoff_done` a held-back service answers as if it had never started (an empty
 * list, or an error outside the error contract), so the stores that read one are started through
 * `afterHandoff`: at once in an ordinary start, after that event in a successor.
 *
 * Nothing here keeps time for truth. A successor whose old launcher does not exit stays held behind
 * the curtain: Go does not end it, it goes on waiting (waitForOldLauncher) and says so once
 * (`launcher:handoff_waiting`, or `waiting` in HandoffInfo for a page loaded after that), and the
 * show says it in `handoffWaiting`'s words. One that never reports is rolled back by the old launcher.
 */

let successor: HandoffInfo | null = null;
let reported = false;
let oldGone = false;
let shellReady = false;
let heardWaiting = false;
let offDone: (() => void) | null = null;
let offWaiting: (() => void) | null = null;
let held: Array<() => void> = [];

const waiting = writable(false);
/** A successor's old launcher is still shutting down, by Go's word, and has not gone yet. */
export const handoffWaiting: Readable<boolean> = { subscribe: waiting.subscribe };

type Frame = (next: () => void) => unknown;

export async function loadHandoff(): Promise<HandoffInfo | null> {
  if (!inWails) return null;
  stopListening();
  successor = null;
  reported = false;
  oldGone = false;
  heardWaiting = false;
  waiting.set(false);
  held = [];
  // Listen before asking: Go may finish, or say it waits, between the answer and a subscription made
  // after it.
  offDone = on(AppEvents.LauncherHandoffDone, () => {
    oldGone = true;
    waiting.set(false);
    startHeld();
    settle();
  });
  offWaiting = on(AppEvents.LauncherHandoffWaiting, () => {
    if (oldGone) return;
    heardWaiting = true;
    if (successor) waiting.set(true);
  });
  let info: HandoffInfo;
  try {
    info = await getHandoffInfo();
  } catch (err) {
    // Without Go's answer this start is an ordinary one: a successor that cannot tell is never shown
    // and the old launcher rolls back when its time is up.
    console.error('read the update hand-over', err);
    stopListening();
    return null;
  }
  if (!info.active) {
    stopListening();
    return null;
  }
  successor = info;
  takeOverShow(info.phaseStart, info.version, info.background);
  if (!oldGone && (info.waiting || heardWaiting)) waiting.set(true);
  return info;
}

export function curtainDrawn(frame: Frame = (next) => requestAnimationFrame(next)): void {
  if (!successor || reported) return;
  reported = true;
  const owner = successor;
  let sent = false;
  let fallback: ReturnType<typeof setTimeout> | undefined;
  const report = () => {
    if (sent || successor !== owner) return;
    sent = true;
    clearTimeout(fallback);
    handoffRendered().catch((err: unknown) => {
      // The window is still hidden, so there is no one to tell; Go's own time limit rolls back.
      console.error('report the first frame of the update hand-over', err);
    });
  };

  // The fallback font can wrap the caption onto a different number of lines.
  // Check after layout, but never let a slow font block the restart.
  const fontWait = 500;
  const deadline = performance.now() + fontWait;
  const reveal = () => {
    if (sent || successor !== owner) return;
    if (typeof document !== 'undefined' && document.fonts?.status === 'loading' && performance.now() < deadline) {
      frame(reveal);
      return;
    }
    report();
  };
  frame(() => frame(reveal));

  // A locked Mac can suspend both frames. The timeout only requests a draw.
  // WebKit must actually finish it, or the ordinary frames must resume.
  if (typeof document !== 'undefined' && !sent) {
    fallback = setTimeout(async () => {
      if (sent || successor !== owner || !document.hidden) return;
      try {
        if (await paintHiddenHandoff()) report();
      } catch (err) {
        console.error('paint the hidden update window', err);
      }
    }, fontWait);
  }
}

type StoreStart = (signal: AbortSignal) => unknown;

// A store can subscribe synchronously and return its cleanup after the first
// snapshot. Stop listening on unmount even if the snapshot is still pending.
export function startStore(start: StoreStart): () => void {
  const controller = new AbortController();
  let dispose: (() => void) | undefined;
  function keep(answer: unknown) {
    if (typeof answer !== 'function') return;
    if (controller.signal.aborted) answer();
    else dispose = answer as () => void;
  }

  const answer = start(controller.signal);
  if (answer instanceof Promise) {
    void answer.then(keep).catch((err) => console.error('start store', start.name, err));
  } else {
    keep(answer);
  }

  return () => {
    if (controller.signal.aborted) return;
    controller.abort();
    dispose?.();
  };
}

/** Start when the predecessor has released its services, or cancel the wait on unmount. */
export function afterHandoff(start: StoreStart): () => void {
  if (!successor || oldGone) return startStore(start);
  let dispose: (() => void) | undefined;
  let closed = false;
  const run = () => {
    if (!closed) dispose = startStore(start);
  };
  held.push(run);
  return () => {
    closed = true;
    held = held.filter((other) => other !== run);
    dispose?.();
  };
}

function startHeld() {
  const waiting = held;
  held = [];
  for (const run of waiting) {
    try {
      run();
    } catch (err) {
      // One store that fails to start must not keep the others, or the show's end, waiting.
      console.error('start a store held back by the update hand-over', err);
    }
  }
}

export function setShellReady(ready: boolean): void {
  shellReady = ready;
  settle();
}

function settle() {
  if (!successor || !oldGone || !shellReady) return;
  const { version } = successor;
  successor = null;
  stopListening();
  announceUpdated(version);
  releaseShow();
}

function stopListening() {
  offDone?.();
  offDone = null;
  offWaiting?.();
  offWaiting = null;
}
