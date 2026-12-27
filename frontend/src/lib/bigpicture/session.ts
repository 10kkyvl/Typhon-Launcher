// How long a launch Go accepted may take to show up as running before Play is offered again. A
// launch through a store URI (Steam, Epic) is accepted as soon as the URI is handed over; the game
// shows up only when the process watcher (1 s ticks) finds it, after the client has started, signed
// in and synced (macOS itself waits 15 s for a direct launch to appear). Past this window a repeat
// press is the player's call, not a duplicate.
export const LAUNCH_START_WINDOW_MS = 30_000;

interface Launch {
  confirmed: boolean;
  started: boolean;
  ended: boolean;
  expired: boolean;
  shown: Promise<void>;
  settle: () => void;
  timer?: ReturnType<typeof setTimeout>;
}

interface SessionOptions {
  launch: (id: string, resume?: () => Promise<boolean>) => Promise<boolean>;
  onReturn: (id: string) => Promise<void>;
  onReturnError: (error: unknown) => void;
}

function newLaunch(): Launch {
  let settle!: () => void;
  const shown = new Promise<void>((resolve) => { settle = resolve; });
  return { confirmed: false, started: false, ended: false, expired: false, shown, settle };
}

function release(launch: Launch) {
  if (launch.timer !== undefined) clearTimeout(launch.timer);
  launch.timer = undefined;
  launch.settle();
}

// The binding response and the session events may reach the UI in either order.
// Only a confirmed launch from this surface can bring the launcher to the front.
// A press is answered when its game shows up as running, when the launch is refused, or when the
// start window ends, so the button that made it stays busy for as long as Play is held back.
export function createBigPictureSession(options: SessionOptions) {
  const owned = new Map<string, Launch>();
  let disposed = false;

  function finish(id: string, launch: Launch) {
    if (disposed || !launch.confirmed || !launch.ended || owned.get(id) !== launch) return;
    owned.delete(id);
    void options.onReturn(id).catch((error: unknown) => {
      if (!disposed) options.onReturnError(error);
    });
  }

  function drop(id: string, launch: Launch) {
    if (owned.get(id) === launch) owned.delete(id);
    release(launch);
  }

  return {
    async launch(id: string, resume?: () => Promise<boolean>): Promise<boolean> {
      if (disposed) return false;
      const current = owned.get(id);
      if (current && !current.expired) {
        await current.shown;
        return false;
      }
      const launch = newLaunch();
      owned.set(id, launch);
      try {
        const accepted = await options.launch(id, resume);
        if (!accepted || disposed) {
          drop(id, launch);
          return false;
        }
        launch.confirmed = true;
        finish(id, launch);
        if (!launch.started) {
          launch.timer = setTimeout(() => {
            launch.expired = true;
            release(launch);
          }, LAUNCH_START_WINDOW_MS);
          await launch.shown;
        }
        return true;
      } catch (error) {
        drop(id, launch);
        throw error;
      }
    },
    observe(running: ReadonlySet<string>) {
      for (const [id, launch] of owned) {
        if (running.has(id)) {
          launch.started = true;
          release(launch);
        } else if (launch.started) launch.ended = true;
        finish(id, launch);
      }
    },
    dispose() {
      disposed = true;
      for (const launch of owned.values()) release(launch);
      owned.clear();
    },
  };
}
