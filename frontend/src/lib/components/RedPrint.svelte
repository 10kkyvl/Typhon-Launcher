<script lang="ts">
  import { motionOn } from '../motion/motion';
  import { sleeve, paintInk } from '../profile/redInk';
  import cover from './red-cover.png';

  let surface = $state<HTMLCanvasElement>();
  let plate = $state<HTMLCanvasElement>();
  let failed = $state(false);
  let visible = $state<boolean>();

  function load(event: Event) {
    if (!(event.currentTarget instanceof HTMLImageElement)) return;
    try {
      plate = sleeve(event.currentTarget);
      if (!plate) failed = true;
    } catch (error) {
      console.warn('Cannot prepare profile artwork', error);
      failed = true;
    }
  }

  $effect(() => {
    if (!plate || !surface) return;
    const observer = new IntersectionObserver(([entry]) => { visible = entry.isIntersecting; });
    observer.observe(surface);
    return () => observer.disconnect();
  });

  $effect(() => {
    const art = plate;
    const canvas = surface;
    if (!art || !canvas) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) {
      failed = true;
      return;
    }
    if ($motionOn && !visible) return;
    if (!$motionOn) {
      canvas.style.transform = '';
      canvas.style.opacity = '';
      paintInk(ctx, art, 0.67);
      return;
    }
    const start = performance.now();
    let frame = 0;
    const render = (now: number) => {
      const t = Math.max(0, (now - start) / 1000);
      const enter = Math.max(0, 1 - t / 0.92) ** 3;
      const scale = 1 + 0.16 * enter + 0.025 * Math.sin(t * 1.35);
      const dx = 2.4 * Math.sin(t * 0.89);
      const dy = 5 * enter + 1.2 * Math.sin(t * 1.42);
      canvas.style.transform = `translate3d(${dx}%, ${dy}%, 0) scale(${scale}) rotate(${0.9 * Math.sin(t)}deg)`;
      canvas.style.opacity = String(1 - enter);
      paintInk(ctx, art, t + 0.26);
      frame = requestAnimationFrame(render);
    };
    render(start);
    return () => cancelAnimationFrame(frame);
  });
</script>

{#if !failed}
  <img hidden src={cover} alt="" onload={load} onerror={() => (failed = true)} />
  <div class="print" hidden={!plate}>
    <canvas bind:this={surface} width="520" height="710" aria-hidden="true"></canvas>
  </div>
{/if}

<style>
  img { display: none; }
  .print {
    position: absolute;
    inset: 0;
    pointer-events: none;
    background: radial-gradient(ellipse 53% 110% at 50% 40%, var(--scrim-strong), var(--scrim) 54%, transparent),
      linear-gradient(color-mix(in srgb, var(--danger) 23%, transparent), var(--art-scrim));
    backdrop-filter: grayscale(96%) brightness(65%);
  }
  canvas {
    display: block;
    margin-inline: auto;
    height: 123%;
    translate: -5% 1%;
    width: auto;
    transform-origin: 50% 22%;
    mask-image: linear-gradient(var(--mask-solid) 57%, transparent 84%);
  }
</style>
