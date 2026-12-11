<script lang="ts">
  import { untrack } from 'svelte';
  import { FolderOpen, Pencil, Plus, Trash2 } from '@lucide/svelte';
  import Tooltip from './Tooltip.svelte';
  import Button from './Button.svelte';
  import ConfirmModal from './ConfirmModal.svelte';
  import IconButton from './IconButton.svelte';
  import Notice from './Notice.svelte';
  import StatusBadge from './StatusBadge.svelte';
  import Toggle from './Toggle.svelte';
  import { addToSteamPrompt, deleteProfilePrompt } from '../confirm/prompts';
  import { msg } from '../i18n';
  import { propertiesErrorText } from '../game/propertiesErrors';
  import {
    addProfile,
    addProfileToSteam,
    createProfileShortcut,
    getProfiles,
    profileSteamStatus,
    removeProfile,
    removeProfileFromSteam,
    selectGameExecutable,
    updateProfile,
    type LibraryGame,
    type ProfileView,
    type SteamStatus,
  } from '../services/library';
  import type { Candidate } from '../services/install';
  import { toast } from '../stores/toasts';
  import { truncateMiddle } from '../utils/format';
  import { focusHandOff } from '../utils/focusHandOff';
  import { nextIndex } from '../utils/roving';

  let {
    game,
    candidates,
    adminShown,
  }: {
    game: LibraryGame;
    candidates: Candidate[];
    adminShown: boolean;
  } = $props();

  const uid = $props.id();

  interface Editor {
    id: string | null;
    name: string;
    executable: string;
    argsLine: string;
    admin: boolean;
  }

  let profiles = $state<ProfileView[]>([]);
  let steam = $state<Record<string, SteamStatus>>({});
  let loadError = $state('');
  let editor = $state<Editor | null>(null);
  let editorError = $state('');
  let busy = $state(false);
  // Which of the buttons that set `busy` was pressed: that one stays focused and busy, the others wait.
  let acting = $state('');
  let rowError = $state('');
  let deleting = $state<ProfileView | null>(null);
  let steamAdding = $state<string | null>(null);
  let candidateGroup = $state<HTMLElement>();
  let seq = 0;

  const signature = $derived(
    JSON.stringify([game.id, game.profiles, game.lastProfile, game.executable, game.launchArgs, game.runAsAdmin, game.shortcutPath]),
  );

  function errorText(err: unknown, action: string): string {
    return propertiesErrorText(err, action);
  }

  $effect(() => {
    void signature;
    untrack(() => void load(game.id));
  });

  async function load(gameId: string) {
    const mine = ++seq;
    loadError = '';
    let list: ProfileView[];
    try {
      list = await getProfiles(gameId);
    } catch (err) {
      if (mine !== seq) return;
      loadError = errorText(err, msg('modals.profilesLoadFailed'));
      return;
    }
    if (mine !== seq) return;
    // A row the reload removes takes focus on it away (the Delete of a profile just deleted): that
    // focus goes to "Add profile".
    const hand = focusHandOff();
    profiles = list;
    void hand(() => section?.querySelector<HTMLElement>('[data-add-profile]'));
    const states = await Promise.allSettled(list.map((p) => profileSteamStatus(gameId, p.id)));
    if (mine !== seq) return;
    const next: Record<string, SteamStatus> = {};
    states.forEach((state, i) => {
      if (state.status === 'fulfilled') next[list[i].id] = state.value;
      else loadError = errorText(state.reason, msg('games.steamFailed'));
    });
    steam = next;
  }

  let section = $state<HTMLElement>();
  let nameInput = $state<HTMLInputElement>();
  // The profile whose Edit opened the editor, '' for "Add profile": the focus goes back there on close.
  let opener = '';

  // The button that opens the editor stays but turns disabled: focus still on it then counts as
  // fallen, and goes into the editor's name.
  function openEditor(next: Editor, event: MouseEvent) {
    const pressed = event.currentTarget instanceof HTMLButtonElement ? event.currentTarget : null;
    // The opener stays held while the editor is open: focus left on it goes on into the editor.
    const hand = focusHandOff(() => (pressed?.getAttribute('aria-disabled') === 'true' ? pressed : null));
    editorError = '';
    editor = next;
    opener = next.id ?? '';
    void hand(() => nameInput);
  }

  function startAdd(event: MouseEvent) {
    openEditor({ id: null, name: '', executable: game.executable, argsLine: '', admin: false }, event);
  }

  function startEdit(p: ProfileView, event: MouseEvent) {
    openEditor({ id: p.id, name: p.name, executable: p.executable, argsLine: p.argsLine, admin: p.runAsAdmin }, event);
  }

  // The editor goes with its Save or Cancel: focus one of them held goes back to what opened it. The
  // profile may have been deleted under its editor: its Edit is gone, "Add profile" stands in.
  async function closeEditor(hand = focusHandOff()) {
    editor = null;
    await hand(() => {
      const edits = [...(section?.querySelectorAll<HTMLElement>('[data-edit-profile]') ?? [])];
      return edits.find((el) => opener !== '' && el.dataset.editProfile === opener) ?? section?.querySelector<HTMLElement>('[data-add-profile]');
    });
  }

  async function browse() {
    if (!editor || busy) return;
    editorError = '';
    try {
      const path = await selectGameExecutable(
        msg('modals.profilesExeDialog', { title: game.title }),
        game.installDir,
        editor.executable,
      );
      if (path && editor) editor.executable = path;
    } catch (err) {
      editorError = errorText(err, msg('modals.profilesSaveFailed'));
    }
  }

  async function save() {
    if (!editor || busy) return;
    const hand = focusHandOff();
    const current = editor;
    busy = true;
    acting = 'save';
    editorError = '';
    const input = {
      name: current.name.trim(),
      executable: current.executable,
      argsLine: current.argsLine,
      runAsAdmin: current.admin,
    };
    let saved = false;
    try {
      if (current.id === null) await addProfile(game.id, input);
      else await updateProfile(game.id, current.id, input);
      saved = true;
    } catch (err) {
      editorError = errorText(err, msg('modals.profilesSaveFailed'));
    } finally {
      busy = false;
      acting = '';
    }
    if (saved) await closeEditor(hand);
  }

  async function confirmDelete() {
    const target = deleting;
    if (!target) return;
    try {
      await removeProfile(game.id, target.id);
      toast(msg('modals.profilesDeleted'), 'success');
    } catch (err) {
      toast(errorText(err, msg('modals.profilesDeleteFailed')), 'danger');
    }
  }

  async function shortcut(p: ProfileView) {
    if (busy) return;
    busy = true;
    acting = `shortcut:${p.id}`;
    rowError = '';
    try {
      await createProfileShortcut(game.id, p.id);
      toast(msg('modals.profilesShortcutDone'), 'success');
    } catch (err) {
      rowError = errorText(err, msg('modals.profilesShortcutFailed'));
      toast(rowError, 'danger');
    } finally {
      busy = false;
      acting = '';
    }
  }

  async function steamToggle(p: ProfileView, added: boolean) {
    if (busy) return;
    busy = true;
    acting = `steam:${p.id}`;
    rowError = '';
    try {
      if (added) {
        await removeProfileFromSteam(game.id, p.id);
        toast(msg('games.steamRemoved'), 'success');
      } else {
        await addProfileToSteam(game.id, p.id);
        toast(msg('games.steamAdded'), 'success');
      }
      steam = { ...steam, [p.id]: { ...steam[p.id], added: !added } };
    } catch (err) {
      rowError = errorText(err, msg('games.steamFailed'));
      toast(rowError, 'danger');
    } finally {
      busy = false;
      acting = '';
    }
  }

  const editHeld = $derived(busy ? msg('modals.actionRunning') : msg('modals.profilesEditorOpen'));
  const canSave = $derived(Boolean(editor && editor.name.trim() !== '' && editor.executable !== ''));

  // The found files are a radio group: the arrows move the choice and the focus together.
  function moveCandidate(event: KeyboardEvent) {
    if (event.altKey || event.ctrlKey || event.metaKey || !editor) return;
    const radios = [...(candidateGroup?.querySelectorAll<HTMLElement>('[role="radio"]') ?? [])];
    const next = nextIndex(radios.indexOf(event.currentTarget as HTMLElement), candidates.length, event.key, { orientation: 'vertical' });
    if (next === null) return;
    event.preventDefault();
    editor.executable = candidates[next].path;
    radios[next]?.focus();
  }

  const chosenIndex = $derived(editor ? candidates.findIndex((candidate) => candidate.path === editor?.executable) : -1);
