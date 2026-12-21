<script lang="ts">
  import { createDialogLifetime } from '../../components/dialogLifetime';
  import { onDestroy } from 'svelte';
  import { FolderOpen, FolderPlus, Keyboard } from '@lucide/svelte';
  import { t } from '../../i18n';
  import { actionErrorText } from '../../library/errors';
  import { proposeLibraryPath, selectFolder } from '../../services/settings';
  import { createLibrary } from '../../stores/settings';
  import { focusHandOff } from '../../utils/focusHandOff';
  import type { RequestText } from '../contracts';

  // What the desktop's library setup offers, reachable from a gamepad: the folder typed on the
  // on-screen keyboard, or picked in the system dialog, then the library folder it would give, shown
  // before anything is created. Once the library exists the settings store has its path and the
  // caller stops showing this; `next` is where focus goes then.
  let { focusPrefix, requestText, next }: {
    focusPrefix: string;
    requestText: RequestText;
    next: () => HTMLElement | null | undefined;
  } = $props();

  let root: HTMLElement | undefined = $state();
  let busy = $state(false);
  let failure = $state('');
  let parent = $state('');
  let proposed = $state('');
  const lifetime = createDialogLifetime();
  let handOff: ReturnType<typeof focusHandOff> | undefined;
  onDestroy(() => {
    // settings:updated can remove setup before the create call returns.
    if (handOff) void handOff(next);
  });

  async function choose(pick: () => Promise<string | null>) {
    if (busy) return;
    lifetime.advance();
    const heard = lifetime.capture();
    failure = '';
    let picked: string | null;
    try {
      picked = await pick();
    } catch {
      if (heard()) failure = $t('modals.librarySetupFolderDialogFailed');
      return;
    }
    const folder = picked?.trim();
    if (!heard() || !folder) return;
    try {
      const path = await proposeLibraryPath(folder);
      if (!heard()) return;
      parent = folder;
      proposed = path;
    } catch (error) {
      if (!heard()) return;
      parent = '';
      proposed = '';
      failure = actionErrorText(error, $t('modals.librarySetupFolderUnsuitable'));
    }
  }

  async function create() {
    if (busy || !parent) return;
    handOff = focusHandOff(() => root);
    lifetime.advance();
    failure = '';
    busy = true;
    try {
      await createLibrary(parent);
    } catch (error) {
      handOff = undefined;
      if (lifetime.alive) failure = actionErrorText(error, $t('modals.librarySetupCreateFailed'));
      return;
    } finally {
      busy = false;
    }
  }

  const typed = () => requestText({ title: $t('modals.librarySetupChooseFolder'), initialValue: parent, maxLength: 2048 });
  const browsed = () => selectFolder($t('modals.librarySetupChooseFolder'));
</script>

<div class="library-setup" bind:this={root}>
  <strong>{$t('modals.librarySetupDefaultTitle')}</strong>
  <p>{$t('modals.librarySetupIntro')}</p>
  <div class="folder">
    <span class="label">{$t('modals.librarySetupFolderLabel')}</span>
    <span class="path" class:empty={!proposed}>{proposed || $t('modals.librarySetupFolderPlaceholder')}</span>
  </div>
  <div class="bp-actions">
    {#if proposed}<button class="bp-button bp-primary" data-bp-focus={`${focusPrefix}library-create`} aria-busy={busy || undefined} onclick={() => void create()}><FolderPlus size={20} />{$t('modals.librarySetupCreate')}</button>{/if}
    <button class="bp-button" data-bp-focus={`${focusPrefix}library-type`} onclick={() => void choose(typed)}><Keyboard size={20} />{$t('modals.librarySetupTypePath')}</button>
    <button class="bp-button" data-bp-focus={`${focusPrefix}library-browse`} onclick={() => void choose(browsed)}><FolderOpen size={20} />{$t('modals.librarySetupBrowse')}</button>
  </div>
  {#if failure}<p class="bp-error" role="alert">{failure}</p>{/if}
</div>

<style>
  .library-setup { display: flex; flex-direction: column; gap: .88rem; padding: 1.43rem; border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border)); border-radius: 1.21rem; background: var(--surface); }
  .library-setup strong { font-size: 1.595rem; }
  .library-setup p { margin: 0; color: var(--text-2); font-size: 1.43rem; line-height: 1.5; }
  .folder { display: flex; flex-direction: column; gap: .33rem; min-width: 0; }
  .label { color: var(--text-2); font-size: 1.21rem; }
  .path { font-size: 1.43rem; overflow-wrap: anywhere; }
  .path.empty { color: var(--text-2); }
</style>
