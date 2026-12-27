<script lang="ts">
  import Button from '../../lib/components/Button.svelte';
  import DeleteAccountModal from '../../lib/components/DeleteAccountModal.svelte';
  import Modal from '../../lib/components/Modal.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import SegmentedControl from '../../lib/components/SegmentedControl.svelte';
  import Toggle from '../../lib/components/Toggle.svelte';
  import { VISIBILITIES, type ProfileSettings, type Visibility } from '../../lib/services/account';
  import { FEED_KINDS } from '../../lib/services/social';
  import { FEED_KIND_LABELS } from '../../lib/social/feed';
  import { accountErrorText } from '../../lib/services/accountMessages';
  import { privacyPatch, withFeedKind } from '../../lib/profile/settingsPatch';
  import { visibilityLabel } from '../../lib/profile/view';
  import { isOffline, saveProfile, savingProfile } from '../../lib/stores/user';
  import { toast } from '../../lib/stores/toasts';
  import { msg } from '../../lib/i18n';

  let {
    open = $bindable(false),
    settings,
  }: {
    open?: boolean;
    settings: ProfileSettings;
  } = $props();

  const uid = $props.id();

  function toVisibility(value: string): Visibility {
    return VISIBILITIES.includes(value as Visibility) ? (value as Visibility) : 'friends';
  }

  function initialDraft(): ProfileSettings {
    return {
      ...settings,
      visibility: toVisibility(settings.visibility),
      showLibrary: settings.showLibrary,
      showPlaytime: settings.showPlaytime,
      showcase: [...(settings.showcase ?? [])],
      feedHidden: [...(settings.feedHidden ?? [])],
    };
  }

  let draft = $state<ProfileSettings>(initialDraft());
  let visibility = $state<string>(initialDraft().visibility);
  let error = $state('');
  let deleting = $state(false);

  const visibilityOptions = VISIBILITIES.map((id) => ({ id, label: visibilityLabel(id) }));

  const flags: { key: keyof Omit<ProfileSettings, 'showcase' | 'feedHidden' | 'visibility' | 'appearance' | 'statusEmoji' | 'statusText' | 'layout'>; label: string; sub: string }[] = [
    { key: 'showOnline', label: msg('social.flagOnlineLabel'), sub: msg('social.flagOnlineSub') },
    { key: 'showPlaying', label: msg('social.flagPlayingLabel'), sub: msg('social.flagPlayingSub') },
    { key: 'showLibrary', label: msg('social.flagLibraryLabel'), sub: msg('social.flagLibrarySub') },
    { key: 'showPlaytime', label: msg('social.flagPlaytimeLabel'), sub: msg('social.flagPlaytimeSub') },
    { key: 'showActivity', label: msg('social.recentActivityTitle'), sub: msg('social.flagActivitySub') },
    { key: 'showStats', label: msg('social.flagStatsLabel'), sub: msg('social.flagStatsSub') },
  ];

  async function save() {
    if ($savingProfile || $isOffline) return;
    error = '';
    try {
      if (!(await saveProfile({ profile: privacyPatch($state.snapshot(draft), toVisibility(visibility), settings) }))) {
        error = msg('profile.saveBusy');
        return;
      }
      open = false;
      toast(msg('social.settingsSaved'), 'success');
    } catch (err) {
      error = accountErrorText(err, msg('social.saveFailed'));
    }
  }
</script>