</script>

<section class="section" bind:this={section}>
  <div class="row spread">
    <h4>{msg('modals.profilesTitle')}</h4>
    <Button size="sm" data-add-profile disabled={busy || editor !== null} reason={editHeld} onclick={startAdd}>
      <Plus size="1.5rem" strokeWidth={1.8} />
      {msg('modals.profilesAdd')}
    </Button>
  </div>
  <p class="hint">{msg('modals.profilesHint')}</p>

  {#if loadError}
    <Notice tone="danger" compact>{loadError}</Notice>
  {/if}
  {#if rowError}
    <Notice tone="danger" compact announce={false}>{rowError}</Notice>
  {/if}

  <ul class="list">
    {#each profiles as p (p.id)}
      {@const status = steam[p.id]}
      <li class="item">
        <div class="head">
          <span class="name">{p.isDefault ? msg('games.profileDefault') : p.name}</span>
          {#if p.isLast}<StatusBadge kind="accent" dot={false} label={msg('modals.profilesLast')} />{/if}
          {#if p.runAsAdmin}<StatusBadge kind="accent" dot={false} label={msg('modals.propertiesAdminTitle')} />{/if}
          {#if !p.isDefault}
            <span class="grow"></span>
            <IconButton size="sm" label={msg('modals.profilesEdit')} data-edit-profile={p.id} disabled={busy || editor !== null} reason={editHeld} onclick={(event) => startEdit(p, event)}>
              <Pencil size="1.5rem" strokeWidth={1.8} />
            </IconButton>
            <IconButton size="sm" label={msg('modals.profilesDelete')} disabled={busy} reason={msg('modals.actionRunning')} onclick={() => (deleting = p)}>
              <Trash2 size="1.5rem" strokeWidth={1.8} />
            </IconButton>
          {/if}
        </div>
        <p class="path" title={p.executable}>{truncateMiddle(p.executable, 70)}</p>
        {#if p.argsLine}<p class="hint">{p.argsLine}</p>{/if}
        {#if p.isDefault}<p class="hint">{msg('modals.profilesDefaultNote')}</p>{/if}
        <div class="row">
          {#if p.shortcutPath}
            <span class="hint">{msg('modals.profilesShortcutDone')}</span>
          {:else}
            <Button size="sm" variant="ghost" disabled={busy && acting !== `shortcut:${p.id}`} reason={msg('modals.actionRunning')} busy={acting === `shortcut:${p.id}`} onclick={() => shortcut(p)}>
              {msg('modals.profilesShortcut')}
            </Button>
          {/if}
          {#if status && status.supported && status.installed}
            <Button
              size="sm"
              variant="ghost"
              disabled={busy && acting !== `steam:${p.id}`}
              reason={msg('modals.actionRunning')}
              busy={acting === `steam:${p.id}`}
              onclick={() => (status.added ? steamToggle(p, true) : (steamAdding = p.id))}
            >
              {status.added ? msg('modals.profilesSteamRemove') : msg('modals.profilesSteamAdd')}
            </Button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>

  {#if editor}
    <div class="editor">
      <label class="field">
        <span class="label">{msg('modals.profilesName')}</span>
        <input
          class="input sm"
          type="text"
          maxlength="40"
          bind:this={nameInput}
          spellcheck="false"
          autocomplete="off"
          placeholder={msg('modals.profilesNamePlaceholder')}
          bind:value={editor.name}
        />
      </label>

      <div class="field">
        <span class="label" id="{uid}-exe-label">{msg('modals.profilesExe')}</span>
        <p class="path">{editor.executable || msg('modals.profilesExeNone')}</p>
        {#if candidates.length > 0}
          <div class="candidates" role="radiogroup" aria-labelledby="{uid}-exe-label" bind:this={candidateGroup}>
            {#each candidates as candidate, index (candidate.path)}
              <Tooltip text={candidate.path}>
                <button
                  type="button"
                  class="candidate"
                  role="radio"
                  aria-checked={candidate.path === editor.executable}
                  tabindex={index === chosenIndex || (chosenIndex < 0 && index === 0) ? 0 : -1}
                  onclick={() => editor && (editor.executable = candidate.path)}
                  onkeydown={moveCandidate}
                >
                  {truncateMiddle(candidate.path, 70)}
                </button>
              </Tooltip>
            {/each}
          </div>
        {/if}
        <div>
          <Button size="sm" disabled={busy} reason={msg('modals.actionRunning')} onclick={browse}>
            <FolderOpen size="1.5rem" strokeWidth={1.8} />
            {msg('modals.profilesExeBrowse')}
          </Button>
        </div>
      </div>

      <label class="field">
        <span class="label">{msg('modals.profilesArgs')}</span>
        <input
          class="input sm"
          type="text"
          spellcheck="false"
          autocomplete="off"
          placeholder={msg('modals.propertiesArgsPlaceholder')}
          bind:value={editor.argsLine}
        />
      </label>

      {#if adminShown}
        <div class="row spread">
          <span class="label" id="{uid}-properties-admin-label">{msg('modals.propertiesAdminTitle')}</span>
          <Toggle bind:checked={editor.admin} labelledby="{uid}-properties-admin-label" />
        </div>
      {/if}

      {#if editorError}
        <Notice tone="danger" compact>{editorError}</Notice>
      {/if}

      <div class="row">
        <Button size="sm" variant="primary" disabled={(busy && acting !== 'save') || !canSave} reason={busy ? msg('modals.actionRunning') : msg('modals.profilesSaveIncomplete')} busy={acting === 'save'} onclick={save}>
          {msg('modals.profilesSave')}
        </Button>
        <Button size="sm" variant="ghost" disabled={busy} reason={msg('modals.actionRunning')} onclick={() => closeEditor()}>
          {msg('common.cancel')}
        </Button>
      </div>
    </div>
  {/if}
</section>

{#if deleting}
  <ConfirmModal prompt={deleteProfilePrompt(deleting.name)} onconfirm={confirmDelete} onclose={() => (deleting = null)} />
{/if}

{#if steamAdding !== null}
  {@const target = profiles.find((p) => p.id === steamAdding)}
  {#if target}
    <ConfirmModal
      prompt={addToSteamPrompt()}
      onconfirm={() => steamToggle(target, false)}
      onclose={() => (steamAdding = null)}
    />
  {/if}
{/if}

<style>
  .section {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  h4 {
    margin: 0;
    font-size: var(--font-sm);
    color: var(--text);
  }

  .label {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .path {
    margin: 0;
    font-size: var(--font-sm);
    color: var(--text-2);
    word-break: break-all;
  }

  .hint {
    margin: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .spread {
    justify-content: space-between;
  }

  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .item {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    padding: var(--space-3);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--surface-2);
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .name {
    font-size: var(--font-sm);
    color: var(--text);
  }

  .grow {
    flex: 1;
  }

  .editor {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-3);
    border: 1px solid var(--accent-bright);
    border-radius: var(--radius-md);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .candidates {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    max-height: 12rem;
    overflow-y: auto;
  }

  .candidate {
    text-align: left;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: transparent;
    color: var(--text-2);
    font-size: var(--font-sm);
    cursor: pointer;
  }

  .candidate:hover {
    border-color: var(--border-strong);
    color: var(--text);
  }

  .candidate[aria-checked='true'] {
    border-color: var(--accent-bright);
    color: var(--text);
  }

  /* Inside the scrolling list: the shared ring is drawn inward, where the list does not clip it. */
  .candidate:focus-visible {
    outline-offset: -2px;
  }
</style>
