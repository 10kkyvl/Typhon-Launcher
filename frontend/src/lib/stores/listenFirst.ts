import { on as subscribe, type AppEventHandler, type AppEventName } from '../events';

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
  let seen = 0;

  async function load<T>(request: () => Promise<T>): Promise<T> {
    const before = seen;
    let value = await request();
    if (!signal?.aborted && seen !== before) value = await request();
    return value;
  }

  return {
    track,
    dispose,
    load,
    async loadInto<T>(request: () => Promise<T>, apply: (value: T) => void) {
      if (signal?.aborted) return;
      const value = await load(request);
      if (!signal?.aborted) apply(value);
    },
    on<E extends AppEventName>(name: E, handler: AppEventHandler<E>) {
      return track(subscribe(name, (event) => {
        seen += 1;
        handler(event);
      }));
    },
  };
}
