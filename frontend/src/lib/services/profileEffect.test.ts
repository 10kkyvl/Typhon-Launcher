import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { loadProfileEffect } from './profileEffect';

const request = vi.fn();
const signal = new AbortController().signal;
const bytes = new Uint8Array(32);
bytes.set(new TextEncoder().encode('RIFF....WEBPVP8X'));
bytes[20] = 2;
const settings = { version: 1, delayMs: 500, durationMs: 5000, fps: 15, scaleFrom: 0.78, scaleTo: 1.04 };
const reply = (b: Uint8Array<ArrayBuffer>, type: string) =>
  new Response(b, { headers: { 'Content-Type': type, 'Content-Length': String(b.length) } });
const manifest = (sha256: string, fps = 15) =>
  reply(new TextEncoder().encode(JSON.stringify({ ...settings, fps, sha256 })), 'application/json');

beforeEach(() => {
  vi.stubEnv('VITE_LOCAL_PROFILE_EFFECTS', '1');
  vi.stubGlobal('fetch', request.mockReset());
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

it('accepts a verified 60 FPS WebM, keeping the byte limit and rejecting higher rates', async () => {
  const clip = new Uint8Array([0x1a, 0x45, 0xdf, 0xa3, 0x80]);
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', clip));
  const sha256 = Array.from(hash, b => b.toString(16).padStart(2, '0')).join('');
  const video = (fps: number) => reply(new TextEncoder().encode(JSON.stringify({
    ...settings, fps, sha256, format: 'webm',
  })), 'application/json');
  request.mockResolvedValueOnce(video(61)).mockResolvedValueOnce(video(60))
    .mockResolvedValueOnce(new Response(null, { headers: { 'Content-Type': 'video/webm', 'Content-Length': '8388609' } }))
    .mockResolvedValueOnce(video(60)).mockResolvedValueOnce(reply(clip, 'video/webm'));
  await expect(loadProfileEffect('red', signal)).rejects.toThrow('settings');
  await expect(loadProfileEffect('red', signal)).rejects.toThrow('response');
  const result = await loadProfileEffect('red', signal);
  expect(result?.image.type).toBe('video/webm');
  expect(result?.fps).toBe(60);
  expect(request).toHaveBeenLastCalledWith('http://127.0.0.1:19737/assets/' + sha256 + '.webm', expect.anything());
});

it('does not make requests in normal builds or accept paths in a handle', async () => {
  expect(await loadProfileEffect('../red', signal)).toBeNull();
  vi.stubEnv('VITE_LOCAL_PROFILE_EFFECTS', '');
  expect(await loadProfileEffect('red', signal)).toBeNull();
  expect(request).not.toHaveBeenCalled();
});

it('rejects invalid settings and a damaged download without caching it', async () => {
  const id = 'a'.repeat(64);
  request.mockResolvedValueOnce(manifest(id, 500)).mockResolvedValueOnce(manifest(id))
    .mockResolvedValueOnce(reply(bytes, 'image/webp'));
  await expect(loadProfileEffect('red', signal)).rejects.toThrow('settings');
  await expect(loadProfileEffect('red', signal)).rejects.toThrow('checksum');
  expect(request).toHaveBeenCalledTimes(3);
});

it('reuses the verified image but checks new timing and revoked access on every visit', async () => {
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  const id = Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('');
  request.mockResolvedValueOnce(manifest(id)).mockResolvedValueOnce(reply(bytes, 'image/webp'))
    .mockResolvedValueOnce(manifest(id, 12)).mockResolvedValueOnce(new Response(null, { status: 204 }));
  const first = await loadProfileEffect('Red', signal);
  expect(first?.fps).toBe(15);
  const repeat = await loadProfileEffect('red', signal);
  expect(repeat?.image).toBe(first?.image);
  expect(repeat?.fps).toBe(12);
  expect(await loadProfileEffect('red', signal)).toBeNull();
  expect(request).toHaveBeenCalledTimes(4);
});
