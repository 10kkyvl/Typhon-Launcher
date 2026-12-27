/**
 * The smallest window at the default interface scale, in CSS px: the shell's floor (96 × 60rem at
 * 10 px to the rem). The start window's minimum is the same floor at the saved scale, capped by its
 * screen's work area (`windowhandoff.StartSize` in Go); the settings store moves the minimum with
 * the scale, and the narrow-window guards measure against it.
 */
export const WINDOW_FLOOR = { width: 960, height: 600 } as const;

export interface WorkArea {
  width: number;
  height: number;
}

/**
 * The window's least size at an interface scale: the same floor in rem, in px, but never more than the
 * usable part of the window's screen, or the window could not fit on it. Where the height is capped the
 * shell's own short-window step takes over; where the width is, the shell's 96rem floor is cut.
 */
export function windowFloorAt(scale: number, workArea?: WorkArea): { width: number; height: number } {
  // In whole percent first: 960 * 1.1 is 1056.0000000000002 in floating point and would round up to 1057.
  const percent = Math.round(scale * 100);
  return {
    width: capped(Math.ceil((WINDOW_FLOOR.width * percent) / 100), workArea?.width),
    height: capped(Math.ceil((WINDOW_FLOOR.height * percent) / 100), workArea?.height),
  };
}

function capped(size: number, limit: number | undefined): number {
  return limit !== undefined && limit > 0 ? Math.min(size, Math.floor(limit)) : size;
}
