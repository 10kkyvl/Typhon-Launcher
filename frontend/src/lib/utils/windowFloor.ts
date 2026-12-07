/**
 * The smallest window at the default interface scale, in CSS px: the shell's floor (96 × 60rem at
 * 10 px to the rem). main.go opens the window with the same numbers; the settings store moves the
 * minimum with the scale, and the narrow-window guards measure against it.
 */
export const WINDOW_FLOOR = { width: 960, height: 600 } as const;

/** The window's least size at an interface scale: the same floor in rem, in px. */
export function windowFloorAt(scale: number): { width: number; height: number } {
  // In whole percent first: 960 * 1.1 is 1056.0000000000002 in floating point and would round up to 1057.
  const percent = Math.round(scale * 100);
  return {
    width: Math.ceil((WINDOW_FLOOR.width * percent) / 100),
    height: Math.ceil((WINDOW_FLOOR.height * percent) / 100),
  };
}
