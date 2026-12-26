<script lang="ts">
  import { motionOn } from '../motion/motion';
  import { sleeve, paintInk } from '../profile/redInk';
  import cover from './red-cover.png';

  const delay = 500;
  const duration = 5000;
  const fps = 15;
  const smooth = (value: number) => {
    const x = Math.min(1, Math.max(0, value));
    return x * x * (3 - 2 * x);
  };
  let surface = $state<HTMLCanvasElement>();
  let viewport = $state<HTMLDivElement>();
  let plate = $state<HTMLCanvasElement>();
  let finished = $state(false);

  function finish() {
    finished = true;
    plate = undefined;
  }

  function load(event: Event) {
    if (finished || !(event.currentTarget instanceof HTMLImageElement)) return;
    try {
      plate = sleeve(event.currentTarget);
      if (!plate) finish();
    } catch (error) {
      console.warn('Cannot prepare profile artwork', error);
      finish();
    }
  }

  $effect(() => {
    if (!$motionOn) finish();
  });

  $effect(() => {
    const art = plate;
    const canvas = surface;
    const layer = viewport;
    if (!art || !canvas || !layer) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) {
      finish();
      return;
    }
    const start = performance.now() + delay;
    let frame = 0;
    let last = -1;
    const render = (now: number) => {
      const elapsed = now - start;
      if (elapsed >= duration) {
        finish();
        return;
      }
      frame = requestAnimationFrame(render);
      // Sample wall time so a missed frame never extends the entrance.
      const index = Math.floor(elapsed * fps / 1000);
      if (index <= last) return;
      last = index;
      const t = index * 1000 / (fps * duration);
      const entry = smooth(t / 0.08);
      const exit = smooth((t - 0.82) / 0.18);
      const scale = 0.78 + 0.15 * (1 - (1 - t) ** 9) + 0.11 * t;
      const dx = 1.2 * Math.sin(5 * t);
      const dy = 0.8 * Math.sin(4 * t);
      layer.style.opacity = String(entry * (1 - exit));
      canvas.style.opacity = String(smooth((t - 0.025) / 0.105));
      canvas.style.transform = `translate3d(${dx}%, ${dy}%, 0) scale(${scale}) rotate(${1.2 * t - 0.6}deg)`;
      paintInk(ctx, art, t);
    };
    const begin = setTimeout(() => render(performance.now()), delay);
    const deadline = setTimeout(finish, delay + duration);
    return () => {
      clearTimeout(begin);
      clearTimeout(deadline);
      cancelAnimationFrame(frame);
    };
  });
</script>

{#if !finished && $motionOn}
  <div class="print" aria-hidden="true">
    <img hidden src={cover} alt="" onload={load} onerror={finish} />
    <div class="viewport" bind:this={viewport}>
      <canvas bind:this={surface} width="520" height="710" aria-hidden="true"></canvas>
    </div>
  </div>
{/if}

<style>
  img { display: none; }
  .print {
    position: absolute;
    inset: 0;
    overflow: clip;
    border-radius: inherit;
    pointer-events: none;
    z-index: var(--z-sticky);
  }
  .viewport {
    position: sticky;
    top: 0;
    height: min(100%, calc(100vh - var(--titlebar-h) - var(--topbar-h)));
    display: grid;
    place-items: center;
    opacity: 0;
    overflow: clip;
    background: radial-gradient(ellipse 50% 82% at center, var(--scrim-strong), var(--scrim) 55%, transparent),
      linear-gradient(115deg, color-mix(in srgb, var(--danger) 16%, transparent), var(--art-scrim) 60%);
    backdrop-filter: grayscale(85%) brightness(80%);
  }
  canvas {
    position: absolute;
    height: 96%;
    width: auto;
    max-width: 100%;
    object-fit: contain;
    transform-origin: center;
  }
</style>
