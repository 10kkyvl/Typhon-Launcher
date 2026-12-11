import { beforeEach, describe, expect, it, vi } from 'vitest';
import { WINDOW_FLOOR, windowFloorAt } from '../utils/windowFloor';

const SetMinSize = vi.fn(async (_width: number, _height: number) => {});
const IsMaximised = vi.fn(async () => false);
const IsFullscreen = vi.fn(async () => false);
vi.mock('@wailsio/runtime', () => ({ Window: { SetMinSize, IsMaximised, IsFullscreen } }));

async function service(inWails: boolean) {
  vi.resetModules();
  vi.doMock('./backend', () => ({ inWails }));
  return import('./window');
}

beforeEach(() => {
  SetMinSize.mockClear();
  IsMaximised.mockClear();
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
    expect([0.9, 1.1, 1.25].map(windowFloorAt)).toEqual([
      { width: 864, height: 540 },
      { width: 1056, height: 660 },
      { width: 1200, height: 750 },
    ]);
  });
});
