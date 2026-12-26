<script lang="ts">
  import { onMount } from 'svelte';
  import { motionOn } from '../motion/motion';
  import { loadProfileEffect, type ProfileEffect } from '../services/profileEffect';

  let { owner }: { owner: string } = $props();
  let source = $state('');
  let viewport = $state<HTMLDivElement>();
  let video = $state(false);
  let startAt = 0;
  const request = new AbortController();
  let effect: ProfileEffect | null = null;
  let timeout: ReturnType<typeof setTimeout>;
  const animations: Animation[] = [];

  function finish() {
    request.abort();
    clearTimeout(timeout);
    for (const animation of animations.splice(0)) animation.cancel();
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
        startAt = opened + result.delayMs;
        video = result.image.type === 'video/webm';
        const prepare = () => {
          source = URL.createObjectURL(result.image);
          timeout = setTimeout(finish, 1500);
        };
        // Video can buffer while hidden. An animated image starts on load.
        if (video) prepare();
        else timeout = setTimeout(prepare, Math.max(0, startAt - performance.now()));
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

  function release(node: HTMLVideoElement) {
    return {
      destroy() {
        node.pause();
        node.removeAttribute('src');
        node.load();
      },
    };
  }

  function ready(event: Event) {
    const node = event.currentTarget;
    if (!effect || !(node instanceof HTMLVideoElement)) return;
    if (!node.videoWidth || !node.videoHeight || node.videoWidth > 2048 || node.videoHeight > 2048) return finish();
    clearTimeout(timeout);
    timeout = setTimeout(() => {
      timeout = setTimeout(finish, 1500);
      void node.play().then(() => play(node)).catch((error) => {
        if (!request.signal.aborted) console.warn('Profile video unavailable', error);
        finish();
      });
    }, Math.max(0, startAt - performance.now()));
  }

  function play(image: EventTarget | null) {
    const layer = viewport;
    if (!effect || !layer || !(image instanceof HTMLElement)) return;
    const { durationMs, fps, scaleFrom, scaleTo } = effect;
    // Hand both tracks to the compositor together. Step timing preserves low-FPS artwork.
    const count = Math.ceil(durationMs * fps / 1000);
    const easing = fps === 60 ? 'linear' : 'step-end';
    // Fully transparent video layers can miss the first frames. Stay below one 8-bit alpha step.
    const minOpacity = video ? 0.001 : 0;
    const shade: Keyframe[] = [];
    const motion: Keyframe[] = [];
    for (let i = 0; i <= count; i++) {
      const t = i / count;
      const zoom = (15 * (1 - (1 - t) ** 9) + 11 * t) / 26;
      const scale = scaleFrom + (scaleTo - scaleFrom) * zoom;
      const dx = 1.2 * Math.sin(5 * t);
      const dy = 0.8 * Math.sin(4 * t);
      const fade = smooth(t / 0.08) * (1 - smooth((t - 0.82) / 0.18));
      shade.push({ easing, opacity: Math.max(minOpacity, fade) });
      motion.push({
        easing,
        opacity: Math.max(minOpacity, smooth((t - 0.025) / 0.105)),
        transform: `translate3d(${dx}%, ${dy}%, 0) scale(${scale}) rotate(${1.2 * t - 0.6}deg)`,
      });
    }
    const options = { duration: durationMs, fill: 'both' } as const;
    animations.push(layer.animate(shade, options));
    animations.push(image.animate(motion, options));
    clearTimeout(timeout);
    timeout = setTimeout(finish, durationMs);
  }
</script>

{#if source}
  <div class="print" aria-hidden="true">
    <div class="viewport" bind:this={viewport}>
      {#if video}
        <video use:release src={source} muted playsinline preload="auto" disablepictureinpicture
          onloadeddata={ready} onended={finish} onerror={finish}></video>
      {:else}
        <img src={source} alt="" onload={(e) => play(e.currentTarget)} onerror={finish} />
      {/if}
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
    opacity: 0.001;
    overflow: clip;
  }
  .viewport::before {
    content: '';
    position: absolute;
    inset: 0;
    background: radial-gradient(ellipse 50% 82% at center, var(--scrim-strong), var(--scrim) 55%, transparent),
      linear-gradient(115deg, color-mix(in srgb, var(--danger) 16%, transparent), var(--art-scrim) 60%);
    background-color: color-mix(in srgb, var(--scrim) 30%, transparent);
  }
  video {
    opacity: 0.001;
    will-change: transform;
  }
  img, video {
    position: absolute;
    height: 96%;
    width: auto;
    max-width: 100%;
    object-fit: contain;
    transform-origin: center;
  }
</style>
