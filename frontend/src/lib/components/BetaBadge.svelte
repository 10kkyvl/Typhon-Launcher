<script lang="ts">
  import { onMount } from 'svelte';
  import Chip from './Chip.svelte';
  import DropdownMenu from './DropdownMenu.svelte';
  import type { MenuItem } from './menu';
  import { inWails } from '../services/backend';
  import { betaReportRoute, isBeta } from '../services/selfupdateChannel';
  import { logsReason } from '../services/logsMessages';
  import { appInfo, exportLogs } from '../services/system';
  import { navigate } from '../stores/router';
  import { toast } from '../stores/toasts';
  import { authState } from '../stores/user';
  import { msg } from '../i18n';

  let channel = $state<string | undefined>();
  let version = $state('');

  onMount(() => {
    appInfo()
      .then((info) => {
        channel = info.channel;
        version = info.version;
      })
      .catch((err) => toast(logsReason(err), 'danger'));
  });

  const items = $derived<MenuItem[]>([{ id: 'report', label: msg('ui.betaReport') }]);

  async function report() {
    if (betaReportRoute($authState) === 'ticket') {
      navigate('support', { view: 'new', topic: 'launcher', subject: msg('tickets.betaSubject', { version }) });
      return;
    }
    if (!inWails) {
      toast(msg('settings.aboutLogsDesktopOnly'));
      return;
    }
    try {
      await exportLogs();
      toast(msg('ui.betaReportLogsSaved'), 'success');
    } catch (err) {
      toast(logsReason(err), 'danger');
    }
  }
</script>

{#if isBeta(channel)}
  <DropdownMenu {items} align="left" onselect={report}>
    {#snippet trigger({ props })}
      <Chip {...props} size="compact" variant="accent" aria-label={msg('ui.betaBadgeTitle', { version })}>{msg('ui.betaBadge')}</Chip>
    {/snippet}
  </DropdownMenu>
{/if}