<Modal bind:open title={msg('social.profileSettingsTitle')} width="52rem">
  {#if $isOffline}
    <div class="offline"><Notice tone="warning" compact>{msg('social.settingsRequireConnection')}</Notice></div>
  {/if}

  <div class="group">
    <h4>{msg('social.whatOthersSee')}</h4>
    <p class="hint">{msg('social.visibilityExplain')}</p>
    <div class="rows">
      <div class="row">
        <div class="row-text">
          <span class="row-label" id="{uid}-visibility-label">{msg('social.whoSeesProfile')}</span>
          <span class="row-sub">{msg('social.friendsSeeMore')}</span>
        </div>
        <SegmentedControl options={visibilityOptions} labelledby="{uid}-visibility-label" bind:value={visibility} disabled={$isOffline} reason={$isOffline ? msg('social.settingsRequireConnection') : ''} />
      </div>
      {#each flags as flag (flag.key)}
        <div class="row">
          <div class="row-text">
            <span class="row-label" id="{uid}-{flag.key}-label">{flag.label}</span>
            <span class="row-sub" id="{uid}-{flag.key}-sub">{flag.sub}</span>
          </div>
          <Toggle
            checked={draft[flag.key]}
            labelledby="{uid}-{flag.key}-label"
            describedby="{uid}-{flag.key}-sub"
            disabled={$isOffline}
            reason={$isOffline ? msg('social.settingsRequireConnection') : ''}
            onchange={(v) => (draft[flag.key] = v)}
          />
        </div>
      {/each}
    </div>
  </div>

  <div class="group">
    <h4>{msg('social.feedPrivacyTitle')}</h4>
    <p class="hint">{msg('social.feedPrivacySub')}</p>
    <div class="rows">
      {#each FEED_KINDS as kind (kind)}
        {@const label = msg(FEED_KIND_LABELS[kind])}
        <div class="row">
          <div class="row-text">
            <span class="row-label" id="{uid}-feed-{kind}-label">{label}</span>
            {#if kind === 'played'}<span class="row-sub" id="{uid}-feed-{kind}-sub">{msg('social.feedKindPlayedSub')}</span>{/if}
          </div>
          <Toggle
            checked={!(draft.feedHidden ?? []).includes(kind)}
            labelledby="{uid}-feed-{kind}-label"
            describedby={kind === 'played' ? `${uid}-feed-${kind}-sub` : undefined}
            disabled={$isOffline || !draft.showActivity}
            reason={$isOffline ? msg('social.settingsRequireConnection') : !draft.showActivity ? msg('social.feedPrivacyNeedsActivity') : ''}
            onchange={(v) => {
              draft.feedHidden = withFeedKind(draft.feedHidden, kind, v);
            }}
          />
        </div>
      {/each}
    </div>
  </div>

  <div class="group danger">
    <h4>{msg('profile.dangerZoneTitle')}</h4>
    <p class="hint">{msg('profile.deleteAccountIntro')}</p>
    <!-- Refused in the Tab order, not disabled: it can hold focus when the connection goes. -->
    <Button
      variant="danger"
      disabled={$isOffline || $savingProfile}
      reason={$isOffline ? msg('social.settingsRequireConnection') : $savingProfile ? msg('social.saving') : ''}
      onclick={() => (deleting = true)}
    >
      {msg('profile.deleteAccountButton')}
    </Button>
  </div>

  {#snippet footer()}
    {#if error}<div class="failure"><Notice tone="danger" compact>{error}</Notice></div>{/if}
    <!-- Busy, not disabled, while the save waits: Save keeps the focus it was pressed with, and Cancel,
         refused meanwhile, stays reachable and says why. Offline, Save is refused the same way. -->
    <Button variant="ghost" disabled={$savingProfile} reason={$savingProfile ? msg('social.saving') : ''} onclick={() => (open = false)}>{msg('common.cancel')}</Button>
    <Button
      variant="primary"
      busy={$savingProfile}
      disabled={!$savingProfile && $isOffline}
      reason={$isOffline ? msg('social.settingsRequireConnection') : ''}
      onclick={save}
    >
      {$savingProfile ? msg('social.saving') : msg('common.save')}
    </Button>
  {/snippet}
</Modal>

{#if deleting}
  <DeleteAccountModal onclose={() => (deleting = false)} />
{/if}

<style>
  .group + .group {
    margin-top: var(--space-6);
  }

  .danger {
    padding-top: var(--space-4);
    border-top: 1px solid var(--border);
  }

  h4 {
    font-size: 1.2rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-3);
    margin-bottom: var(--space-2);
  }

  .hint {
    font-size: var(--font-xs);
    color: var(--text-3);
    margin-bottom: var(--space-3);
  }

  .rows {
    display: flex;
    flex-direction: column;
    list-style: none;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-6);
    padding: var(--space-3) 0;
  }

  .row + .row {
    border-top: 1px solid var(--border);
  }

  .row-text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .row-label {
    font-size: var(--font-md);
    font-weight: 500;
  }

  .row-sub {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .offline {
    margin-bottom: var(--space-4);
  }

  .failure {
    flex: 1;
    min-width: 0;
    margin-right: auto;
  }
</style>
