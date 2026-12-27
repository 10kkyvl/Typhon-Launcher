import { describe, expect, it } from 'vitest';
import { centerOffset, clampOffset, clampZoom, coverScale, cropRect, cropSource, resizeView, zoomAround, type CropView } from './crop';

function view(patch: Partial<CropView> = {}): CropView {
  return { viewport: 300, width: 600, height: 300, zoom: 1, offsetX: -150, offsetY: 0, ...patch };
}

describe('coverScale', () => {
  it.each([
    [300, 600, 300, 1],
    [300, 300, 600, 1],
    [300, 1200, 600, 0.5],
    [300, 150, 150, 2],
  ])('viewport %i over %ix%i', (viewport, width, height, expected) => {
    expect(coverScale(viewport, width, height)).toBe(expected);
  });

  it.each([
    [0, 600, 300],
    [300, 0, 300],
    [300, 600, 0],
    [300, -1, 300],
  ])('refuses degenerate input %i %i %i', (viewport, width, height) => {
    expect(coverScale(viewport, width, height)).toBe(0);
  });
});

describe('clampOffset', () => {
  it('keeps the viewport covered', () => {
    expect(clampOffset(50, 600, 300)).toBe(0);
    expect(clampOffset(-400, 600, 300)).toBe(-300);
    expect(clampOffset(-100, 600, 300)).toBe(-100);
  });

  it('centers an image smaller than the viewport', () => {
    expect(clampOffset(-100, 200, 300)).toBe(centerOffset(200, 300));
  });
});

describe('clampZoom', () => {
  it.each([
    [0.2, 1],
    [1, 1],
    [2.5, 2.5],
    [9, 4],
    [Number.NaN, 1],
  ])('%o becomes %o', (zoom, expected) => {
    expect(clampZoom(zoom)).toBe(expected);
  });
});

describe('zoomAround', () => {
  it('keeps the anchor point in place', () => {
    const next = zoomAround(view(), 2, 150, 150);
    expect(next.zoom).toBe(2);
    expect(next.offsetX).toBe(-450);
    expect(next.offsetY).toBe(-150);
  });

  it('clamps the offset so no empty edge appears', () => {
    const next = zoomAround(view({ offsetX: 0, offsetY: 0 }), 2, 0, 0);
    expect(next.offsetX).toBe(0);
    expect(next.offsetY).toBe(0);
    expect(zoomAround(view(), 4, 150, 150).zoom).toBe(4);
    expect(zoomAround(view(), 40, 150, 150).zoom).toBe(4);
  });

  it('leaves a degenerate view untouched', () => {
    const degenerate = view({ width: 0 });
    expect(zoomAround(degenerate, 2, 0, 0)).toEqual(degenerate);
  });
});

describe('cropSource', () => {
  it('takes the centered square of a landscape image', () => {
    expect(cropSource(view())).toEqual({ sx: 150, sy: 0, size: 300 });
  });

  it('takes the centered square of a portrait image', () => {
    expect(cropSource(view({ width: 300, height: 900, offsetX: 0, offsetY: -300 }))).toEqual({
      sx: 0,
      sy: 300,
      size: 300,
    });
  });

  it('shrinks the source square as the zoom grows', () => {
    expect(cropSource(view({ zoom: 2, offsetX: -300, offsetY: -150 }))).toEqual({ sx: 150, sy: 75, size: 150 });
  });

  it('never reads outside the image', () => {
    const out = cropSource(view({ offsetX: 5000, offsetY: -5000 }));
    expect(out.sx).toBe(0);
    expect(out.sy).toBe(0);
    expect(out.size).toBe(300);
  });

  it('reports nothing for a degenerate view', () => {
    expect(cropSource(view({ height: 0 }))).toEqual({ sx: 0, sy: 0, size: 0 });
  });
});

describe('cropRect', () => {
  it('rounds the source square to whole pixels', () => {
    const view = { viewport: 300, width: 401, height: 401, zoom: 1.3, offsetX: -12.4, offsetY: -8.6 };
    const rect = cropRect(view);
    expect(Number.isInteger(rect.x)).toBe(true);
    expect(Number.isInteger(rect.y)).toBe(true);
    expect(Number.isInteger(rect.size)).toBe(true);
  });

  it('describes the centered square of an unzoomed image', () => {
    expect(cropRect({ viewport: 300, width: 1200, height: 600, zoom: 1, offsetX: -150, offsetY: 0 })).toEqual({
      x: 300,
      y: 0,
      size: 600,
    });
  });

  it('never reaches outside the image', () => {
    const rect = cropRect({ viewport: 300, width: 400, height: 400, zoom: 1, offsetX: -9999, offsetY: -9999 });
    expect(rect.x + rect.size).toBeLessThanOrEqual(400);
    expect(rect.y + rect.size).toBeLessThanOrEqual(400);
  });
});

describe('resizeView', () => {
  // The square follows the window's height: 292 px in a 700 px window, 370 px once it is maximised.
  const framed = { viewport: 292, width: 600, height: 400, zoom: 1.5, offsetX: -120, offsetY: -95 };

  it('keeps the framing when the square grows or shrinks', () => {
    const before = cropSource(framed);
    for (const size of [370, 200, 292]) {
      const after = cropSource(resizeView(framed, size));
      expect(after.sx).toBeCloseTo(before.sx, 9);
      expect(after.sy).toBeCloseTo(before.sy, 9);
      expect(after.size).toBeCloseTo(before.size, 9);
    }
  });

  it('keeps a centred picture centred', () => {
    const centred = { ...framed, zoom: 1, offsetX: centerOffset(438, 292), offsetY: 0 };
    const grown = resizeView(centred, 370);
    expect(grown).toEqual({ ...centred, viewport: 370, offsetX: centerOffset(555, 370), offsetY: 0 });
  });

  it('keeps the square covered', () => {
    const atEdge = { ...framed, zoom: 1, offsetX: -146, offsetY: 0 };
    const grown = resizeView(atEdge, 370);
    expect(grown.offsetX).toBeCloseTo(-185, 9);
    expect(clampOffset(grown.offsetX, 555, 370)).toBe(grown.offsetX);
  });

  it('takes the first size as it is, with nothing to rescale from', () => {
    const first = resizeView({ ...framed, viewport: 0, offsetX: 0, offsetY: 0 }, 292);
    expect(first).toEqual({ ...framed, viewport: 292, offsetX: 0, offsetY: 0 });
    expect(resizeView({ ...framed, width: 0 }, 370)).toEqual({ ...framed, width: 0, viewport: 370 });
  });
});
