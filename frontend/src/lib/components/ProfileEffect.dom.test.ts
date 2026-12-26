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

function mockMotion(node: HTMLElement) {
  const cancel = vi.fn();
  const animate = vi.fn((_frames: Keyframe[], _options: KeyframeAnimationOptions) => ({ cancel }));
  Object.defineProperty(node, 'animate', { value: animate, configurable: true });
  Object.defineProperty(node.parentElement!, 'animate', { value: vi.fn(() => ({ cancel })), configurable: true });
  return { animate, cancel };
}

function prepare(video = false) {
  vi.useFakeTimers();
  const revoke = vi.fn();
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = vi.fn(() => 'blob:local');
    static revokeObjectURL = revoke;
  });
  vi.mocked(loadProfileEffect).mockResolvedValue({
    version: 1, sha256: 'a'.repeat(64), image: new Blob([], { type: video ? 'video/webm' : 'image/webp' }), delayMs: 500, durationMs: 5000,
    fps: video ? 60 : 15, scaleFrom: 0.78, scaleTo: 1.04,
  });
  return revoke;
}

function mockMedia() {
  const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
  vi.spyOn(HTMLVideoElement.prototype, 'videoWidth', 'get').mockReturnValue(520);
  vi.spyOn(HTMLVideoElement.prototype, 'videoHeight', 'get').mockReturnValue(710);
  return { play, pause };
}

it('buffers muted video during the delay, plays once and releases the decoder on exit', async () => {
  const revoke = prepare(true);
  const { play, pause } = mockMedia();
  const view = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(100);
  const video = view.container.querySelector('video')!;
  expect(video).toBeTruthy();
  expect(video.muted).toBe(true);
  expect(video.loop).toBe(false);
  const { animate, cancel } = mockMotion(video);
  await fireEvent.loadedData(video);
  await vi.advanceTimersByTimeAsync(399);
  expect(play).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1);
  expect(play).toHaveBeenCalledOnce();
  await vi.advanceTimersByTimeAsync(500);
  const [frames, options] = animate.mock.calls[0];
  expect(frames).toHaveLength(301);
  expect(options.duration).toBe(5000);
  // Keep the video composited during the fade so the first frames can be presented.
  expect(Number(frames[0].opacity)).toBeGreaterThan(0);
  expect(Number(frames[0].opacity)).toBeLessThan(1 / 255);
  expect(frames[0].easing).toBe('linear');
  expect(frames[0].transform).toContain('scale(0.78)');
  expect(frames[300].transform).toContain('scale(1.04)');
  view.unmount();
  expect(cancel).toHaveBeenCalled();
  expect(pause).toHaveBeenCalled();
  expect(video.hasAttribute('src')).toBe(false);
  expect(revoke).toHaveBeenCalledOnce();
});

it('drops a blocked video without leaving a dark overlay and retries on re-entry', async () => {
  const revoke = prepare(true);
  const { play } = mockMedia();
  play.mockRejectedValueOnce(new Error('blocked'));
  const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
  const view = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(100);
  await fireEvent.loadedData(view.container.querySelector('video')!);
  await vi.advanceTimersByTimeAsync(450);
  expect(view.container.querySelector('.print')).toBeNull();
  expect(warning).toHaveBeenCalledWith(expect.any(String), expect.any(Error));
  expect(revoke).toHaveBeenCalledOnce();
  view.unmount();
  const retry = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(100);
  expect(retry.container.querySelector('video')).toBeTruthy();
  retry.unmount();
});

it('waits for the configured delay, plays once for five seconds and frees the image', async () => {
  const revoke = prepare();
  const { container } = renderDom(ProfileEffect, { owner: 'red' });
  await vi.advanceTimersByTimeAsync(499);
  expect(container.querySelector('img')).toBeNull();
  await vi.advanceTimersByTimeAsync(1);
  const image = container.querySelector('img')!;
  expect(image.alt).toBe('');
  expect(image.closest('[aria-hidden="true"]')).toBeTruthy();
  const { animate } = mockMotion(image);
  await fireEvent.load(image);
  const [frames] = animate.mock.calls[0];
  expect(frames).toHaveLength(76);
  expect(frames[0].transform).toContain('scale(0.78)');
  expect(frames[74].transform).toContain('scale(1.0');
  expect(frames[30].easing).toBe('step-end');
  await vi.advanceTimersByTimeAsync(4999);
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
