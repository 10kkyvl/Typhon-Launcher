<script lang="ts">
  import { onDestroy } from 'svelte';
  import { FolderOpen, FolderPlus } from '@lucide/svelte';
  import { t } from '../../i18n';
  import { actionErrorText } from '../../library/errors';
  import { selectFolder } from '../../services/settings';
  import { createLibrary } from '../../stores/settings';
  import { focusHandOff } from '../../utils/focusHandOff';
  import type { RequestText } from '../contracts';

  // What the desktop's library setup offers, reachable from a gamepad: the folder typed on the
  // on-screen keyboard, or picked in the system dialog. Once the library exists the settings store
  // has its path and the caller stops showing this; `next` is where focus goes then.
  let { focusPrefix, requestText, next }: {
    focusPrefix: string;
    requestText: RequestText;
    next: () => HTMLElement | null | undefined;
  } = $props();

  let root: HTMLElement | undefined = $state();
  let busy = $state(false);
  let failure = $state('');
  let alive = true;
  onDestroy(() => { alive = false; });

  async function create(pick: () => Promise<string | null>) {
    if (busy) return;
    const handOff = focusHandOff(() => root);
    failure = '';
    let parent: string | null;
    try {
      parent = await pick();
    } catch {
      if (alive) failure = $t('modals.librarySetupFolderDialogFailed');
      return;
    }
    if (!alive || !parent?.trim()) return;
    busy = true;
    try {
      await createLibrary(parent.trim());
    } catch (error) {
      if (alive) failure = actionErrorText(error, $t('modals.librarySetupCreateFailed'));
      return;
    } finally {
      busy = false;
    }
    await handOff(next);
  }

  const typed = () => requestText({ title: $t('modals.librarySetupChooseFolder'), initialValue: '', maxLength: 2048 });
  const browsed = () => selectFolder($t('modals.librarySetupChooseFolder'));
</script>

<div class="library-setup" bind:this={root}>
  <strong>{$t('modals.librarySetupDefaultTitle')}</strong>
  <p>{$t('modals.librarySetupIntro')}</p>
  <div class="bp-actions">
    <button class="bp-button bp-primary" data-bp-focus={`${focusPrefix}library-create`} aria-busy={busy || undefined} onclick={() => void create(typed)}><FolderPlus size={20} />{$t('modals.librarySetupCreate')}</button>
    <button class="bp-button" data-bp-focus={`${focusPrefix}library-browse`} onclick={() => void create(browsed)}><FolderOpen size={20} />{$t('modals.librarySetupBrowse')}</button>
  </div>
  {#if failure}<p class="bp-error" role="alert">{failure}</p>{/if}
</div>

<style>
  .library-setup { display: flex; flex-direction: column; gap: .88rem; padding: 1.43rem; border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border)); border-radius: 1.21rem; background: var(--surface); }
  .library-setup strong { font-size: 1.595rem; }
  .library-setup p { margin: 0; color: var(--text-2); font-size: 1.43rem; line-height: 1.5; }
</style>
