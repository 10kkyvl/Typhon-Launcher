import { beforeEach, describe, expect, it, vi } from 'vitest';
import { WINDOW_FLOOR, windowFloorAt } from '../utils/windowFloor';

const SetMinSize = vi.fn(async (_width: number, _height: number) => {});
const IsMaximised = vi.fn(async () => false);
const IsFullscreen = vi.fn(async () => false);
const GetScreen = vi.fn(async (): Promise<unknown> => ({}));
const ToggleFullscreen = vi.fn(async () => {});
const ToggleMaximise = vi.fn(async () => {});
vi.mock('@wailsio/runtime', () => ({ Window: { SetMinSize, IsMaximised, IsFullscreen, GetScreen, ToggleFullscreen, ToggleMaximise } }));

async function service(inWails: boolean) {
  vi.resetModules();
  vi.doMock('./backend', () => ({ inWails }));
  return import('./window');
}

beforeEach(() => {
  SetMinSize.mockClear();
  IsMaximised.mockClear();
  GetScreen.mockClear();
});

describe('window actions', () => {
  it('fills the screen and leaves it through the window’s own toggle, not through maximise', async () => {
    ToggleFullscreen.mockClear();
    ToggleMaximise.mockClear();
    const { windowAction } = await service(true);
    await windowAction('toggleFullscreen');
    expect(ToggleFullscreen).toHaveBeenCalledTimes(1);
    expect(ToggleMaximise).not.toHaveBeenCalled();
  });
});

describe('the window’s full size', () => {
  it.each([
    [false, false, false],
    [true, false, true],
    [false, true, true],
  ])('maximised %s, fullscreen %s: full size %s', async (maximised, fullscreen, full) => {
    IsMaximised.mockResolvedValueOnce(maximised);
    IsFullscreen.mockResolvedValueOnce(fullscreen);
    const { isWindowFullSize } = await service(true);
    await expect(isWindowFullSize()).resolves.toBe(full);
  });

  it('is never full size in a browser preview', async () => {
    const { isWindowFullSize } = await service(false);
    await expect(isWindowFullSize()).resolves.toBe(false);
    expect(IsMaximised).not.toHaveBeenCalled();
  });
});

describe('the window’s least size', () => {
  it('asks the window for it in the app', async () => {
    const { setWindowMinSize } = await service(true);
    await setWindowMinSize(1200, 750);
    expect(SetMinSize).toHaveBeenCalledWith(1200, 750);
  });

  it('does nothing in a browser preview, which has no window', async () => {
    const { setWindowMinSize } = await service(false);
    await expect(setWindowMinSize(1200, 750)).resolves.toBeUndefined();
    expect(SetMinSize).not.toHaveBeenCalled();
  });

  it('passes a refusal on to the caller', async () => {
    SetMinSize.mockRejectedValueOnce(new Error('no window'));
    const { setWindowMinSize } = await service(true);
    await expect(setWindowMinSize(960, 600)).rejects.toThrow('no window');
  });

  it('is the 960 × 600 floor at the default scale and the same floor in rem at every scale the settings offer, in whole px', () => {
    expect(windowFloorAt(1)).toEqual(WINDOW_FLOOR);
    expect([0.9, 1.1, 1.25].map((scale) => windowFloorAt(scale))).toEqual([
      { width: 864, height: 540 },
      { width: 1056, height: 660 },
      { width: 1200, height: 750 },
    ]);
  });

  // Work areas in logical px: 1920 × 1080 at 150 % less a 40 px taskbar is 1280 × 680; 1366 × 768 less
  // its taskbar about 1366 × 728; 1920 × 1080 at 200 % is 960 × 520.
  it.each([
    [1.25, { width: 1280, height: 680 }, { width: 1200, height: 680 }],
    [1.25, { width: 1366, height: 728 }, { width: 1200, height: 728 }],
    [1.25, { width: 960, height: 520 }, { width: 960, height: 520 }],
    [1, { width: 1366, height: 728 }, { width: 960, height: 600 }],
    [1, { width: 2560, height: 1400 }, { width: 960, height: 600 }],
    [1.1, { width: 1280.6, height: 659.5 }, { width: 1056, height: 659 }],
  ])('at scale %s never exceeds the screen’s work area %o', (scale, workArea, floor) => {
    expect(windowFloorAt(scale, workArea)).toEqual(floor);
  });

  it('ignores a work area the screen did not report', () => {
    expect(windowFloorAt(1.25, { width: 0, height: 0 })).toEqual({ width: 1200, height: 750 });
  });
});

describe('the window’s work area', () => {
  it('is the usable part of the window’s own screen', async () => {
    GetScreen.mockResolvedValueOnce({ WorkArea: { X: 0, Y: 0, Width: 1280, Height: 680 }, Size: { Width: 1280, Height: 720 } });
    const { windowWorkArea } = await service(true);
    await expect(windowWorkArea()).resolves.toEqual({ width: 1280, height: 680 });
  });

  // Wails hands the per-window screen on macOS in device px in both rects (points times the backing
  // factor); on Windows WorkArea is already in DIP and differs from PhysicalWorkArea.
  it.each([
    ['macOS at 2x, both rects in device px', { Width: 2940, Height: 1760 }, { Width: 2940, Height: 1760 }, 2, { width: 1470, height: 880 }],
    ['Windows at 150 %, WorkArea already in DIP', { Width: 1280, Height: 672 }, { Width: 1920, Height: 1008 }, 1.5, { width: 1280, height: 672 }],
    ['macOS with no physical area', { Width: 1200, Height: 700 }, null, 2, { width: 1200, height: 700 }],
    ['any screen at 1x', { Width: 1366, Height: 728 }, { Width: 1366, Height: 728 }, 1, { width: 1366, height: 728 }],
    ['a screen that reports no factor', { Width: 1366, Height: 728 }, { Width: 1366, Height: 728 }, 0, { width: 1366, height: 728 }],
    ['a screen that omits the factor', { Width: 1366, Height: 728 }, { Width: 1366, Height: 728 }, undefined, { width: 1366, height: 728 }],
  ])('is in CSS px for %s', async (_shape, workArea, physical, scaleFactor, expected) => {
    GetScreen.mockResolvedValueOnce({
      WorkArea: { X: 0, Y: 0, ...workArea },
      PhysicalWorkArea: physical && { X: 0, Y: 0, ...physical },
      ScaleFactor: scaleFactor,
    });
    const { windowWorkArea } = await service(true);
    await expect(windowWorkArea()).resolves.toEqual(expected);
  });

  it.each([null, {}, { WorkArea: null }, { WorkArea: { Width: 0, Height: 640 } }])(
    'ignores a screen without a usable area (%j), including Wails server mode',
    async (screen) => {
      GetScreen.mockResolvedValueOnce(screen);
      const { windowWorkArea } = await service(true);
      await expect(windowWorkArea()).resolves.toBeUndefined();
    },
  );

  it('is unknown in a browser preview', async () => {
    const { windowWorkArea } = await service(false);
    await expect(windowWorkArea()).resolves.toBeUndefined();
    expect(GetScreen).not.toHaveBeenCalled();
  });

  it('passes a failed read on to the caller', async () => {
    GetScreen.mockRejectedValueOnce(new Error('no screen'));
    const { windowWorkArea } = await service(true);
    await expect(windowWorkArea()).rejects.toThrow('no screen');
  });
});
