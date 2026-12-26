<script lang="ts">
  import { Eye, RefreshCw, Trash2 } from '@lucide/svelte';
  import Button from '../../lib/components/Button.svelte';
  import Card from '../../lib/components/Card.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import Select from '../../lib/components/Select.svelte';
  import SettingsRow from '../../lib/components/SettingsRow.svelte';
  import TextLink from '../../lib/components/TextLink.svelte';
  import Toggle from '../../lib/components/Toggle.svelte';
  import DiscordCard from './DiscordCard.svelte';
  import LanSettingsRow from './LanSettingsRow.svelte';
  import LibraryCard from './LibraryCard.svelte';
  import { errorCode, msg, type MessageKey } from '../../lib/i18n';
  import { actionErrorText, sentence } from '../../lib/library/errors';
  import { SCREENSHOT_HOTKEYS } from '../../lib/services/screenshots';
  import { OVERLAY_HOTKEYS } from '../../lib/services/overlay';
  import type { GameMode, Settings } from '../../lib/services/settings';
  import { settings, updateSettings, updateSettingsReporting } from '../../lib/stores/settings';
  import { toast } from '../../lib/stores/toasts';
  import { authState } from '../../lib/stores/user';
  import { overlayReason, type SettingsPage } from './settingsPage.svelte';

  // The general tab: startup, game mode, the overlay and screenshots, the library, the interface,
  // privacy, account sync and Discord. The overlay status, the sync actions and the dialogs these
  // rows open are the page's: they outlive a switch of tabs.
  let { page }: { page: SettingsPage } = $props();

  const current = $derived($settings);
  const scaleValue = $derived(String(Math.round(($settings?.uiScale ?? 1) * 100)));

  const accountReady = $derived($authState === 'authenticated');
  const syncOn = $derived(current?.accountSync ?? false);
  const needsAccount = $derived(accountReady ? undefined : msg('settings.generalSyncNeedsAccountSub'));
  // Auto-away and Sync now act on the synced account: off without one, then off while sync is.
  const needsSync = $derived(needsAccount ?? (syncOn ? undefined : msg('settings.generalSyncOffReason')));

  let syncBusy = $state(false);
  async function setAccountSync(enabled: boolean) {
    if (syncBusy) return;
    syncBusy = true;
    try {
      await updateSettings({ accountSync: enabled });
    } finally {
      syncBusy = false;
    }
  }

  function set(patch: Partial<Settings>) {
    updateSettings(patch);
  }

  const portable = $derived(page.appInfo?.portable ?? false);
  // Go registers the startup entry for any build that asks, and only the app facts say this one is
  // portable: until they arrive the switch shows its saved state and waits.
  const startupReason = $derived.by(() => {
    if (page.appInfo === null) return page.appInfoFailed ? msg('settings.aboutSystemFailed') : msg('common.loading');
    return portable ? msg('settings.generalLaunchOnStartupPortable') : undefined;
  });

  async function setLaunchOnStartup(value: boolean) {
    await updateSettingsReporting({ launchOnStartup: value }, (err) => {
      toast(actionErrorText(err, msg('state.settingsSaveFailed')), 'danger');
    });
  }

  // Windows-only rows wait for the platform: drawn on a guess, a Mac would show them while the app
  // facts are pending or after their read failed.
  const gameModePlatformRows = $derived(page.appInfo !== null && page.appInfo.platform !== 'darwin');
  const trayEnabled = $derived(current?.minimizeToTray ?? true);

  function setGameMode(change: Partial<GameMode>) {
    const base = current?.gameMode ?? { highPerformance: false, hideLauncher: false, raisePriority: false };
    updateSettings({ gameMode: { ...base, ...change } });
  }

  const overlayHotkeyOptions = OVERLAY_HOTKEYS.map((key) => ({ id: key, label: key }));
  const overlayHotkey = $derived.by(() => {
    const id = current?.overlayHotkey ?? OVERLAY_HOTKEYS[0];
    return overlayHotkeyOptions.some((o) => o.id === id) ? id : OVERLAY_HOTKEYS[0];
  });
  const overlayStatusFailed = $derived(
    page.overlayInfoFailed || (!!page.overlayInfo?.supported && !!(page.overlayInfo.error || page.overlayInfo.screenshotError)),
  );
  // A status failure comes from registering a hotkey, not from an apply: a key another program holds is
  // named, any other reason is said alone.
  function keyFailure(error: string, hotkey: string, taken: MessageKey, plain: MessageKey): string {
    if (errorCode(error) === 'overlay.hotkey_unavailable') return msg(taken, { hotkey });
    return sentence(overlayReason(error)) || msg(plain);
  }
  const overlayStatusText = $derived.by(() => {
    if (page.overlayInfoFailed) return msg('settings.overlayStatusUnknown');
    if (!page.overlayInfo) return '';
    const { supported, enabled, hotkey, error, screenshotHotkey, screenshotError } = page.overlayInfo;
    if (!supported) return msg('settings.overlayStatusUnsupported');
    const overlay = error && keyFailure(error, hotkey, 'settings.overlayStatusKeyTaken', 'settings.overlaySaveErrorPlain');
    const screenshot = screenshotError && keyFailure(screenshotError, screenshotHotkey, 'settings.overlayStatusShotKeyTaken', 'settings.screenshotsSaveErrorPlain');
    if (overlay && screenshot) return msg('settings.overlayStatusBoth', { overlay, screenshot });
    const failure = overlay || screenshot;
    if (failure) return failure;
    if (enabled) return msg('settings.overlayStatusOn', { hotkey });
    return msg('settings.overlayStatusOff');
  });

  const screenshotHotkeyOptions = SCREENSHOT_HOTKEYS.map((key) => ({ id: key, label: key }));
  const screenshotHotkey = $derived.by(() => {
    const id = current?.screenshotHotkey ?? SCREENSHOT_HOTKEYS[0];
    return screenshotHotkeyOptions.some((o) => o.id === id) ? id : SCREENSHOT_HOTKEYS[0];
  });

  async function setScreenshots(patch: Partial<Settings>) {
    await updateSettingsReporting(patch, (err) => {
      const reason = overlayReason(err);
      toast(
        reason ? msg('settings.screenshotsSaveError', { reason }) : msg('settings.screenshotsSaveErrorPlain'),
        'danger',
      );
    });
  }
