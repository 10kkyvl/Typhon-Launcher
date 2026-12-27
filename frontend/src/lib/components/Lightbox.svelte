<script lang="ts">
  import '../../styles/zoom-slider.css';
  import { ChevronLeft, ChevronRight, X, Minus, Plus, RotateCcw } from '@lucide/svelte';
  import { fade } from 'svelte/transition';
  import { stepIndex } from '../game/view';
  import { msg } from '../i18n';
  import IconButton from './IconButton.svelte';
  import { layer, pressClosedLayer, topModalLayer } from '../layers';
  import { documentMotion, tokenMs } from '../motion/motion';

  export interface LightboxItem {
    id: string;
    url: string;
  }

  let {
    open = $bindable(false),
    index = $bindable(0),
    items,
    label = msg('ui.imageViewer'),
  }: {
    open?: boolean;
    index?: number;
    items: LightboxItem[];
    label?: string;
  } = $props();

  let failed = $state<Record<string, boolean>>({});

  const current = $derived(items[index]);
  const broken = $derived(current ? Boolean(failed[current.id]) : false);

  let zoom = $state(1);
  let x = $state(0);
  let y = $state(0);
  let viewport = $state<HTMLDivElement>();
  let picture = $state<HTMLImageElement>();
  let drag = $state<{ id: number; x: number; y: number; startX: number; startY: number; moved: boolean } | null>(null);

  // One network blip must not mark an image unavailable for the rest of the session.
  $effect(() => {
    if (open) failed = {};
  });

  // Warm adjacent images so their fade does not finish before the image arrives.
  $effect(() => {
    if (!open || items.length < 2) return;
    for (const delta of [-1, 1]) {
      const image = new Image();
      image.src = items[stepIndex(index, items.length, delta)].url;
    }
  });

  function reset() { zoom = 1; x = 0; y = 0; drag = null; }
  $effect(() => { open; current?.url; reset(); });

  function clampPosition() {
    if (!viewport || !picture) return;
    const maxX = Math.max(0, (picture.clientWidth * zoom - viewport.clientWidth) / 2);
    const maxY = Math.max(0, (picture.clientHeight * zoom - viewport.clientHeight) / 2);
    x = Math.max(-maxX, Math.min(maxX, x));
    y = Math.max(-maxY, Math.min(maxY, y));
  }
  function setZoom(value: number) {
    zoom = Math.max(1, Math.min(4, value));
    clampPosition();
  }
  function pointerDown(event: PointerEvent) {
    if (event.button !== 0) return;
    event.currentTarget instanceof HTMLElement && event.currentTarget.setPointerCapture(event.pointerId);
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY, startX: x, startY: y, moved: false };
  }
  function pointerMove(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.id) return;
    const dx = event.clientX - drag.x, dy = event.clientY - drag.y;
    if (Math.hypot(dx, dy) > 4) drag.moved = true;
    if (zoom > 1) { x = drag.startX + dx; y = drag.startY + dy; clampPosition(); }
  }
  function pointerUp(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.id) return;
    const clicked = !drag.moved;
    drag = null;
    if (clicked) setZoom(zoom === 1 ? 2 : 1);
  }

  function step(delta: number) {
    index = stepIndex(index, items.length, delta);
  }

  function close() {
    open = false;
  }

  let pressedOnScrim = false;
  let backdrop = $state<HTMLDivElement>();

  function onKeydown(event: KeyboardEvent) {
    // A dialog opened over the viewer owns the keyboard until it closes.
    if (!backdrop || topModalLayer() !== backdrop) return;
    if (event.target instanceof HTMLInputElement) return;
    if (event.key === '+' || event.key === '=') { event.preventDefault(); setZoom(zoom + 0.25); }
    if (event.key === '-') { event.preventDefault(); setZoom(zoom - 0.25); }
    if (event.key === '0') reset();
    if (items.length < 2) return;
    if (event.key === 'ArrowRight') {
      event.preventDefault();
      step(1);
    } else if (event.key === 'ArrowLeft') {
      event.preventDefault();
      step(-1);
    } else if (event.key === 'Home') {
      event.preventDefault();
      index = 0;
    } else if (event.key === 'End') {
      event.preventDefault();
      index = items.length - 1;
    }
  }
</script>

<svelte:window onkeydown={open ? onKeydown : undefined} onresize={clampPosition} />

