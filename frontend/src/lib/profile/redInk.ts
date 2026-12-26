// Coordinates are in the supplied 813px sleeve. Each stroke begins inside the lettering.
const streams = [
  { x: 246, y: 198, length: 495, lean: -5, width: 7, offset: 0.03, speed: 1.16 },
  { x: 291, y: 194, length: 220, lean: 5, width: 4, offset: 0.24, speed: 0.97 },
  { x: 330, y: 193, length: 556, lean: -4, width: 8, offset: 0.14, speed: 1.32 },
  { x: 395, y: 184, length: 316, lean: 12, width: 6, offset: 0.08, speed: 0.93 },
  { x: 452, y: 172, length: 450, lean: -7, width: 4, offset: 0.31, speed: 1.25 },
  { x: 510, y: 176, length: 540, lean: -3, width: 7, offset: 0, speed: 1.46 },
];

const clamp = (v: number) => Math.max(0, Math.min(1, v));

export function sleeve(source: HTMLImageElement) {
  const art = document.createElement('canvas');
  art.width = 520;
  art.height = 710;
  const ctx = art.getContext('2d');
  if (!ctx) return;
  ctx.drawImage(source, -150, -24);
  const pixels = ctx.getImageData(0, 0, art.width, art.height);
  const data = pixels.data;
  // Separate paper and red ink from the black ground once, before the animation starts.
  for (let i = 0; i < data.length; i += 4) {
    const x = (i / 4) % art.width + 150;
    const y = Math.floor(i / 4 / art.width) + 24;
    const red = data[i] - data[i + 1] > 24;
    if (x > 659 || (y < 65 && !red)) data[i + 3] = 0;
    else if (red) data[i + 3] = 248;
    else data[i + 3] = Math.round(data[i + 1] * 0.75);
  }
  // Restore the paper beneath the six printed tails so detached drops leave a clean gap.
  for (const { x, y, lean } of streams) {
    for (let row = y; row < 283; row++) {
      for (let col = x - 12; col <= x + 12 + Math.max(0, lean); col++) {
        const i = ((row - 24) * art.width + col - 150) * 4;
        const brow = Math.max(401 + Math.sin(row / 6), 417 - Math.max(0, row - 190) * 0.7);
        const hairline = x === 510 ? 185 + clamp((col - 504) / 10) * 9 : 181;
        const paper = col >= brow && row >= hairline;
        data[i] = data[i + 1] = data[i + 2] = 255;
        data[i + 3] = paper ? 191 : 0;
      }
    }
  }
  ctx.putImageData(pixels, 0, 0);
  return art;
}

type Stream = typeof streams[number];

function travel(stream: Stream, time: number) {
  const t = clamp((time - stream.offset) * stream.speed);
  return 10 + stream.length * (0.18 * t + 0.82 * t ** 1.78);
}

function drawStream(ctx: CanvasRenderingContext2D, stream: Stream, time: number) {
  const { x, y, lean, width, offset } = stream;
  const t = clamp((time - offset) * stream.speed);
  const distance = travel(stream, time);
  const head = width * (0.62 + 0.62 * Math.sin(t * 2.7));
  // A fixed path along the portrait keeps the deposited ink still as the tip advances.
  const center = (d: number) => x + lean * (1 - Math.exp(-d / 64))
    + Math.min(1, d / 42) * (3.1 * Math.sin(d / 39 + x) + 1.15 * Math.sin(d / 16 + y));
  const tip = center(distance);
  const bottom = y + distance;
  const wet = ctx.createLinearGradient(0, y, 0, bottom);
  wet.addColorStop(0, '#e2060c');
  wet.addColorStop(0.45, 'rgba(185, 0, 9, 0.68)');
  wet.addColorStop(0.86, 'rgba(238, 2, 16, 0.94)');
  wet.addColorStop(1, '#ef0813');
  ctx.fillStyle = wet;

  // Feather the edges of the stain behind the glossy, rounded leading bead.
  ctx.beginPath();
  const edge = (d: number, side: number) => {
    const root = Math.exp(-Math.max(0, d) / 11);
    const bead = Math.exp((d - distance) / (head * 1.65));
    const ripple = 0.09 * Math.sin(d / 17 + y) + 0.05 * Math.cos(d / 5 + x);
    const radius = width * (0.36 + ripple + 0.65 * root) * (1 - bead) + head * bead;
    ctx.lineTo(center(d) + side * radius, y + d);
  };
  for (let d = -4; d < distance; d += 3) edge(d, -1);
  ctx.arc(tip, bottom, head, Math.PI, 0, true);
  for (let d = distance; d > -4; d -= 3) edge(d, 1);
  ctx.closePath();
  ctx.save();
  ctx.shadowColor = 'rgba(223, 0, 15, 0.62)';
  ctx.shadowOffsetY = -5;
  ctx.shadowBlur = 11;
  ctx.fill();
  ctx.restore();
  ctx.globalAlpha = 0.42;
  ctx.fillStyle = '#ffac93';
  ctx.beginPath();
  ctx.ellipse(tip - head * 0.48, bottom + head * 0.15, head * 0.13, head * 0.38, -0.15, 0, 2 * Math.PI);
  ctx.fill();
  ctx.globalAlpha = 1;
}

// Flecks split off at different heights, leaving a thin vertical trace.
const flecks = [
  { parent: 0, at: 0.29, side: -11, size: 2.6 },
  { parent: 2, at: 0.52, side: 15, size: 2 },
  { parent: 3, at: 0.34, side: -8, size: 3.2 },
  { parent: 5, at: 0.19, side: 9, size: 2.1 },
  { parent: 5, at: 0.47, side: -13, size: 3.8 },
];

function drawFlecks(ctx: CanvasRenderingContext2D, time: number) {
  for (const { parent, at, side, size } of flecks) {
    const t = (time - at) / 0.36;
    if (t <= 0 || t >= 1) continue;
    const stream = streams[parent];
    const x = stream.x + stream.lean + side * Math.min(1, t * 4);
    const y = stream.y + travel(stream, at) + 150 * t + 320 * t * t;
    const tail = 8 + t * 68;
    const stain = ctx.createLinearGradient(x, y - tail, x, y);
    stain.addColorStop(0, 'rgba(191, 0, 9, 0)');
    stain.addColorStop(1, '#ef0612');
    ctx.fillStyle = stain;
    ctx.globalAlpha = Math.min(1, t * 12, (1 - t) * 4);
    ctx.beginPath();
    ctx.moveTo(x - side * 0.12, y - tail);
    ctx.quadraticCurveTo(x, y - size * 4, x + size, y);
    ctx.arc(x, y, size, 0, Math.PI);
    ctx.quadraticCurveTo(x, y - size * 5, x - side * 0.12, y - tail);
    ctx.fill();
  }
}

export function paintInk(ctx: CanvasRenderingContext2D, art: HTMLCanvasElement, progress: number) {
  ctx.clearRect(0, 0, art.width, art.height);
  ctx.drawImage(art, 0, 0);
  ctx.save();
  ctx.translate(-150, -24);
  for (const stream of streams) drawStream(ctx, stream, progress);
  drawFlecks(ctx, progress);
  ctx.restore();
}
