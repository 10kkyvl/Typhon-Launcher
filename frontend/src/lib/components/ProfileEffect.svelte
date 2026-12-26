<script lang="ts">
  import { onMount } from 'svelte';
  import { motionOn } from '../motion/motion';
  import { loadProfileEffect, type ProfileEffect } from '../services/profileEffect';

  let { owner }: { owner: string } = $props();
  let source = $state('');
  let viewport = $state<HTMLDivElement>();
  const request = new AbortController();
  let effect: ProfileEffect | null = null;
  let timeout: ReturnType<typeof setTimeout>;
  let frame = 0;

  function finish() {
    request.abort();
    clearTimeout(timeout);
    cancelAnimationFrame(frame);
    if (source) URL.revokeObjectURL(source);
    source = '';
    effect = null;
  }

  onMount(() => {
    const unsubscribe = motionOn.subscribe((enabled) => {
      if (!enabled) finish();
    });
    if (!request.signal.aborted) {
      const opened = performance.now();
      timeout = setTimeout(finish, 2500);
      void loadProfileEffect(owner, request.signal).then((result) => {
        if (request.signal.aborted) return;
        if (!result) return finish();
        effect = result;
        clearTimeout(timeout);
        const remaining = Math.max(0, opened + result.delayMs - performance.now());
        timeout = setTimeout(() => {
          // A fresh URL restarts the WebP even when the bytes came from cache.
          source = URL.createObjectURL(result.image);
          timeout = setTimeout(finish, 1500);
        }, remaining);
      }).catch((error) => {
        if (!request.signal.aborted) console.warn('Profile effect unavailable', error);
        finish();
      });
    }
    return () => {
      unsubscribe();
      finish();
    };
  });

  const smooth = (value: number) => {
    const x = Math.min(1, Math.max(0, value));
    return x * x * (3 - 2 * x);
  };

  function play(event: Event) {
    const layer = viewport;
    if (!effect || !layer || !(event.currentTarget instanceof HTMLImageElement)) return;
    const image = event.currentTarget;
    const { durationMs, fps, scaleFrom, scaleTo } = effect;
    const start = performance.now();
    let last = -1;
    const render = (now: number) => {
      const elapsed = now - start;
      if (elapsed >= durationMs) {
        finish();
        return;
      }
      frame = requestAnimationFrame(render);
      const index = Math.floor(elapsed * fps / 1000);
      if (index <= last) return;
      last = index;
      const t = index * 1000 / (fps * durationMs);
      const zoom = (15 * (1 - (1 - t) ** 9) + 11 * t) / 26;
      const scale = scaleFrom + (scaleTo - scaleFrom) * zoom;
      const dx = 1.2 * Math.sin(5 * t);
      const dy = 0.8 * Math.sin(4 * t);
      layer.style.opacity = String(smooth(t / 0.08) * (1 - smooth((t - 0.82) / 0.18)));
      image.style.opacity = String(smooth((t - 0.025) / 0.105));
      image.style.transform = `translate3d(${dx}%, ${dy}%, 0) scale(${scale}) rotate(${1.2 * t - 0.6}deg)`;
    };
    clearTimeout(timeout);
    timeout = setTimeout(finish, durationMs);
    render(start);
  }
</script>

{#if source}
  <div class="print" aria-hidden="true">
    <div class="viewport" bind:this={viewport}>
      <img src={source} alt="" onload={play} onerror={finish} />
    </div>
  </div>
{/if}

<style>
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
  img {
    position: absolute;
    height: 96%;
    width: auto;
    max-width: 100%;
    object-fit: contain;
    transform-origin: center;
  }
</style>