{#if open && current}
  <!-- The dialog root holds every control. A click on its bare scrim closes it; Escape (the layer stack) is the keyboard way. -->
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <div
    class="backdrop"
    role="dialog"
    aria-modal="true"
    aria-label={label}
    tabindex="-1"
    bind:this={backdrop}
    {@attach layer({ dismiss: close })}
    onpointerdown={(event) => (pressedOnScrim = event.target === event.currentTarget && !pressClosedLayer(event))}
    onclick={(event) => {
      if (pressedOnScrim && event.target === event.currentTarget) close();
      pressedOnScrim = false;
    }}
  >
    <div class="frame" bind:this={viewport}>
      {#if broken}
        <p class="broken">{msg('ui.imageUnavailable')}</p>
      {:else}
        <div class="image-control" role="button" tabindex="0" aria-label={msg('ui.imageZoomToggle')}
          onkeydown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); setZoom(zoom === 1 ? 2 : 1); } }}
          onpointerdown={pointerDown} onpointermove={pointerMove} onpointerup={pointerUp}
          onpointercancel={() => (drag = null)} onlostpointercapture={() => (drag = null)}
          onwheel={(event) => { event.preventDefault(); setZoom(zoom - event.deltaY * 0.002); }}
          class:zoomed={zoom > 1} class:dragging={drag?.moved}
          style:transform={`translate(${x}px, ${y}px) scale(${zoom})`}>
          {#key current.url}
          <img transition:fade={{ duration: documentMotion() ? tokenMs('--dur-panel', 200) : 0 }} bind:this={picture} src={current.url} alt="" draggable="false" onload={clampPosition}
            onerror={() => (failed = { ...failed, [current.id]: true })} />
          {/key}
        </div>
      {/if}
    </div>

    {#if items.length > 1}
      <div class="nav prev">
        <IconButton label={msg('ui.previous')} onclick={() => step(-1)}>
          <ChevronLeft size="2.4rem" strokeWidth={1.6} />
        </IconButton>
      </div>
      <div class="nav next">
        <IconButton label={msg('ui.next')} onclick={() => step(1)}>
          <ChevronRight size="2.4rem" strokeWidth={1.6} />
        </IconButton>
      </div>
      <span class="counter" role="status"
        ><span aria-hidden="true">{index + 1} / {items.length}</span><span class="sr-only"
          >{msg('ui.imagePosition', { index: index + 1, count: items.length })}</span
        ></span
      >
    {/if}

    {#if !broken}
      <!-- At a limit a zoom button stays focusable with its reason: a disabled one would drop focus out of the dialog. -->
      <div class="zoom-controls">
        <IconButton label={msg('ui.imageZoomOut')} onclick={() => setZoom(zoom - 0.25)} disabled={zoom <= 1} reason={zoom <= 1 ? msg('games.blocks.zoomOutLimit') : ''}><Minus size="1.8rem" /></IconButton>
        <input class="zoom-slider" style:--zoom-progress={`${((zoom - 1) / 3) * 100}%`} aria-valuetext={`${Math.round(zoom * 100)}%`} type="range" min="100" max="400" step="5" value={zoom * 100} aria-label={msg('ui.imageZoom')}
          oninput={(event) => setZoom(Number(event.currentTarget.value) / 100)} />
        <IconButton label={msg('ui.imageZoomIn')} onclick={() => setZoom(zoom + 0.25)} disabled={zoom >= 4} reason={zoom >= 4 ? msg('games.blocks.zoomInLimit') : ''}><Plus size="1.8rem" /></IconButton>
        <span class="zoom-value">{Math.round(zoom * 100)}%</span>
        <IconButton label={msg('ui.imageZoomReset')} onclick={reset}><RotateCcw size="1.7rem" /></IconButton>
      </div>
    {/if}
    <div class="close">
      <IconButton label={msg('common.close')} onclick={close}>
        <X size="2rem" strokeWidth={1.8} />
      </IconButton>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: var(--z-layer);
    pointer-events: auto;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 6rem;
    background: var(--scrim-strong);
    animation: scrim-in var(--dur-panel) var(--ease);
  }

  .frame {
    width: 100%;
    height: 100%;
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    pointer-events: none;
    border-radius: var(--radius-md);
  }

  .image-control { display: grid; place-items: center; pointer-events: auto; cursor: zoom-in; touch-action: none; line-height: 0; flex-shrink: 0; max-width: 100%; }
  .image-control.zoomed { cursor: grab; }
  .image-control.dragging { cursor: grabbing; }
  .image-control:focus-visible { outline: 2px solid var(--accent-ring); outline-offset: 3px; }
  .zoom-controls { position: absolute; bottom: 1.6rem; display: flex; align-items: center; gap: 0.6rem; padding: 0.4rem 0.8rem; border-radius: var(--radius-md); background: var(--surface-2); box-shadow: var(--shadow-modal); }
  .zoom-controls input { width: clamp(8rem, 18vw, 18rem); }
  .zoom-value { min-width: 4.5rem; text-align: center; font-size: var(--font-xs); font-variant-numeric: tabular-nums; }
  img {
    grid-area: 1 / 1;
    max-width: 100%;
    max-height: calc(100vh - 12rem);
    width: auto;
    height: auto;
    object-fit: contain;
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-modal);
    display: block;
    user-select: none;
  }

  .broken {
    padding: var(--space-8);
    color: var(--text-3);
    font-size: var(--font-sm);
  }

  .nav {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
  }

  .prev {
    left: 1.6rem;
  }

  .next {
    right: 1.6rem;
  }

  /* Under the title bar, which stays above every layer's scrim. */
  .close {
    position: absolute;
    top: calc(var(--titlebar-h) + 1.6rem);
    right: 1.6rem;
  }

  .counter {
    position: absolute;
    bottom: 2rem;
    left: 2rem;
    font-size: var(--font-xs);
    color: var(--text-2);
    font-variant-numeric: tabular-nums;
  }

</style>
