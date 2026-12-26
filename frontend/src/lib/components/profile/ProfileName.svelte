<script lang="ts">
  import type { Snippet } from 'svelte';
  import { t } from '../../i18n';
  import Tooltip from '../Tooltip.svelte';

  let { badges, children }: { badges?: string[]; children: Snippet } = $props();

  const uid = $props.id();
  const roles = ['developer', 'admin', 'tester', 'spark', 'storm'] as const;
  const visible = $derived.by(() => {
    const grants = new Set(Array.isArray(badges) ? badges : []);
    if (grants.has('storm')) grants.delete('spark');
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
                <path fill="none" stroke="url(#{id})" stroke-width="2.6"
                  d="M6.5 6.8 1.8 12l4.7 5.2M17.5 6.8l4.7 5.2-4.7 5.2M14.6 3 9.4 21" />
              {:else if role === 'admin'}
                <path fill="none" stroke="url(#{id})" stroke-width="2.2"
                  d="M11 2.4Q12 1.8 13 2.4C15 3.6 17 4.4 19.6 5Q21 5.3 21 6.8V11C21 16.2 17.9 19.6 13 21.7Q12 22.2 11 21.7C6.1 19.6 3 16.2 3 11V6.8Q3 5.3 4.4 5Q8 4.2 11 2.4Z" />
                <path d="M11.3 7.4Q12 5.7 12.7 7.4Q13.5 10 16.2 10.9Q17.9 11.6 16.2 12.3Q13.5 13.2 12.7 15.8Q12 17.5 11.3 15.8Q10.5 13.2 7.8 12.3Q6.1 11.6 7.8 10.9Q10.5 10 11.3 7.4Z" />
              {:else if role === 'tester'}
                <path fill="none" stroke="url(#{id})" stroke-width="2.2"
                  d="M8 2h8M9 2v6.2Q9 9 8.6 9.7L3.1 18.9C2.3 20.3 3.2 22 5 22h14c1.8 0 2.7-1.7 1.9-3.1l-5.5-9.2Q15 9 15 8.2V2" />
                <path d="M4.5 18C10 18 11.6 13.8 17.9 15.2L21 21H3Z" />
                <circle cx="11" cy="13" r="1.25" />
              {:else if role === 'spark'}
                <path d="M9.8 4C10 2.3 12 2.3 12.2 4C13.1 9.7 14.3 10.9 20 11.8C21.7 12 21.7 14 20 14.2C14.3 15.1 13.1 16.3 12.2 22C12 23.7 10 23.7 9.8 22C8.9 16.3 7.7 15.1 2 14.2C.3 14 .3 12 2 11.8C7.7 10.9 8.9 9.7 9.8 4Z" />
                <path d="M18.4 1.6Q19 .1 19.6 1.6Q20.2 3.8 22.4 4.4Q23.9 5 22.4 5.6Q20.2 6.2 19.6 8.4Q19 9.9 18.4 8.4Q17.8 6.2 15.6 5.6Q14.1 5 15.6 4.4Q17.8 3.8 18.4 1.6Z" />
              {:else}
                <path fill-rule="evenodd"
                  d="M1.2 7.6Q.8 5.4 2.7 6.5L6.4 9Q7.5 9.8 8.1 8.5L10.9 3Q12 1 13.1 3L15.9 8.5Q16.5 9.8 17.6 9L21.3 6.5Q23.2 5.4 22.8 7.6L20.8 15.5Q20.5 17 19 17H5Q3.5 17 3.2 15.5ZM11.3 9.3Q12 8.2 12.7 9.3L14.1 11.3Q14.6 12 14.1 12.7L12.7 14.7Q12 15.8 11.3 14.7L9.9 12.7Q9.4 12 9.9 11.3Z" />
                <path fill="none" stroke="url(#{id})" stroke-width="2.4" d="M5.5 20.5h13" />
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
    width: 2.4rem;
    height: 2.4rem;
    border-radius: var(--radius-xs);
    cursor: help;
  }
  .spark { --badge-ink: color-mix(in oklch, var(--logo-arc-light) 68%, var(--danger)); }
  .storm { --badge-ink: var(--warning); }
  .developer { --badge-ink: var(--logo-arc-light); }
  .admin { --badge-ink: var(--danger); }
  .tester { --badge-ink: var(--success); }
  svg {
    width: 100%;
    height: 100%;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
