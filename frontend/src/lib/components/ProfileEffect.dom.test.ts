import { fireEvent } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { loadProfileEffect } from '../services/profileEffect';
import ProfileEffect from './ProfileEffect.svelte';

vi.mock('../services/profileEffect', () => ({ loadProfileEffect: vi.fn() }));

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.mocked(loadProfileEffect).mockReset();
  document.documentElement.classList.remove('no-anim');
});

function prepare() {
  vi.useFakeTimers();
  const revoke = vi.fn();
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = vi.fn(() => 'blob:local');
    static revokeObjectURL = revoke;
  });
  vi.mocked(loadProfileEffect).mockResolvedValue({
    version: 1, sha256: 'a'.repeat(64), image: new Blob(), delayMs: 500, durationMs: 5000,
    fps: 15, scaleFrom: 0.78, scaleTo: 1.04,
  });
  return revoke;
}

it('waits for the configured delay, plays once for five seconds and frees the image', async () => {
  const revoke = prepare();
  const { container } = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(499);
  expect(container.querySelector('img')).toBeNull();
  await vi.advanceTimersByTimeAsync(1);
  const image = container.querySelector('img')!;
  expect(image.alt).toBe('');
  expect(image.closest('[aria-hidden="true"]')).toBeTruthy();
  await fireEvent.load(image);
  const scale = () => Number(image.style.transform.match(/scale\(([\d.]+)\)/)?.[1]);
  expect(scale()).toBe(0.78);
  await vi.advanceTimersByTimeAsync(4999);
  expect(scale()).toBeGreaterThan(1);
  expect(image.isConnected).toBe(true);
  await vi.advanceTimersByTimeAsync(1);
  expect(image.isConnected).toBe(false);
  expect(revoke).toHaveBeenCalledWith('blob:local');
});

it('cancels a pending request on leave and skips it entirely with reduced motion', async () => {
  prepare();
  const view = renderDom(ProfileEffect, { owner: 'red' });
  const [, signal] = vi.mocked(loadProfileEffect).mock.calls[0];
  view.unmount();
  expect(signal.aborted).toBe(true);
  document.documentElement.classList.add('no-anim');
  renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(3000);
  expect(loadProfileEffect).toHaveBeenCalledOnce();
  expect(URL.createObjectURL).not.toHaveBeenCalled();
});

it('removes the layer after decode failure and permits a new visit', async () => {
  const revoke = prepare();
  const view = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(500);
  await fireEvent.error(view.container.querySelector('img')!);
  expect(view.container.querySelector('.print')).toBeNull();
  expect(revoke).toHaveBeenCalledOnce();
  view.unmount();
  const retry = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(500);
  expect(retry.container.querySelector('img')).toBeTruthy();
});
