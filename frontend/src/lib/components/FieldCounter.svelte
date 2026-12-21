<script lang="ts">
  import { untrack } from 'svelte';
  import { codePoints, counterStage, type CounterStage, type TextAreaCounter } from './textArea';

  let { value, counter }: { value: string; counter?: TextAreaCounter } = $props();

  const count = $derived(counter ? (counter.measure ?? codePoints)(value) : 0);
  const stage = $derived<CounterStage>(counter ? counterStage(count, counter.max) : 'under');

  // What the counter says, kept as it was said until the stage changes: a live region speaks on every
  // change of its text, and the count changes on every key. A stage the field opens with is not said.
  let spoken = $state('');
  let said = untrack(() => stage);
  $effect(() => {
    const now = stage;
    untrack(() => {
      if (now === said) return;
      said = now;
      spoken = now === 'under' || !counter ? '' : counter.limitText(count, counter.max);
    });
  });
</script>

{#if counter}
  <span class="counter" class:over={stage === 'over'} aria-hidden="true">{counter.text(count, counter.max)}</span>
  <span class="sr-only" role="status">{spoken}</span>
{/if}

<style>
  .counter {
    margin-inline-start: auto;
    padding: 0 var(--space-1);
    border-radius: var(--radius-xs);
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  /* Past the limit, on a plate of its own: the field may stand over the page backdrop. */
  .counter.over {
    background: var(--surface-2);
    color: var(--danger);
  }
</style>
