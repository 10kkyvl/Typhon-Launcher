import { fireEvent } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { paintInk } from '../profile/redInk';
import RedPrint from './RedPrint.svelte';

vi.mock('../profile/redInk', () => ({
  sleeve: () => document.createElement('canvas'),
  paintInk: vi.fn(),
}));

afterEach(() => {
  vi.restoreAllMocks();
  document.documentElement.classList.remove('no-anim');
});

it('waits half a second, grows outwards at 15 fps for five seconds and stops', async () => {
  vi.useFakeTimers();

  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as CanvasRenderingContext2D);
  const { container } = renderDom(RedPrint);
  await fireEvent.load(container.querySelector('img')!);
  const canvas = container.querySelector('canvas')!;
  const scale = () => Number(canvas.style.transform.match(/scale\(([\d.]+)\)/)?.[1]);
  await vi.advanceTimersByTimeAsync(499);
  expect(paintInk).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(201);
  const first = scale();
  expect(first).toBeLessThan(1);
  await vi.advanceTimersByTimeAsync(1300);
  expect(scale()).toBeGreaterThan(first);
  const middle = scale();
  await vi.advanceTimersByTimeAsync(3499);
  expect(scale()).toBeGreaterThan(middle);
  expect(vi.mocked(paintInk).mock.calls.length).toBe(75);
  expect(canvas.getAttribute('aria-hidden')).toBe('true');
  expect(canvas.hasAttribute('tabindex')).toBe(false);
  await vi.advanceTimersByTimeAsync(1);
  expect(container.querySelector('canvas')).toBeNull();
  const draws = vi.mocked(paintInk).mock.calls.length;
  await vi.advanceTimersByTimeAsync(3200);
  expect(paintInk).toHaveBeenCalledTimes(draws);
});

it('skips the entire overlay when motion is off', () => {
  document.documentElement.classList.add('no-anim');
  const { container } = renderDom(RedPrint);
  expect(container.querySelector('canvas')).toBeNull();
});
