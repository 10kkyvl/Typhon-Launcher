import { inWails } from './backend';

const unavailable = () => new Error('unavailable in browser');

export function requireDesktop(reason: () => Error = unavailable): void {
  if (!inWails) throw reason();
}

// Keep both paths lazy. A failed native call must reject, never fall
// through to preview data or a local write.
export function desktopCall<T>(invoke: () => Promise<T>, preview: () => Promise<T>): Promise<T> {
  return inWails ? invoke() : preview();
}

export async function desktopEffect(invoke: () => Promise<unknown>): Promise<void> {
  if (inWails) await invoke();
}

export function desktopListener(listen: () => () => void): () => void {
  return inWails ? listen() : () => {};
}
