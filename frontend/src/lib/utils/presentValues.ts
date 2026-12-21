export function presentValues<T>(entries: Record<string, T | null | undefined>): Record<string, T> {
  return Object.fromEntries(Object.entries(entries).filter((pair): pair is [string, T] => pair[1] != null));
}
