<script lang="ts">
  import type { Snippet } from 'svelte';
  import { t } from '../../i18n';
  import Tooltip from '../Tooltip.svelte';

  let { badges, children }: { badges?: string[]; children: Snippet } = $props();

  const uid = $props.id();
  const roles = ['developer', 'admin', 'tester', 'plus', 'ultra'] as const;
  const visible = $derived.by(() => {
    const grants = new Set(Array.isArray(badges) ? badges : []);
    if (grants.has('ultra')) grants.delete('plus');
    return roles.filter((role) => grants.has(role));
  });
</script>

{#if visible.length}
  <div class="profile-name">
    {@render children()}
    <div class="badges">
      {#each visible as role (role)}
        {@const id = `${uid}-${role}`}
        {@const label = $t(`profile.badge.${role}`)}
        <Tooltip text={label} describe={false}>
          <!-- svelte-ignore a11y_no_noninteractive_tabindex (Tab reveals the same role name as hover.) -->
          <span class="badge {role}" role="img" aria-label={label} tabindex="0">
            <svg aria-hidden="true" viewBox="0 0 24 24" fill="url(#{id})">
              <defs>
                <linearGradient {id} gradientUnits="userSpaceOnUse" x1="7" y1="1" x2="16" y2="23">
                  <stop stop-color="color-mix(in srgb, var(--badge-ink) 48%, var(--text))" />
                  <stop offset=".48" stop-color="var(--badge-ink)" />
                  <stop offset="1" stop-color="color-mix(in srgb, var(--badge-ink) 80%, var(--bg))" />
                </linearGradient>
              </defs>
              {#if role === 'developer'}
                <path d="M8 5Q6.8 8.8 3.4 12Q6.8 15.2 8 19Q4 17.5 .3 12Q4 6.5 8 5ZM16 5Q20 6.5 23.7 12Q20 17.5 16 19Q17.2 15.2 20.6 12Q17.2 8.8 16 5ZM16.5 1Q15 5.4 13.4 13Q12.3 19.6 7.5 23Q9 18.5 10.6 11Q11.7 4.4 16.5 1Z" />
              {:else if role === 'admin'}
                <path fill-rule="evenodd" d="M12 1.5C14.8 3.4 17.5 4.3 20.8 4.8V11.4Q20.8 18.8 12 22.5Q3.2 18.8 3.2 11.4V4.8Q8 4.1 12 1.5ZM12 4Q15.4 6.1 18.5 6.6V11.2Q18.5 17 12 20Q5.5 17 5.5 11.2V6.6Q8.6 6.1 12 4Z" />
                <path d="M12 6Q12.9 10 17 11.3Q12.9 12.4 12 17Q11.1 12.4 7 11.3Q11.1 10 12 6Z" />
              {:else if role === 'tester'}
                <path fill="none" stroke="url(#{id})" stroke-linecap="round" stroke-width="2.1" d="M8 2.3H16M9.5 2.3V9L3 19Q1.8 21.4 4.8 21.4H19.2Q22.2 21.4 21 19L14.5 9V2.3" />
                <path d="M4 19Q11 18.8 17.4 13Q16.6 16 14 17.6Q17 17 19 15.8L21 21H4Z" />
                <circle cx="10.82" cy="13" r="1.32" />
              {:else if role === 'plus'}
                <path d="M10 3h2l.8 6.1a2.5 2.5 0 0 0 2.1 2.1L21 12v2l-6.1.8a2.5 2.5 0 0 0-2.1 2.1L12 23h-2l-.8-6.1a2.5 2.5 0 0 0-2.1-2.1L1 14v-2l6.1-.8a2.5 2.5 0 0 0 2.1-2.1Z" />
                <path d="M19 1q.7 3.2 4 4-3.3.8-4 4-.7-3.2-4-4 3.3-.8 4-4Z" />
              {:else}
                <path fill-rule="evenodd" d="M1 5.5 7.5 10 12 2l4.5 8L23 5.5 20 17H4ZM12 8.5 9.8 12l2.2 3.5 2.2-3.5Z" />
                <path d="M4.5 19h15l-.6 2.5H5.1Z" />
              {/if}
            </svg>
          </span>
        </Tooltip>
      {/each}
    </div>
  </div>
{:else}
  {@render children()}
{/if}

<style>
  .profile-name, .badges {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    min-width: 0;
  }
  .profile-name { column-gap: var(--space-3); }
  .badge {
    display: inline-flex;
    width: 2.1rem;
    height: 2.1rem;
    border-radius: var(--radius-xs);
    cursor: help;
  }
  .plus { --badge-ink: color-mix(in oklch, var(--logo-arc-light) 68%, var(--danger)); }
  .ultra { --badge-ink: var(--warning); }
  .developer { --badge-ink: var(--logo-arc-light); }
  .admin { --badge-ink: var(--danger); }
  .tester { --badge-ink: var(--success); }
  svg { width: 100%; height: 100%; }
</style>
