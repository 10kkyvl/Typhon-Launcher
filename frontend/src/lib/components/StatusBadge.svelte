<script lang="ts">
  import type { Snippet } from 'svelte';
  import Tooltip from './Tooltip.svelte';

  /**
   * A state shown as a word on a small plate (or plain, a word with its dot), on one line at its own
   * width. `wrap` is for a label of any length (a game's title): it then wraps inside what holds the
   * badge, between words, so all of it stays in sight with no tooltip or focus stop of its own, which
   * a badge with a `hint` already has for something else.
   */
  let {
    kind = 'neutral',
    label,
    dot = true,
    plain = false,
    hint,
    icon,
    wrap = false,
  }: {
    kind?: 'success' | 'warning' | 'danger' | 'accent' | 'neutral';
    label: string;
    dot?: boolean;
    plain?: boolean;
    /** What the state means here, beyond its label: the badge joins the Tab order and shows it as a tooltip, its description. */
    hint?: string;
    /** A picture in place of the dot (an eye for "Hidden"): a bare icon, sized and coloured here. */
    icon?: Snippet;
    /** The label may be long (a title): it wraps inside the container instead of running out of it. */
    wrap?: boolean;
  } = $props();
</script>

{#snippet badge(focusable: boolean)}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (A stop in the Tab order only with a hint, so the hint reaches keyboard users; pressing it does nothing.) -->
  <span class="badge {kind}" class:plain class:wrap tabindex={focusable ? 0 : undefined}>
    {#if icon}<span class="icon" aria-hidden="true">{@render icon()}</span>{:else if dot}<span class="dot"></span>{/if}
    {#if wrap}<span class="label">{label}</span>{:else}{label}{/if}
  </span>
{/snippet}

{#if hint}
  <Tooltip text={hint}>{@render badge(true)}</Tooltip>
{:else}
  {@render badge(false)}
{/if}

<style>
  .badge {
    display: inline-flex;
    align-items: center;
    gap: 0.6rem;
    height: 2.4rem;
    padding: 0 calc(0.9rem - 1px);
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    font-size: var(--font-xs);
    font-weight: 500;
    white-space: nowrap;
  }

  /* Breaks between words; inside a word only where that word alone is wider than the line, so a badge
     in a row never narrows to a letter a line. */
  .badge.wrap {
    height: auto;
    min-height: 2.4rem;
    max-width: 100%;
    padding: calc(0.3rem - 1px) calc(0.9rem - 1px);
    line-height: 1.3;
    white-space: normal;
    overflow-wrap: break-word;
  }

  /* Let break-word work below the label's intrinsic width beside the dot or icon. */
  .label {
    min-width: 0;
  }

  .badge.plain {
    height: auto;
    min-height: 0;
    padding: 0;
    border: 0;
    gap: 0.7rem;
    background: none;
    font-size: var(--plain-status-size, var(--font-xs));
    font-weight: 400;
    color: var(--text-2);
  }

  .icon {
    display: flex;
    flex-shrink: 0;
  }

  .icon :global(svg) {
    width: var(--badge-icon);
    height: var(--badge-icon);
  }

  .dot {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: var(--radius-round);
    background: currentColor;
    flex-shrink: 0;
  }

  .plain .dot {
    width: 0.7rem;
    height: 0.7rem;
  }

  .success {
    background: color-mix(in srgb, var(--success) 8%, var(--surface-2));
    border-color: color-mix(in srgb, var(--success) 40%, var(--surface-2));
    color: var(--success);
  }

  .warning {
    background: color-mix(in srgb, var(--warning) 8%, var(--surface-2));
    border-color: color-mix(in srgb, var(--warning) 40%, var(--surface-2));
    color: var(--warning);
  }

  .danger {
    background: color-mix(in srgb, var(--danger) 8%, var(--surface-2));
    border-color: color-mix(in srgb, var(--danger) 40%, var(--surface-2));
    color: var(--danger);
  }

  .accent {
    background: color-mix(in srgb, var(--accent-bright) 8%, var(--surface-2));
    border-color: color-mix(in srgb, var(--accent-bright) 40%, var(--surface-2));
    color: var(--accent-text);
  }

  .neutral {
    background: color-mix(in srgb, var(--text) 8%, var(--surface-2));
    border-color: color-mix(in srgb, var(--text) 40%, var(--surface-2));
    color: var(--text-2);
  }

  .plain.success .dot {
    background: var(--success);
  }

  .plain.warning .dot {
    background: var(--warning);
  }

  .plain.danger .dot {
    background: var(--danger);
  }

  .plain.accent .dot {
    background: var(--accent-bright);
  }

  .plain.neutral .dot {
    background: var(--text-3);
  }
</style>
