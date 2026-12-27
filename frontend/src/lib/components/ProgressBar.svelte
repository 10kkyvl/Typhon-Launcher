<script lang="ts" module>
  /**
   * What a bar's colour says: running, done, waiting on the user, failed, or paused. `game`: running, in
   * the colour of the game it belongs to (inside a `gameScope`), the accent's colour outside one.
   */
  export type ProgressTone = 'accent' | 'game' | 'success' | 'warning' | 'danger' | 'muted';
</script>

<script lang="ts">
  /**
   * A progress bar (WAI-ARIA progressbar). `label` or `labelledby` says what it measures; with
   * `indeterminate` the amount is unknown and it claims no value. The state shows as a `tone`, never
   * a colour from the caller. `height` is in tenths of a rem; Big Picture passes its pinned pixel
   * sizes through it.
   */
  let {
    value,
    indeterminate = false,
    max = 100,
    height = 4,
    tone = 'accent',
    label,
    labelledby,
    valueText,
    pendingText,
    stretch = false,
    decorative = false,
    active = false,
    paused = false,
  }: {
    value: number;
    indeterminate?: boolean;
    max?: number;
    height?: number;
    tone?: ProgressTone;
    label?: string;
    labelledby?: string;
    /** The value in words, when a percentage of the range is not how the page says it. */
    valueText?: string;
    /**
     * The words while the amount is unknown (`indeterminate`): what the bar waits on ("Preparing the
     * logs"). `valueText` is not said then, since it may still hold the last number.
     */
    pendingText?: string;
    /** Takes the free room of the row it sits in. */
    stretch?: boolean;
    /**
     * Draws the progress of the control it sits in, whose name already says it: no role, hidden from
     * assistive tech. A control's content is its name and hides any progress bar inside it.
     */
    decorative?: boolean;
    /** Data is flowing: a streak runs inside the fill. None while paused, unknown, at 0 or with motion off. */
    active?: boolean;
    /** On hold: the fill cools (dims) and keeps its tone. Say it in `valueText` too: a look is not a state. */
    paused?: boolean;
  } = $props();

  const now = $derived(max > 0 && Number.isFinite(value) ? Math.min(max, Math.max(0, value)) : 0);
  const pct = $derived(max > 0 ? (now / max) * 100 : 0);
  // A count stays exact; a fraction is cut to the whole percent, the way `progressPercent` shows it.
  const exposed = $derived(Number.isInteger(now) ? now : (Math.floor(pct) * max) / 100);
</script>

{#snippet fill()}
  <!-- A new node when the mode changes: it starts at its value instead of sliding there from the sweep. -->
  {#key indeterminate}
    <div
      class="fill"
      class:indeterminate
      class:active={active && !paused && !indeterminate && pct > 0}
      class:paused={paused && !indeterminate}
      style:--pct={indeterminate ? undefined : `${pct}%`}
    ></div>
  {/key}
{/snippet}

{#if decorative}
  <div class="track" class:stretch data-tone={tone} aria-hidden="true" style:height="{height / 10}rem">
    {@render fill()}
  </div>
{:else}
  <div
    class="track"
    class:stretch
    data-tone={tone}
    role="progressbar"
    aria-label={label}
    aria-labelledby={label ? undefined : labelledby}
    aria-valuemin={0}
    aria-valuemax={max}
    aria-valuenow={indeterminate ? undefined : exposed}
    aria-valuetext={indeterminate ? pendingText : valueText}
    aria-busy={indeterminate ? 'true' : undefined}
    style:height="{height / 10}rem"
  >
    {@render fill()}
  </div>
{/if}

<style>
  .track {
    --bar: var(--accent-bright);
    width: 100%;
    background: var(--hover-strong);
    border-radius: var(--radius-bar);
    overflow: hidden;
  }

  .track.stretch {
    flex: 1;
  }

  .track[data-tone='game'] {
    --bar: var(--game-mark, var(--accent-bright));
    --bar-streak: var(--game-on-mark, var(--accent-on, var(--accent-on-default)));
  }

  .track[data-tone='success'] {
    --bar: var(--success);
  }

  .track[data-tone='warning'] {
    --bar: var(--warning);
  }

  .track[data-tone='danger'] {
    --bar: var(--danger);
  }

  .track[data-tone='muted'] {
    --bar: var(--text-3);
  }

  /* Full width, shifted by the value: a change moves the fill and lays nothing out again. */
  .fill {
    width: 100%;
    height: 100%;
    border-radius: var(--radius-bar);
    background: var(--bar);
    transform: translateX(calc(var(--pct, 0%) - 100%));
    transition: transform var(--progress-step) linear;
  }

  /* The fill's box ends where the drawn part ends (it is shifted, not shortened), and the track cuts
     its start: clipping here keeps what the fill draws over itself on the progress. */
  .fill.active,
  .fill.paused {
    position: relative;
    overflow: hidden;
  }

  /* A band that crosses the drawn part of the fill (the fill is shifted, so that part starts at
     100% - pct) and runs out at the end of the progress. */
  .fill.active::after {
    content: '';
    position: absolute;
    top: 0;
    bottom: 0;
    left: calc(100% - var(--pct, 0%));
    width: calc(var(--pct, 0%) * 0.45);
    min-width: var(--bar-streak-min, 2.4rem);
    background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--bar-streak, var(--accent-on, var(--accent-on-default))) 30%, transparent), transparent);
    transform: translateX(-100%);
    animation: streak var(--progress-sweep) ease-in-out infinite;
  }

  .fill.paused::before {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    background: var(--bg);
    opacity: 0.4;
  }

  @keyframes streak {
    from {
      transform: translateX(-100%);
    }
    75%,
    to {
      transform: translateX(240%);
    }
  }

  :global(.no-anim) .fill.active::after {
    display: none;
  }

  .fill.indeterminate {
    width: 30%;
    transform: none;
    transition: none;
    animation: sweep var(--progress-sweep) ease-in-out infinite;
  }

  @keyframes sweep {
    from {
      transform: translateX(-100%);
    }
    to {
      transform: translateX(340%);
    }
  }

  /* With animations off a short still bar would read as "30 % done": the unknown amount is stripes. */
  :global(.no-anim) .fill.indeterminate {
    width: 100%;
    animation: none;
    background: repeating-linear-gradient(-45deg, var(--bar) 0 0.4rem, transparent 0.4rem 0.8rem);
  }

  @media (prefers-reduced-motion: reduce) {
    .fill.indeterminate {
      width: 100%;
      animation: none;
      background: repeating-linear-gradient(-45deg, var(--bar) 0 0.4rem, transparent 0.4rem 0.8rem);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .fill.active::after {
      display: none;
    }
  }
</style>
