import { describe, expect, it } from 'vitest';
import { stageOpacity } from './stageOpacity';

describe('the stage as the page scrolls', () => {
  it('stands whole at the top of the page', () => {
    expect(stageOpacity(0)).toBe(1);
  });

  it('fades linearly as the page scrolls', () => {
    expect(stageOpacity(100)).toBeCloseTo(1 - 100 / 220, 6);
    expect(stageOpacity(110)).toBe(0.5);
  });

  it('is gone by 220 px and stays gone further down', () => {
    expect(stageOpacity(220)).toBe(0);
    expect(stageOpacity(400)).toBe(0);
  });

  it('treats an overscroll above the top and a value that is not a number as the top', () => {
    expect(stageOpacity(-40)).toBe(1);
    expect(stageOpacity(Number.NaN)).toBe(1);
  });
});
