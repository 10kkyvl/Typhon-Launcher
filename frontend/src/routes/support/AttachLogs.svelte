<script lang="ts">
  import Toggle from '../../lib/components/Toggle.svelte';
  import { msg } from '../../lib/i18n';

  let {
    checked = $bindable(false),
    disabled = false,
    reason,
    onchange,
  }: {
    checked?: boolean;
    disabled?: boolean;
    /** Why the switch is disabled, as on Toggle: with one it stays reachable and says it. */
    reason?: string;
    onchange?: (checked: boolean) => void;
  } = $props();

  const uid = $props.id();
</script>

<div class="attach">
  <Toggle
    {checked}
    {disabled}
    {reason}
    labelledby="{uid}-label"
    describedby="{uid}-hint"
    onchange={(next) => {
      checked = next;
      onchange?.(next);
    }}
  />
  <div class="text">
    <span class="label" id="{uid}-label">{msg('tickets.attachLogs')}</span>
    <span class="hint" id="{uid}-hint">{msg('tickets.attachLogsHint')}</span>
  </div>
</div>

<style>
  .attach {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
  }

  .text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .label {
    font-size: var(--font-sm);
    color: var(--text);
  }

  .hint {
    font-size: var(--font-xs);
    line-height: 1.45;
    color: var(--text-3);
  }
</style>
