<script lang="ts">
  import { Plus, Trash2 } from '@lucide/svelte';
  import { untrack } from 'svelte';
  import type { ScheduleWindow } from '../services/settings';
  import { msg } from '../i18n';
  import Button from './Button.svelte';
  import EmptyState from './EmptyState.svelte';
  import Chip from './Chip.svelte';
  import IconButton from './IconButton.svelte';
  import Tooltip from './Tooltip.svelte';

  let {
    windows,
    labelledby,
    describedby,
    disabled = false,
    reason,
    onchange,
  }: {
    windows: ScheduleWindow[];
    /** Id of the visible label that names the schedule: the editor is then a group with that name. */
    labelledby?: string;
    /** Id of the text that says what the schedule does. */
    describedby?: string;
    /** Out of reach, the windows still shown and read (a disabled settings row). */
    disabled?: boolean;
    /**
     * Why it is disabled, one for the whole editor (a settings row holds all of it), handed to every
     * control: as on Button, each stays in the Tab order (the time fields read-only), is aria-disabled,
     * is described by the reason, shows it as its hint and changes nothing. Pass '' while there is none.
     */
    reason?: string;
    onchange: (next: ScheduleWindow[]) => void;
  } = $props();

  const weekdays = [
    { value: 1, label: 'settings.downloadsScheduleMon' },
    { value: 2, label: 'settings.downloadsScheduleTue' },
    { value: 3, label: 'settings.downloadsScheduleWed' },
    { value: 4, label: 'settings.downloadsScheduleThu' },
    { value: 5, label: 'settings.downloadsScheduleFri' },
    { value: 6, label: 'settings.downloadsScheduleSat' },
    { value: 0, label: 'settings.downloadsScheduleSun' },
  ] as const;

  const held = $derived(disabled && Boolean(reason));

  // A rejected save must not take the half-edited row away from the user, so
  // the rows live here and the parent only learns of each change.
  let draft = $state<ScheduleWindow[]>(untrack(() => windows.map((w) => ({ ...w, days: [...w.days] }))));

  function emit() {
    onchange($state.snapshot(draft));
  }

  function toggleDay(index: number, day: number) {
    const days = draft[index].days;
    draft[index].days = days.includes(day) ? days.filter((d) => d !== day) : [...days, day].sort((a, b) => a - b);
    emit();
  }

  function setTime(index: number, field: 'from' | 'to', input: HTMLInputElement) {
    if (disabled) {
      input.value = draft[index][field];
      return;
    }
    draft[index][field] = input.value;
    emit();
  }

  function add() {
    draft.push({ days: [0, 1, 2, 3, 4, 5, 6], from: '01:00', to: '07:00' });
    emit();
  }

  function remove(index: number) {
    draft.splice(index, 1);
    emit();
  }
</script>

{#snippet field(index: number, which: 'from' | 'to', label: string)}
  <input
    class="input time"
    type="time"
    aria-label={label}
    disabled={disabled && !held}
    readonly={held}
    aria-disabled={held ? 'true' : undefined}
    value={draft[index][which]}
    onchange={(e) => setTime(index, which, e.currentTarget)}
  />
{/snippet}

{#snippet time(index: number, which: 'from' | 'to', label: string)}
  {#if reason !== undefined}
    <Tooltip text={held ? (reason ?? '') : ''}>{@render field(index, which, label)}</Tooltip>
  {:else}
    {@render field(index, which, label)}
  {/if}
{/snippet}

<div class="schedule" role={labelledby ? 'group' : undefined} aria-labelledby={labelledby} aria-describedby={describedby}>
  {#if draft.length === 0}
    <EmptyState size="inline" title={msg('settings.downloadsScheduleEmpty')} />
  {:else}
    {#each draft as item, i (i)}
      <div class="row">
        <div class="days" role="group" aria-label={msg('settings.downloadsScheduleDays')}>
          {#each weekdays as day (day.value)}
            <Chip selected={item.days.includes(day.value)} {disabled} {reason} onclick={() => toggleDay(i, day.value)}>
              {msg(day.label)}
            </Chip>
          {/each}
        </div>
        <div class="times">
          {@render time(i, 'from', msg('settings.downloadsScheduleFrom'))}
          <span class="dash" aria-hidden="true">—</span>
          {@render time(i, 'to', msg('settings.downloadsScheduleTo'))}
          <IconButton once label={msg('settings.downloadsScheduleRemove')} size="sm" {disabled} {reason} onclick={() => remove(i)}>
            <Trash2 size="1.5rem" strokeWidth={1.8} />
          </IconButton>
        </div>
      </div>
    {/each}
    <p class="hint">{msg('settings.downloadsScheduleOvernight')}</p>
  {/if}
  <div class="actions">
    <Button size="sm" {disabled} {reason} onclick={add}>
      <Plus size="1.4rem" strokeWidth={2} />
      {msg('settings.downloadsScheduleAdd')}
    </Button>
  </div>
</div>

<style>
  .schedule {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-width: 0;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3) var(--space-5);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--surface-2);
  }

  .days {
    display: flex;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  .times {
    display: flex;
    align-items: center;
    gap: var(--space-3);
  }

  .time {
    width: 12rem;
  }

  .dash {
    color: var(--text-3);
  }

  .hint {
    margin: 0;
    font-size: var(--font-sm);
    color: var(--text-3);
  }

  .hint {
    font-size: var(--font-xs);
  }

  .actions {
    display: flex;
  }
</style>
