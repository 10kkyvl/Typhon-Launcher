<script lang="ts">
  import GeneratedArt from '../art/GeneratedArt.svelte';
  import type { ArtShape } from '../art/scene';
  import { revealImage } from '../utils/revealImage';
  import { artAt, canSizeArt, displayDensity, screenDensity } from '../library/artWidth';

  /**
   * A cover or a wide picture. `alt` is its text alternative, for a picture that alone names what
   * holds it; next to the visible title it is '' and `label` gives the title only to draw its first
   * letters when there is no picture. Those letters are decoration, hidden from assistive
   * technology: without a picture the artwork is still an image named `alt`, or nothing when `alt`
   * is empty.
   *
   * What shows, the first that exists and loads: `src`, then `fallback` (the game's own cover under a
   * metadata cover that may fail), then, given a `seed`, the game's generated art (lib/art) with the
   * letters on top. The seed names the game, the same one on every screen (its canonical id): without
   * one (a search hit, a screenshot) the letters, or "?", stand on a plain tile.
   *
   * `width`: how wide the caller draws it, in CSS px at interface scale 100 %, from its own layout
   * tokens (an upper bound where the box stretches). A stored picture is then asked no wider than the
   * screen needs (lib/library/artWidth.ts). Choose 'auto' for a box whose width varies with the
   * layout. Without a width the full picture loads, as where it is drawn large.
   */
  let {
    src,
    fallback = '',
    alt = '',
    label = '',
    seed,
    ratio,
    radius = '0',
    width,
  }: {
    src: string;
    fallback?: string;
    alt?: string;
    label?: string;
    seed?: string;
    ratio?: string;
    radius?: string;
    width?: number | 'auto';
  } = $props();

  const delays = [1000, 3000, 8000, 20000];
  let attempt = $state(0);
  let probing = $state(false);
  let failed = $state.raw<Record<string, true>>({});

  $effect.pre(() => {
    void src;
    void fallback;
    attempt = 0;
    probing = false;
    failed = {};
  });

  let loading = $state(false);
  function prepareImage(node: HTMLImageElement) {
    const action = revealImage(node);
    loading = !node.dataset.ready;
    return action;
  }

  let drawn = $state(0);
  const measure = $derived(
    width === 'auto' && (canSizeArt(src) || canSizeArt(fallback)) && typeof ResizeObserver === 'function',
  );

  function observeWidth(node: HTMLElement) {
    const observer = new ResizeObserver(([entry]) => {
      if (entry.contentRect.width > 0) drawn = entry.contentRect.width;
    });
    observer.observe(node);
    return () => observer.disconnect();
  }

  const shown = $derived.by(() => {
    // A request for the original on the first frame defeats the preview.
    if (measure && drawn === 0) return '';
    const size = width === 'auto' ? drawn : width;
    const density = measure ? screenDensity() : size ? displayDensity() : 1;
    return [src, fallback].map((url) => artAt(url, size, density)).find((url) => url && !(url in failed)) ?? '';
  });

  // Keep a working fallback. Once both choices fail, retry only remote pictures and
  // keep the generated tile visible until a retry actually loads.
  $effect(() => {
    if (shown || attempt >= delays.length) return;
    const remote = Object.keys(failed).filter((url) => /^https?:\/\//i.test(url));
    if (!remote.length) return;
    const timer = setTimeout(() => {
      attempt++;
      probing = true;
      failed = Object.fromEntries(Object.entries(failed).filter(([url]) => !remote.includes(url)));
    }, delays[attempt]);
    return () => clearTimeout(timer);
  });

  const shape = $derived.by((): ArtShape => {
    const [w, h] = (ratio ?? '').split('/').map((part) => Number(part.trim()));
    return w > 0 && h > 0 && w > h ? 'wide' : 'cover';
  });

  const initials = $derived(
    (label || alt)
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((w) => w[0]?.toUpperCase() ?? '')
      .join(''),
  );
</script>

<div class="artwork" class:loading={!!shown && !probing && loading} {@attach measure ? observeWidth : undefined} style:aspect-ratio={ratio} style:border-radius={radius}>
  {#if shown}
    {#key shown}
      <img
        src={shown}
        {alt}
        aria-hidden={probing || undefined}
        class="media-reveal"
        use:prepareImage
        loading="lazy"
        decoding="async"
        draggable="false"
        onload={(event) => {
          if (event.currentTarget.getAttribute('src') !== shown) return;
          loading = false;
          probing = false;
        }}
        onerror={(event) => {
          if (event.currentTarget.getAttribute('src') === shown) failed = { ...failed, [shown]: true };
        }}
      />
    {/key}
  {/if}
  {#if !shown || probing}
    {#if seed}
      <div class="fallback" role={alt ? 'img' : undefined} aria-label={alt || undefined}>
        <span class="art"><GeneratedArt {seed} {shape} /></span>
        {#if initials}<span class="letters" aria-hidden="true">{initials}</span>{/if}
      </div>
    {:else}
      <div class="plain" role={alt ? 'img' : undefined} aria-label={alt || undefined}>
        <span aria-hidden="true">{initials || '?'}</span>
      </div>
    {/if}
  {/if}
</div>

<style>
  .artwork {
    position: relative;
    overflow: hidden;
    background: var(--surface-3);
    width: 100%;
    height: 100%;
  }

  .artwork.loading::after {
    content: '';
    position: absolute;
    inset: 0;
    background: var(--surface-2);
    animation: loading-breathe 1.6s ease-in-out 3;
    pointer-events: none;
  }

  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  img[aria-hidden] {
    position: absolute;
    inset: 0;
    visibility: hidden;
  }

  .fallback {
    position: relative;
    display: grid;
    width: 100%;
    height: 100%;
    container-type: inline-size;
  }

  .fallback > span {
    grid-area: 1 / 1;
  }

  /* On a plate: the art under them may be a pale sky (letters.contrast.test.ts). */
  .letters {
    place-self: center;
    padding: 0.1em 0.35em;
    border-radius: var(--radius-sm);
    background: var(--art-control);
    line-height: 1.2;
    color: var(--art-text);
    font-size: clamp(1.2rem, 22cqw, 3.2rem);
    font-weight: 600;
    letter-spacing: 0.02em;
    text-shadow: var(--art-text-shadow);
  }

  .plain {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 100%;
    background:
      linear-gradient(160deg, var(--artwork-sheen), transparent 55%),
      var(--surface-3);
    color: var(--text-3);
    font-size: 2rem;
    font-weight: 600;
    letter-spacing: 0.02em;
    container-type: inline-size;
  }

  .plain span {
    font-size: clamp(1.2rem, 22cqw, 3.2rem);
  }
</style>
