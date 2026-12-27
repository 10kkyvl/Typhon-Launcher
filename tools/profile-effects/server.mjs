// Local QA only. Reload assignments on every visit, never accept paths from a client.
import { createHash } from 'node:crypto';
import { readFile, stat } from 'node:fs/promises';
import { createServer } from 'node:http';

const host = '127.0.0.1';
const port = 19737;
const origin = 'http://wails.localhost';
const read = name => readFile(new URL(name, import.meta.url));

// Reuse the last file while still checking for edits on each request.
let last;
async function artwork(file) {
  const format = /^[a-z0-9_-]+\.(webp|webm)$/.exec(file)?.[1];
  if (!format) throw Error('Unexpected artwork filename');
  const info = await stat(new URL(file, import.meta.url), { bigint: true });
  if (!info.isFile() || info.size > 8n * 1024n * 1024n) throw Error('Invalid artwork size');
  const key = [file, info.ino, info.size, info.mtimeNs, info.ctimeNs].join(':');
  if (last?.key === key) return last;
  const bytes = await read(file);
  const sha256 = createHash('sha256').update(bytes).digest('hex');
  last = { key, format, sha256, bytes };
  return last;
}

createServer(async (req, res) => {
  const path = req.url;
  const send = (status, type, body, cache = 'no-store') => {
    console.log(new Date().toISOString(), status, path, body?.length ?? 0);
    res.writeHead(status, {
      'Access-Control-Allow-Origin': origin,
      'Cache-Control': cache,
      'Content-Type': type,
      'X-Content-Type-Options': 'nosniff',
      'Content-Length': body?.length ?? 0,
    });
    res.end(body);
  };
  if (req.headers.host !== host + ':' + port || (req.headers.origin && req.headers.origin !== origin)) {
    return send(403, 'text/plain');
  }
  if (req.method !== 'GET') return send(405, 'text/plain');
  try {
    const profiles = JSON.parse(await read('profiles.json'));
    const name = /^\/profiles\/([a-z0-9_-]{1,64})$/.exec(path)?.[1];
    const asset = /^\/assets\/([a-f0-9]{64})\.(webp|webm)$/.exec(path);
    if (!name && !asset) return send(404, 'text/plain');
    if (name && !Object.hasOwn(profiles, name)) return send(204, 'text/plain');
    for (const effect of name ? [profiles[name]] : Object.values(profiles)) {
      const { file, delayMs, durationMs, fps, scaleFrom, scaleTo } = effect;
      const { bytes, sha256, format } = await artwork(file);
      if (name) {
        const body = JSON.stringify({ version: 1, format, sha256, delayMs, durationMs, fps, scaleFrom, scaleTo });
        return send(200, 'application/json', Buffer.from(body));
      }
      if (asset[1] === sha256 && asset[2] === format) {
        const type = format === 'webm' ? 'video/webm' : 'image/webp';
        return send(200, type, bytes, 'public, max-age=31536000, immutable');
      }
    }
    send(404, 'text/plain');
  } catch (error) {
    console.error(error);
    send(503, 'text/plain');
  }
}).listen(port, host, () => console.log('Profile effects listening on', host, port));
