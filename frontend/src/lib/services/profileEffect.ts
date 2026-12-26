const origin = 'http://127.0.0.1:19737';
const maxBytes = 8 * 1024 * 1024;

interface Manifest {
  version: 1;
  format?: 'webp' | 'webm';
  sha256: string;
  delayMs: number;
  durationMs: number;
  fps: number;
  scaleFrom: number;
  scaleTo: number;
}

export type ProfileEffect = Manifest & { image: Blob };

function valid(value: unknown): value is Manifest {
  if (!value || typeof value !== 'object') return false;
  const m = value as Partial<Manifest>;
  const within = (n: unknown, min: number, max: number) => typeof n === 'number' && n >= min && n <= max;
  return m.version === 1 && (m.format === undefined || m.format === 'webp' || m.format === 'webm') &&
    typeof m.sha256 === 'string' && /^[a-f0-9]{64}$/.test(m.sha256) &&
    within(m.delayMs, 0, 1000) && within(m.durationMs, 500, 10000) &&
    Number.isInteger(m.fps) && within(m.fps, 1, 60) &&
    within(m.scaleFrom, 0.5, 1.5) && within(m.scaleTo, 0.5, 1.5);
}

async function read(response: Response, type: string, limit: number) {
  const size = Number(response.headers.get('content-length'));
  if (response.status !== 200 || response.headers.get('content-type') !== type ||
      !Number.isInteger(size) || size <= 0 || size > limit || response.headers.has('content-encoding')) {
    await response.body?.cancel();
    throw Error('Invalid profile effect response: ' + response.status);
  }
  const bytes = await response.arrayBuffer();
  if (bytes.byteLength !== size) throw Error('Incomplete profile effect');
  return bytes;
}

// Recheck the assignment every time. Only immutable verified artwork is reusable.
let recent: Pick<ProfileEffect, 'sha256' | 'image'> | undefined;

export async function loadProfileEffect(owner: string, signal: AbortSignal): Promise<ProfileEffect | null> {
  if (import.meta.env.VITE_LOCAL_PROFILE_EFFECTS !== '1' || !/^[a-z0-9_-]{1,64}$/i.test(owner)) return null;
  const options: RequestInit = { signal, credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer' };
  const response = await fetch(origin + '/profiles/' + owner.toLowerCase(), { ...options, cache: 'no-store' });
  if (response.status === 204) return null;
  const raw = await read(response, 'application/json', 2048);
  const m: unknown = JSON.parse(new TextDecoder().decode(raw));
  if (!valid(m)) throw Error('Invalid profile effect settings');
  const format = m.format ?? 'webp';
  const mime = format === 'webm' ? 'video/webm' : 'image/webp';
  if (recent?.sha256 === m.sha256 && recent.image.type === mime) return { ...m, image: recent.image };

  const url = origin + '/assets/' + m.sha256 + '.' + format;
  const imageResponse = await fetch(url, { ...options, cache: 'force-cache' });
  const bytes = await read(imageResponse, mime, maxBytes);
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  const actual = Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('');
  if (actual !== m.sha256) throw Error('Profile effect checksum mismatch');
  const header = new DataView(bytes);
  if (format === 'webm') {
    if (bytes.byteLength < 4 || header.getUint32(0) !== 0x1a45dfa3) throw Error('Expected a WebM container');
  } else if (bytes.byteLength < 30 || header.getUint32(0) !== 0x52494646 || header.getUint32(8) !== 0x57454250 ||
      header.getUint32(12) !== 0x56503858 || !(header.getUint8(20) & 2) ||
      (header.getUint32(24, true) & 0xffffff) >= 2048 || (header.getUint32(26, true) >>> 8) >= 2048) {
    throw Error('Expected a bounded animated WebP');
  }
  signal.throwIfAborted();
  const image = new Blob([bytes], { type: mime });
  recent = { sha256: m.sha256, image };
  return { ...m, image };
}
