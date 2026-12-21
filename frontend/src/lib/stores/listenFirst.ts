import { Events } from '@wailsio/runtime';

/** Keep the owning window's subscriptions together while its first request is in flight. */
export function subscriptions(signal?: AbortSignal) {
  const pending = new Set<() => void>();
  let closed = signal?.aborted ?? false;

  function dispose() {
    if (closed) return;
    closed = true;
    signal?.removeEventListener('abort', dispose);
    for (const stop of pending) stop();
  }

  function track(off: () => void) {
    const stop = () => {
      if (pending.delete(stop)) off();
    };
    pending.add(stop);
    if (closed) stop();
    return stop;
  }

  if (!closed) signal?.addEventListener('abort', dispose);
  return { track, dispose };
}

/**
 * Ordering helper for store initialisation: subscriptions go up before the
 * first request, so an event fired while the request is in flight is not
 * lost and a rejected request still leaves the listeners attached. When an
 * event did arrive during the request, the snapshot is requested once more
 * so that it is at least as new as what the event described.
 */
export function listenFirst(signal?: AbortSignal) {
  const { track, dispose } = subscriptions(signal);
  let seen = false;
  return {
    track,
    dispose,
    on<E extends Events.WailsEventName>(name: E, handler: Events.WailsEventCallback<E>) {
      return track(Events.On(name, (event) => {
        seen = true;
        handler(event);
      }));
    },
    async load<T>(request: () => Promise<T>): Promise<T> {
      const before = seen;
      let value = await request();
      if (!signal?.aborted && seen && !before) value = await request();
      return value;
    },
  };
}