</script>

<div class="settings-grid">
  <div class="settings-column">
    <Card title={msg('settings.generalStartupCardTitle')}>
      <SettingsRow
        label={msg('settings.generalLaunchOnStartupLabel')}
        hint={msg('settings.generalLaunchOnStartupSub')}
        disabledReason={startupReason}
      >
        {#snippet children({ labelId, detailIds, disabled, reason })}
          <Toggle
            checked={!portable && (current?.launchOnStartup ?? false)}
            {disabled}
            {reason}
            labelledby={labelId}
            describedby={detailIds}
            onchange={(v) => void setLaunchOnStartup(v)}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalMinimizeToTrayLabel')} hint={msg('settings.generalMinimizeToTraySub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.minimizeToTray ?? true} labelledby={labelId} describedby={hintId} onchange={(v) => set({ minimizeToTray: v })} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalDiscordRpcLabel')} hint={msg('settings.generalDiscordRpcSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.discordRichPresence ?? false} labelledby={labelId} describedby={hintId} onchange={(v) => set({ discordRichPresence: v })} />
        {/snippet}
      </SettingsRow>
    </Card>

    <Card title={msg('settings.gameModeCardTitle')}>
      <p class="intro">{msg('settings.gameModeDuring')}</p>
      {#if gameModePlatformRows}
        <SettingsRow label={msg('settings.gameModePowerLabel')} hint={msg('settings.gameModePowerSub')}>
          {#snippet children({ labelId, hintId })}
            <Toggle
              checked={current?.gameMode?.highPerformance ?? false}
              labelledby={labelId}
              describedby={hintId}
              onchange={(v) => setGameMode({ highPerformance: v })}
            />
          {/snippet}
        </SettingsRow>
      {/if}
      <SettingsRow
        label={msg('settings.gameModeHideLabel')}
        hint={msg('settings.gameModeHideSub')}
        disabledReason={trayEnabled ? undefined : msg('settings.gameModeHideNeedsTray')}
      >
        {#snippet children({ labelId, detailIds, disabled, reason })}
          <Toggle
            checked={trayEnabled && (current?.gameMode?.hideLauncher ?? false)}
            {disabled}
            {reason}
            labelledby={labelId}
            describedby={detailIds}
            onchange={(v) => setGameMode({ hideLauncher: v })}
          />
        {/snippet}
      </SettingsRow>
      {#if gameModePlatformRows}
        <SettingsRow label={msg('settings.gameModePriorityLabel')} hint={msg('settings.gameModePrioritySub')}>
          {#snippet children({ labelId, hintId })}
            <Toggle
              checked={current?.gameMode?.raisePriority ?? false}
              labelledby={labelId}
              describedby={hintId}
              onchange={(v) => setGameMode({ raisePriority: v })}
            />
          {/snippet}
        </SettingsRow>
      {/if}
    </Card>

    <Card title={msg('settings.overlayCardTitle')}>
      <SettingsRow label={msg('settings.overlayEnabledLabel')} hint={msg('settings.overlayEnabledSub')} note={msg('settings.overlayExclusiveNote')}>
        {#snippet children({ labelId, hintId })}
          <Toggle
            checked={current?.overlayEnabled ?? true}
            labelledby={labelId}
            describedby={hintId}
            onchange={(v) => page.setOverlay({ overlayEnabled: v })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.overlayHotkeyLabel')} hint={msg('settings.overlayHotkeySub')}>
        {#snippet children({ labelId, hintId })}
          <Select
            labelledby={labelId}
            describedby={hintId}
            value={overlayHotkey}
            width="22rem"
            options={overlayHotkeyOptions}
            onchange={(id) => page.setOverlay({ overlayHotkey: id })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.screenshotsEnabledLabel')} hint={msg('settings.screenshotsEnabledSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle
            checked={current?.screenshotsEnabled ?? true}
            labelledby={labelId}
            describedby={hintId}
            onchange={(v) => setScreenshots({ screenshotsEnabled: v })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.screenshotHotkeyLabel')} hint={msg('settings.screenshotHotkeySub')}>
        {#snippet children({ labelId, hintId })}
          <Select
            labelledby={labelId}
            describedby={hintId}
            value={screenshotHotkey}
            width="22rem"
            options={screenshotHotkeyOptions}
            onchange={(id) => setScreenshots({ screenshotHotkey: id })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.overlayStatusLabel')}>
        {#snippet below({ labelId })}
          <!-- The overlay's state, refreshed by events: a change is said politely; a failure sits on a
               danger plate, which says nothing of its own on opening the page. -->
          <div role="status" aria-labelledby={labelId}>
            {#if overlayStatusFailed}
              <Notice tone="danger" compact announce={false}>{overlayStatusText}</Notice>
            {:else}
              <span class="status-text">{overlayStatusText}</span>
            {/if}
          </div>
          {#if page.overlayError}<div class="message"><Notice tone="danger" compact>{page.overlayError}</Notice></div>{/if}
        {/snippet}
      </SettingsRow>
    </Card>

    <LibraryCard {page} />

    <Card title={msg('settings.generalExperimentalCardTitle')}>
      <LanSettingsRow />
    </Card>
  </div>

  <div class="settings-column">
    <Card title={msg('settings.generalInterfaceCardTitle')}>
      <SettingsRow label={msg('settings.language')} hint={msg('settings.languageSub')}>
        {#snippet children({ labelId, hintId })}
          <!-- Each language by its own name, read the same whatever the interface's language. -->
          <Select
            labelledby={labelId}
            describedby={hintId}
            value={$settings?.language ?? 'system'}
            width="22rem"
            options={[
              { id: 'system', label: msg('settings.languageSystem') },
              { id: 'ru', label: 'Русский' },
              { id: 'en', label: 'English' },
              { id: 'pt-BR', label: msg('bp.settings.languagePortuguese') },
              { id: 'es', label: msg('bp.settings.languageSpanish') },
              { id: 'de', label: msg('bp.settings.languageGerman') },
            ]}
            onchange={(id) => set({ language: id })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalUiScaleLabel')} hint={msg('settings.generalUiScaleSub')}>
        {#snippet children({ labelId, hintId })}
          <Select
            labelledby={labelId}
            describedby={hintId}
            value={scaleValue}
            width="22rem"
            options={[
              { id: '90', label: '90%' },
              { id: '100', label: msg('settings.generalUiScaleDefaultOption') },
              { id: '110', label: '110%' },
              { id: '125', label: '125%' },
            ]}
            onchange={(id) => set({ uiScale: Number(id) / 100 })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalAnimationsLabel')} hint={msg('settings.generalAnimationsSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.animationsEnabled ?? true} labelledby={labelId} describedby={hintId} onchange={(v) => set({ animationsEnabled: v })} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalHwAccelLabel')} hint={msg('settings.generalHwAccelSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.hardwareAcceleration ?? true} labelledby={labelId} describedby={hintId} onchange={(v) => set({ hardwareAcceleration: v })} />
        {/snippet}
      </SettingsRow>
    </Card>

    <Card title={msg('settings.generalPrivacyCardTitle')}>
      <SettingsRow label={msg('settings.generalPrivacyStatsLabel')} hint={msg('settings.generalPrivacyStatsSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.anonymousUsageStats ?? false} labelledby={labelId} describedby={hintId} onchange={(v) => set({ anonymousUsageStats: v })} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalPrivacyDiagLabel')} hint={msg('settings.generalPrivacyDiagSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.anonymousDiagnostics ?? false} labelledby={labelId} describedby={hintId} onchange={(v) => set({ anonymousDiagnostics: v })} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalPrivacyHeartbeatLabel')} hint={msg('settings.generalPrivacyHeartbeatSub')}>
        {#snippet children({ labelId, hintId })}
          <Toggle checked={current?.sessionHeartbeat ?? true} labelledby={labelId} describedby={hintId} onchange={(v) => set({ sessionHeartbeat: v })} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalPrivacyShowSentLabel')} hint={msg('settings.generalPrivacyShowSentSub')}>
        {#snippet children({ hintId })}
          <Button size="sm" aria-describedby={hintId} onclick={() => (page.sentDataOpen = true)}>
            <Eye size="1.5rem" strokeWidth={1.8} />
            {msg('settings.generalPrivacyShowSentButton')}
          </Button>
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalPrivacySessionStateLabel')} hint={msg('settings.generalPrivacySessionStateSub')}>
        {#snippet below()}
          <TextLink onclick={() => page.openLegalDoc({ id: 'privacy', title: msg('settings.generalPrivacyPolicyLinkLabel') })}>
            {msg('settings.generalPrivacyPolicyLinkLabel')}
          </TextLink>
        {/snippet}
      </SettingsRow>
    </Card>

    <Card title={msg('settings.generalSyncCardTitle')}>
      <SettingsRow label={msg('settings.generalSyncEnableLabel')} hint={msg('settings.generalSyncEnableSub')} disabledReason={needsAccount ?? (syncBusy ? msg('modals.actionRunning') : undefined)}>
        {#snippet children({ labelId, detailIds, disabled, reason })}
          <Toggle checked={syncOn} labelledby={labelId} describedby={detailIds} {disabled} {reason} onchange={setAccountSync} />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalAutoAwayLabel')} hint={msg('settings.generalAutoAwaySub')} disabledReason={needsSync}>
        {#snippet children({ labelId, detailIds, disabled, reason })}
          <Toggle
            checked={current?.presenceAutoAway ?? true}
            labelledby={labelId}
            describedby={detailIds}
            {disabled}
            {reason}
            onchange={(v) => set({ presenceAutoAway: v })}
          />
        {/snippet}
      </SettingsRow>
      <SettingsRow label={msg('settings.generalSyncNowLabel')} hint={msg('settings.generalSyncNowSub')} disabledReason={needsSync}>
        {#snippet children({ detailIds, disabled, reason })}
          <Button size="sm" aria-describedby={detailIds} {disabled} {reason} busy={page.syncingNow} onclick={page.runSyncNow}>
            <RefreshCw size="1.5rem" strokeWidth={1.8} />
            {page.syncingNow ? msg('settings.generalSyncNowRunning') : msg('settings.generalSyncNowLabel')}
          </Button>
        {/snippet}
      </SettingsRow>
      <div class="danger-zone">
        <SettingsRow label={msg('settings.generalSyncForgetLabel')} hint={msg('settings.generalSyncForgetSub')} disabledReason={needsAccount}>
          {#snippet children({ detailIds, disabled, reason })}
            <Button size="sm" variant="danger" aria-describedby={detailIds} {disabled} {reason} busy={page.forgettingRemote} onclick={page.askForgetRemote}>
              <Trash2 size="1.5rem" strokeWidth={1.8} />
              {page.forgettingRemote ? msg('settings.generalSyncForgetRunning') : msg('settings.generalSyncForgetLabel')}
            </Button>
          {/snippet}
        </SettingsRow>
      </div>
    </Card>

    {#if accountReady}
      <DiscordCard />
    {/if}
  </div>
</div>

<style>
  .intro {
    margin: 0 0 var(--space-1);
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .status-text {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .message {
    margin-top: var(--space-2);
  }

  /* An action that cannot be undone stands apart, on its own danger plate. */
  .danger-zone {
    margin-top: var(--space-3);
    padding: 0 var(--space-4);
    border: 1px solid color-mix(in srgb, var(--danger) 30%, transparent);
    border-radius: var(--radius-md);
    background: var(--danger-subtle);
  }
</style>
