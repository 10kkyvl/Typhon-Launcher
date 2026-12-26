<script lang="ts">
  import type { ProfileAppearance } from '../services/account';
  import { appearanceOf, AUTO_THEME } from '../profile/appearance';
  import RedPrint from './RedPrint.svelte';

  const REACH = 12;

  let { appearance, autoArt, landscape = false }: { appearance?: ProfileAppearance; autoArt?: string; landscape?: boolean } = $props();
  const a = $derived(appearanceOf(appearance));
  const fromArt = $derived(!a.coverUrl && a.theme === AUTO_THEME && !!autoArt);
  const image = $derived(a.coverUrl || (fromArt ? autoArt ?? '' : ''));
  let failed = $state(false);
  let el: HTMLDivElement | undefined = $state();
  let shift = $state({ x: 0, y: 0 });
  $effect(() => { image; failed = false; });

  const moving = $derived(a.parallax && !!image && !failed);
  $effect(() => {
    if (!moving || !el) return;
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const cover = el;
    let frame = 0;
    let pointerX = 0, pointerY = 0, scrolled = 0;
    const clamp = (n: number) => Math.max(-REACH, Math.min(REACH, n));
    const apply = () => {
      frame = 0;
      shift = { x: clamp(pointerX * 8), y: clamp(pointerY * 8 + scrolled) };
    };
    const schedule = () => { if (!frame) frame = requestAnimationFrame(apply); };
    const onPointer = (event: PointerEvent) => {
      pointerX = (event.clientX / window.innerWidth - 0.5) * 2;
      pointerY = (event.clientY / window.innerHeight - 0.5) * 2;
      schedule();
    };
    const onScroll = () => {
      scrolled = Math.max(-8, Math.min(8, -cover.getBoundingClientRect().top * 0.05));
      schedule();
    };
    window.addEventListener('pointermove', onPointer, { passive: true });
    window.addEventListener('scroll', onScroll, { passive: true, capture: true });
    onScroll();
    return () => {
      window.removeEventListener('pointermove', onPointer);
      window.removeEventListener('scroll', onScroll, { capture: true });
      if (frame) cancelAnimationFrame(frame);
      shift = { x: 0, y: 0 };
    };
  });
</script>
<div class="cover" class:coast={landscape && a.theme === 'midnight' && (!image || failed)} bind:this={el} class:has-image={image && !failed}>
  {#if landscape && a.theme === 'midnight' && !image}<RedPrint />{/if}
  {#if image && !failed}
    <div class="media">
      <div class="layer" class:moving style:transform={moving ? `translate3d(${shift.x}px, ${shift.y}px, 0)` : undefined}>
        <img class:art={fromArt} src={image} alt="" style:object-position={`50% ${a.coverPosition}%`} onerror={() => (failed = true)} />
      </div>
      <div class="dim" style:opacity={a.coverDim / 100}></div>
    </div>
  {/if}
</div>
<style>
  .cover { position: relative; height: 11rem; margin: 0 -2rem -4.8rem; overflow: hidden; }
  .cover:first-child { border-radius: var(--radius-lg) var(--radius-lg) 0 0; }
  .cover.coast {
    height: clamp(16rem, min(22vw, 32vh), 35rem);
    margin-bottom: -7rem;
    background: url('/typhon-coast.webp') center 60% / cover;
    mask-image: linear-gradient(var(--mask-solid) 58%, transparent);
  }
  .cover.has-image { height: auto; aspect-ratio: 4 / 1; }
  .media { position: absolute; inset: 0; mask-image: linear-gradient(#000 35%, transparent); }
  .media > .layer, .dim { position: absolute; inset: 0; width: 100%; height: 100%; }
  .layer.moving { inset: -14px; width: auto; height: auto; transition: transform var(--dur-panel) var(--ease); will-change: transform; }
  img { width: 100%; height: 100%; object-fit: cover; }
  img.art { filter: blur(14px) saturate(1.15); transform: scale(1.15); }
  .dim { background: #000; }
  @media (prefers-reduced-motion: reduce) { .layer.moving { transition: none; } }</style>
