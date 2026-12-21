import { vi } from 'vitest';

interface Observer {
  changed(): void;
  watches(element: Element): boolean;
}
const observers = new Set<Observer>();

/** What a browser does when `element` changes size: every observer watching it is called. */
export function resized(element: Element): void {
  for (const observer of observers) if (observer.watches(element)) observer.changed();
}

export function stubResizeObserver(): void {
  // jsdom has no ResizeObserver; the toast region measures the stack and the dialog's panel with one.
  observers.clear();
  vi.stubGlobal('ResizeObserver', class {
    #watched = new Set<Element>();
    constructor(readonly changed: () => void) {
      observers.add(this);
    }
    observe(element: Element) {
      this.#watched.add(element);
    }
    unobserve(element: Element) {
      this.#watched.delete(element);
    }
    disconnect() {
      this.#watched.clear();
    }
    watches(element: Element) {
      return this.#watched.has(element);
    }
  });
}
