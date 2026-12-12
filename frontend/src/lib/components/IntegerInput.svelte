<script lang="ts">
  import { untrack } from 'svelte';
  import { msg } from '../i18n';
  import Tooltip from './Tooltip.svelte';

  // The field has one name: its own `label`, or an `id` a `<label for>` names it through (a settings
  // row's `labelFor`). Never both: an `aria-label` would take over from the visible label, so with an
  // `id` it is left off. IntegerInput.callers.test.ts holds every call site to a label for each id.
  type Named = { label: string; id?: undefined } | { id: string; label?: undefined };

  let {
    value,
    min,
    max,
    label,
    id,
    describedby,
    disabled = false,
    reason,
    width = '12rem',
    onchange,
  }: {
    value: number;
    min: number;
    max: number;
    /** Id of the text that says what the field sets. */
    describedby?: string;
    /** Out of reach of typing, its value still shown and read (a disabled settings row). */
    disabled?: boolean;
    /**
     * Why it is disabled, as on Button: while disabled with a reason the field stays in the Tab order,
     * read-only and aria-disabled, is described by the reason, shows it as its hint and commits
     * nothing, not even a number typed before it was held. Pass '' while there is none, so it stays one
     * element, and keeps focus, as the state flips.
     */
    reason?: string;
    width?: string;
    onchange: (value: number) => void;
  } & Named = $props();

  const held = $derived(disabled && Boolean(reason));

  let draft = $state('');
  let editing = $state(false);
  let error = $state('');

  $effect(() => {
    const next = String(value);
    untrack(() => {
      if (!editing) draft = next;
    });
  });

  function commit() {
    editing = false;
    if (disabled) {
      error = '';
      draft = String(value);
      return;
    }
    const raw = draft.trim();
    const parsed = Number(raw);
    if (raw === '' || !Number.isInteger(parsed) || parsed < min || parsed > max) {
      error = msg('ui.numberRangeHint', { min, max });
      return;
    }
    error = '';
    draft = String(parsed);
    if (parsed !== value) onchange(parsed);
  }

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Enter') {
      event.preventDefault();
      commit();
      return;
    }
    if (event.key === 'Escape') {
      editing = false;
      error = '';
      draft = String(value);
    }
  }
</script>

{#snippet field()}
  <input
    class="input"
    type="text"
    inputmode="numeric"
    {id}
    aria-label={id ? undefined : label}
    aria-describedby={describedby}
    aria-invalid={error !== ''}
    disabled={disabled && !held}
    readonly={held}
    aria-disabled={held ? 'true' : undefined}
    value={draft}
    oninput={(event) => {
      editing = true;
      draft = event.currentTarget.value;
      error = '';
    }}
    onblur={commit}
    onkeydown={keydown}
  />
{/snippet}

<div class="integer" style:width>
  {#if reason !== undefined}
    <Tooltip text={held ? (reason ?? '') : ''}>{@render field()}</Tooltip>
  {:else}
    {@render field()}
  {/if}
  {#if error}
    <span class="error">{error}</span>
  {/if}
</div>

<style>
  .integer {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .error {
    font-size: var(--font-xs);
    color: var(--danger);
  }
</style>
