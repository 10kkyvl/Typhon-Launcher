/**
 * Wails includes Go's empty string in every generated string enum. Require
 * named values only for the fields that have no empty state in the UI.
 */
export function hasEnumFields<T, K extends keyof T>(
  data: T,
  ...keys: K[]
): data is T & { [P in K]-?: Exclude<T[P], '' | null | undefined> } {
  return keys.every((key) => !!data[key]);
}
