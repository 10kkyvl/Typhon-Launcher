<script lang="ts">
  import { Clipboard } from '@wailsio/runtime';
  import { Copy } from '@lucide/svelte';
  import IconButton from './IconButton.svelte';
  import Tooltip from './Tooltip.svelte';
  import { validAccent } from '../theme/accent';
  import { msg } from '../i18n';
  import { toast } from '../stores/toasts';

  /**
   * A colour typed as #RRGGBB, with a copy button. Several stand in one panel, so each is named by
   * the colour it holds (`label`), the visible "HEX" joining the name. `id` and `describedby` let the
   * page tie its own message (an invalid colour) to the field. `optional`: an empty value is valid
   * (the colour falls back to another), so it is not called invalid while nothing on screen says so.
   */
  let {
    value,
    label,
    id,
    describedby,
    optional = false,
    readonly = false,
    disabled = false,
    reason,
    onchange,
    onkeydown,
  }: {
    value: string;
    /** What colour this is ("Frame color"): the field's name with "HEX". */
    label: string;
    id?: string;
    /** Id of the page's text that describes the field (its invalid-colour message). */
    describedby?: string;
    optional?: boolean;
    readonly?: boolean;
    disabled?: boolean;
    /**
     * Why it is disabled, as on Button: while disabled with a reason the field and its copy button stay
     * in the Tab order (the field read-only), are aria-disabled, are described by the reason, show it as
     * their hint and change and copy nothing. Pass '' while there is none, so they stay the same
     * elements, and keep focus, as the state flips.
     */
    reason?: string;
    onchange?: (value: string) => void;
    onkeydown?: (event: KeyboardEvent) => void;
  } = $props();

  const uid = $props.id();
  const inputId = $derived(id ?? `${uid}-input`);
  const invalid = $derived(!(optional && value === '') && !validAccent(value));
  const held = $derived(disabled && Boolean(reason));

  function input(event: Event) {
    const field = event.currentTarget as HTMLInputElement;
    if (disabled) {
      field.value = value.toUpperCase();
      return;
    }
    const raw = field.value.trim();
    const normalized = /^[0-9a-f]{6}$/i.test(raw) ? `#${raw}` : raw;
    onchange?.(normalized.toUpperCase());
  }
  async function copy() {
    if (!validAccent(value) || disabled) return;
    try {
      await Clipboard.SetText(value.toUpperCase());
      toast(msg('social.copied'), 'info');
    } catch {
      toast(msg('social.copyFailed'), 'danger');
    }
  }
</script>

{#snippet field()}
  <input
    id={inputId}
    class="input sm"
    type="text"
    value={value.toUpperCase()}
    readonly={readonly || held}
    disabled={disabled && !held}
    aria-disabled={held ? 'true' : undefined}
    placeholder="#RRGGBB"
    spellcheck={false}
    autocapitalize="characters"
    autocomplete="off"
    aria-labelledby="{uid}-name {uid}-hex"
    aria-describedby={describedby}
    aria-invalid={invalid || undefined}
    oninput={input}
    {onkeydown}
  />
{/snippet}

<div class="hex-field">
  <span id="{uid}-name" hidden>{label}</span>
  <label class="tag" id="{uid}-hex" for={inputId}>HEX</label>
  {#if reason !== undefined}
    <Tooltip text={held ? (reason ?? '') : ''}>{@render field()}</Tooltip>
  {:else}
    {@render field()}
  {/if}
  <!-- With no colour to copy it is refused in the Tab order and says why: the colour can turn invalid
       under its focus (a palette, a reset). A held field's says the field's reason; one its caller
       disables with no reason keeps it plainly disabled. -->
  <IconButton
    size="sm"
    label={msg('settings.copyHexOf', { name: label })}
    disabled={disabled || !validAccent(value)}
    reason={held ? (reason ?? '') : !disabled && !validAccent(value) ? msg('settings.copyHexNone') : ''}
    onclick={copy}
  ><Copy size="1.5rem" /></IconButton>
</div>

<style>
  .hex-field { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }
  .tag { color: var(--text-2); font-size: var(--font-xs); }
  .input { width: 10rem; padding: 0 var(--space-2); border-radius: var(--radius-sm); font-variant-numeric: tabular-nums; }
  .input[aria-invalid='true'] { border-color: var(--danger); }
  /* Held: the look of a locked field (global.css), focus and its ring kept. */
  .input[aria-disabled='true'] { border-color: var(--border); background: var(--hover); color: var(--text-3); cursor: default; }
</style>
