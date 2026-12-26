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
