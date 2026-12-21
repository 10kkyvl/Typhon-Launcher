<script lang="ts">
  import { RotateCcw } from '@lucide/svelte';
  import Button from '../../lib/components/Button.svelte';
  import { msg } from '../../lib/i18n';
  import { layoutErrorText, type LayoutError } from '../../lib/profile/layout';
  import { isOffline } from '../../lib/stores/user';

  interface Props {
    saving: boolean;
    dirty: boolean;
    saveError: string;
    layoutError: string;
    statusProblem: LayoutError | null;
    unfilled: boolean;
    onreset: () => void;
    oncancel: () => void;
    onsave: () => void;
  }

  let { saving, dirty, saveError, layoutError, statusProblem, unfilled, onreset, oncancel, onsave }: Props = $props();

  // Why Save is refused, in the words the bar shows for it; '' while it is free or busy.
  const saveRefusal = $derived(
    saving
      ? ''
      : $isOffline
        ? msg('social.editRequiresConnection')
        : !dirty
          ? msg('state.accountErrorNoChanges')
          : statusProblem
            ? layoutErrorText(statusProblem)
            : unfilled
              ? msg('profile.fillBlocks')
              : '',
  );
</script>

<div class="topbar">
  <div class="topbar-text">
    <strong>{msg('profile.editingTitle')}</strong>
    {#if saveError || layoutError}
      <span class="topbar-sub error" role="alert">{saveError || layoutError}</span>
    {:else if statusProblem}
      <span class="topbar-sub error">{layoutErrorText(statusProblem)}</span>
    {:else if unfilled}
      <span class="topbar-sub">{msg('profile.fillBlocks')}</span>
    {:else}
      <span class="topbar-sub">{msg('profile.editingHint')}</span>
    {/if}
  </div>
  <!-- Refused, never disabled, while the save runs: a pointer press on Save moves no focus in
       the macOS view, so either may still hold it. -->
  <Button once size="sm" variant="ghost" disabled={saving} reason={saving ? msg('social.saving') : ''} onclick={onreset}>
    <RotateCcw size="1.4rem" strokeWidth={1.8} />{msg('profile.resetLayout')}
  </Button>
  <Button variant="ghost" disabled={saving} reason={saving ? msg('social.saving') : ''} onclick={oncancel}>{msg('common.cancel')}</Button>
  <!-- Busy, not disabled, while it waits: it keeps the focus it was pressed with. Refused, it
       stays in the Tab order and says why: the reason changes under a focus it holds (the
       connection coming back to an unchanged draft), it never turns disabled. -->
  <Button
    variant="primary"
    busy={saving}
    disabled={saveRefusal !== ''}
    reason={saveRefusal}
    onclick={onsave}
  >
    {saving ? msg('social.saving') : msg('common.save')}
  </Button>
</div>

<style>
  /* sticks over: profile canvas. The canvas sets its own surfaces and ink, so the bar wears them. */
  .topbar {
    position: sticky;
    top: 0;
    z-index: var(--z-sticky);
    display: flex;
    align-items: center;
    gap: var(--space-3);
    margin: var(--space-4) 0;
    padding: var(--space-3) var(--space-4);
    background: var(--surface-2);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-pop);
  }

  .topbar-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .topbar-text strong {
    font-size: var(--font-md);
    font-weight: 600;
  }

  .topbar-sub {
    font-size: var(--font-xs);
    color: var(--text-3);
    overflow-wrap: anywhere;
  }

  .topbar-sub.error {
    color: var(--danger);
  }

  /* On a page narrower than the old 1100 px floor gave (102.8rem, AppShell.svelte) the bar's text would
     keep a sliver beside its three buttons: the text takes the bar's whole line and the buttons follow
     under it, at the end. The panel stays beside the canvas. */
  @container page (width < 102.8rem) {
    .topbar {
      flex-wrap: wrap;
      justify-content: flex-end;
    }

    .topbar-text {
      flex-basis: 100%;
    }
  }
</style>
