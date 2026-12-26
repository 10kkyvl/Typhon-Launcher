// Coordinates are in the supplied 813px sleeve. Each stroke begins inside the lettering.
const streams = [
  { x: 246, y: 198, length: 66, lean: -2, width: 7, offset: 0.03 },
  { x: 291, y: 194, length: 44, lean: 2, width: 6, offset: 0.15 },
  { x: 330, y: 193, length: 88, lean: 3, width: 7, offset: 0.09 },
  { x: 395, y: 184, length: 60, lean: 11, width: 8, offset: 0.19 },
  { x: 452, y: 172, length: 72, lean: -2, width: 5, offset: 0.06 },
  { x: 510, y: 176, length: 108, lean: -4, width: 6, offset: 0 },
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
        const paper = col >= brow && row >= (x === 452 ? 181 : x === 510 ? 185 + clamp((col - 504) / 10) * 9 : 193);
        data[i] = data[i + 1] = data[i + 2] = 255;
        data[i + 3] = paper ? 191 : 0;
      }
    }
  }
  ctx.putImageData(pixels, 0, 0);
  return art;
}

export function paintInk(ctx: CanvasRenderingContext2D, art: HTMLCanvasElement, seconds: number) {
  ctx.clearRect(0, 0, art.width, art.height);
  ctx.drawImage(art, 0, 0);
  ctx.save();
  ctx.translate(-150, -24);
  ctx.fillStyle = '#ec0811';
  for (const { x, y, length, lean, width, offset } of streams) {
    const phase = (seconds / 1.85 + offset) % 1;
    const growth = clamp(phase / 0.57);
    const recoil = clamp((phase - 0.57) / 0.13);
    const stretch = growth ** 1.45 * (1 - recoil) ** 2;
    const h = 9 + length * stretch;
    const tip = x + lean * stretch + 2 * Math.sin(phase * Math.PI * 2);
    const r = width * (0.6 + growth * 0.5 - recoil * 0.5);
    const neck = width * (0.65 - 0.54 * stretch);
    ctx.beginPath();
    ctx.moveTo(x - width, y - 5);
    const bend = tip - 3 * stretch;
    ctx.bezierCurveTo(x - neck, y + 8, bend - neck, y + h * 0.55, tip - neck, y + h * 0.72);
    ctx.bezierCurveTo(tip - neck, y + h * 0.84, tip - r, y + h - 5, tip - r, y + h);
    ctx.bezierCurveTo(tip - r, y + h + r * 1.9, tip + r, y + h + r * 1.6, tip + r, y + h);
    ctx.bezierCurveTo(tip + r, y + h - 5, tip + neck, y + h * 0.84, tip + neck, y + h * 0.72);
    ctx.bezierCurveTo(bend + neck, y + h * 0.55, x + neck, y + 8, x + width, y - 5);
    ctx.fill();
    if (phase < 0.57) continue;
    const fall = (phase - 0.57) / 0.43;
    const dx = x + lean - 1;
    const dy = y + length + 11 + 70 * fall + 360 * fall ** 2;
    ctx.save();
    ctx.globalAlpha = 1 - clamp((fall - 0.52) / 0.48);
    ctx.beginPath();
    const radius = width * (1 - fall * 0.56);
    const tail = width * (1.3 + 3.5 * fall);
    ctx.moveTo(dx, dy - tail);
    ctx.bezierCurveTo(dx + radius, dy - tail * 0.4, dx + radius, dy - 2, dx + radius, dy);
    ctx.arc(dx, dy, radius, 0, Math.PI);
    ctx.bezierCurveTo(dx - radius, dy - 2, dx - radius, dy - tail * 0.4, dx, dy - tail);
    ctx.fill();
    ctx.restore();
  }
  ctx.restore();
}
