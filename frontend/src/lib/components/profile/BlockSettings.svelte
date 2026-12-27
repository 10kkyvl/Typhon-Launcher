<script lang="ts">
  import { untrack } from 'svelte';
  import { ArrowDown, ArrowUp, Trash2, X } from '@lucide/svelte';
  import Button from '../Button.svelte';
  import EmptyState from '../EmptyState.svelte';
  import IconButton from '../IconButton.svelte';
  import Select from '../Select.svelte';
  import TextArea from '../TextArea.svelte';
  import TextField from '../TextField.svelte';
  import type { TextAreaCounter } from '../textArea';
  import { msg } from '../../i18n';
  import { layoutErrorText, type LayoutError } from '../../profile/layout';
  import { showcaseTitle } from '../../profile/layoutView';
  import {
    COLLECTION_SOURCES,
    MAX_BLOCK_TITLE,
    MAX_CAPTION,
    MAX_COLLECTION_GAMES,
    MAX_TEXT_BODY,
    type ProfileBlock,
    type ProfileLayout,
  } from '../../services/account';
  import type { GameRef } from '../../services/profile';
  import GamePicker from './GamePicker.svelte';
  import { blockLabel } from './blockLabels';
  import { characters, fitAt } from './textLimit';
  import { blockPlace, blockRows, gameRows } from './rowFocus';
  import { focusHandOff } from '../../utils/focusHandOff';

  let {
    block,
    layout,
    titleOf,
    issue = null,
    disabled = false,
    onconfig,
    onremember,
    onremove,
    onclose,
  }: {
    block: ProfileBlock;
    layout: ProfileLayout;
    titleOf: (igdbId: number) => string;
    issue?: LayoutError | null;
    disabled?: boolean;
    onconfig: (patch: Record<string, unknown>) => void;
    onremember: (pick: { igdbId: number; game: GameRef }) => void;
    onremove: () => void;
    onclose: () => void;
  } = $props();

  const uid = $props.id();
  // The game that fills the list takes the picker away with the row that held focus: focus goes to the
  // words that say the list is full, which stand in its place, never to a Remove.
  let full = $state<HTMLElement>();
  const config = $derived(block.config);
  const name = $derived(blockLabel(block.type));
  const charError = (field: string) => (issue?.code === 'bad_chars' && issue.field === field ? layoutErrorText(issue) : '');
  const text = (key: string) => (typeof config[key] === 'string' ? (config[key] as string) : '');
  // While the draft saves, the settings refuse edits without turning disabled: a pointer press on Save
  // moves no focus in the macOS view, so focus may still be in here, and a disabled control drops it.
  const held = $derived(disabled ? msg('social.saving') : '');

  // Counted as the server counts its limits: in characters of the NFC form. A counter counts the draft,
  // as the title's does, not the field: while an IME composes, the field holds marked text that is not
  // there yet, and the counter would say it passes the limit.
  function counter(key: 'caption' | 'body', max: number): TextAreaCounter {
    return {
      max,
      measure: () => characters(text(key)),
      text: (count, limit) => msg('profile.fieldCounter', { count, max: limit }),
      limitText: (count, limit) => {
        if (count > limit) return msg('profile.fieldOver', { count: count - limit });
        if (count === limit) return msg('profile.fieldAt');
        return msg('profile.fieldNear', { count: limit - count });
      },
    };
  }

  // A one-line field has no counter of its own: its count stands beside its name, as a text area's
  // does, and stays out of its description, which is its error alone.
  const counted = (key: string, max: number) => msg('profile.fieldCounter', { count: characters(text(key)), max });

  // A typed text is held to its limit here, as the server counts it: the field shows what the draft
  // holds, so a refused part of a key or a paste does not stay on screen. The draft takes the composed
  // (NFC) form, which the layout's own check counts as the server does.
  //
  // A field that needed neither a cut nor the composed form is not written: a written `value` drops its
  // undo history. One that did is written here, with the caret after what was kept of the new part (at
  // the same place for a refused key): Svelte, writing it later, would put the caret back where it
  // stood in the uncut text, past what was kept.
  type Typed = 'title' | 'caption' | 'body';
  let fields = $state<{ title?: HTMLInputElement; caption?: HTMLTextAreaElement; body?: HTMLTextAreaElement }>({});

  function hold(key: Typed, next: string, max: number) {
    const field = fields[key];
    const at = field?.selectionStart ?? null;
    const fit = fitAt(text(key), next, max, at);
    const kept = fit.text.normalize('NFC');
    if (kept !== text(key)) onconfig({ [key]: kept });
    if (kept === next || !field || field !== document.activeElement) return;
    const end = fit.end ?? at;
    if (field.value !== kept) field.value = kept;
    if (end === null) return;
    const caret = Math.min(fit.text.slice(0, end).normalize('NFC').length, kept.length);
    field.setSelectionRange(caret, caret);
  }

  // While an IME composes, the field holds its marked text ("zhong" on its way to 中), which may pass
  // the limit the commit fits in: rewriting the field then breaks the composition. The field is left
  // alone and shows what it holds, the draft waits, and the text is held to its limit once, at the
  // commit, as the browser's own `maxlength` does.
  //
  // The commit is not read at `compositionend`: WebKit (the macOS view) sends it while the field still
  // holds the marked text and puts the commit in after it, with an input that is no longer composing.
  // Chromium (the Windows view) puts the commit in with the last input before it and sends none after.
  // So `compositionend` only notes that the composition is over: the commit is taken from the input
  // that follows, or a task later when none does (WebKit's edit comes after the page's microtasks), or
  // when the next composition starts first (a Korean syllable ending in Chromium's order).
  let marked = $state<{ key: Typed; value: string } | null>(null);
  const shown = (key: Typed) => (marked?.key === key ? marked.value : text(key));
  let ended: { key: Typed; max: number; timer: ReturnType<typeof setTimeout> } | null = null;

  function typed(key: Typed, next: string, max: number) {
    if (marked?.key !== key) hold(key, next, max);
    else if (ended?.key === key) commit(next);
    else marked = { key, value: next };
  }

  function composing(key: Typed) {
    if (ended) commit(fields[ended.key]?.value);
    marked = { key, value: fields[key]?.value ?? text(key) };
  }

  function composed(key: Typed, max: number) {
    if (marked?.key !== key) return;
    if (ended) clearTimeout(ended.timer);
    ended = { key, max, timer: setTimeout(() => commit(fields[key]?.value)) };
  }

  function commit(next: string | undefined) {
    if (!ended) return;
    const { key, max, timer } = ended;
    clearTimeout(timer);
    ended = null;
    // The draft first: the field goes back to showing it only once it holds the commit.
    if (marked?.key === key) hold(key, next ?? marked.value, max);
    marked = null;
  }

  $effect(() => () => {
    if (ended) clearTimeout(ended.timer);
  });

  const igdbId = $derived(typeof config.igdbId === 'number' ? config.igdbId : 0);
  const source = $derived(text('source'));
  const ids = $derived(
    Array.isArray(config.igdbIds) ? (config.igdbIds as unknown[]).filter((id): id is number => typeof id === 'number') : [],
  );

  const sources = $derived(
    COLLECTION_SOURCES.filter(
      (item) =>
        item === 'manual' ||
        item === source ||
        !layout.blocks.some(
          (other) => other.id !== block.id && other.type === 'collection' && other.config.source === item,
        ),
    ).map((item) => ({ id: item, label: item === 'manual' ? msg('profile.sourceManual') : showcaseTitle(item) })),
  );

  // A game moved or removed while focus is on one of its buttons: focus stays on that button, or goes
  // to the same button of the game now in its place. A removal under the words that say the list is
  // full hands their focus to the search for a game that comes back in their place.
  $effect.pre(() => {
    void ids;
    untrack(gameRows.catchLeaving);
  });

  // The settings close with their block: focus goes to the settings button of the block now in its
  // place in the grid, else of the one above, else to the control after the grid.
  function removeBlock() {
    const place = blockPlace(block.id, 'settings');
    const handOff = focusHandOff();
    onremove();
    void handOff(() => blockRows.leaveTarget(place));
  }

  function changeSource(next: string) {
    if (next === 'manual') onconfig({ source: next, title: '', igdbIds: [] });
    else onconfig({ source: next, title: undefined, igdbIds: undefined });
  }

  function shift(index: number, delta: number) {
    const next = [...ids];
    [next[index], next[index + delta]] = [next[index + delta], next[index]];
    onconfig({ igdbIds: next });
  }

  function pickPinned(pick: { igdbId: number; game: GameRef }) {
    onremember(pick);
    onconfig({ igdbId: pick.igdbId });
  }

  function pickCollection(pick: { igdbId: number; game: GameRef }) {
    onremember(pick);
    onconfig({ igdbIds: [...ids, pick.igdbId] });
  }
</script>

{#snippet titleField(label: string)}
  <div class="field" oncompositionstart={() => composing('title')} oncompositionend={() => composed('title', MAX_BLOCK_TITLE)}>
    <div class="field-label">
      <label id="{uid}-title-label" for="{uid}-title">{label}</label>
      <span class="counter">{counted('title', MAX_BLOCK_TITLE)}</span>
    </div>
    <TextField
      id="{uid}-title"
      labelledby="{uid}-title-label"
      readonly={disabled}
      error={charError('title')}
      bind:input={fields.title}
      bind:value={() => shown('title'), (next) => typed('title', next, MAX_BLOCK_TITLE)}
    />
  </div>
{/snippet}

<section class="settings" aria-label={msg('profile.blockSettings', { name })}>
  <div class="head">
    <h2>{name}</h2>
    <IconButton label={msg('common.close')} onclick={onclose}><X size="1.8rem" /></IconButton>
  </div>
  <div class="scroll">
    <div class="fields">
      {#if block.type === 'pinned'}
        <div class="field">
          <span class="field-label">{msg('profile.pinnedGame')}</span>
          <p class="current">{igdbId > 0 ? titleOf(igdbId) : msg('profile.pinnedNone')}</p>
          <GamePicker chosen={igdbId > 0 ? [igdbId] : []} {disabled} onpick={pickPinned} />
        </div>
        <div class="field" oncompositionstart={() => composing('caption')} oncompositionend={() => composed('caption', MAX_CAPTION)}>
          <TextArea
            label={msg('profile.pinnedCaption')}
            rows={3}
            counter={counter('caption', MAX_CAPTION)}
            readonly={disabled}
            error={charError('caption')}
            bind:textarea={fields.caption}
            bind:value={() => shown('caption'), (next) => typed('caption', next, MAX_CAPTION)}
          />
        </div>
      {:else if block.type === 'collection'}
        <div class="field">
          <span class="field-label" id="{uid}-source-label">{msg('profile.collectionSource')}</span>
          <Select options={sources} value={source} width="100%" labelledby="{uid}-source-label" {disabled} reason={held} onchange={changeSource} />
        </div>
        {#if source === 'manual'}
          {@render titleField(msg('profile.collectionTitle'))}
          <div class="field">
            <span class="field-label">
              {msg('profile.collectionGames')}
              <span class="counter">{msg('profile.fieldCounter', { count: ids.length, max: MAX_COLLECTION_GAMES })}</span>
            </span>
            {#if ids.length === 0}
              <EmptyState size="inline" title={msg('profile.collectionEmpty')} />
            {:else}
              <ul class="games">
                {#each ids as id, index (id)}
                  <li data-collection-game={id}>
                    <span class="game">{titleOf(id)}</span>
                    <IconButton
                      size="sm"
                      label={msg('social.moveUp', { title: titleOf(id) })}
                      data-row-control="up"
                      disabled={index === 0 || disabled}
                      reason={held || (index === 0 ? msg('profile.gameFirst') : '')}
                      onclick={() => shift(index, -1)}
                    >
                      <ArrowUp size="1.4rem" />
                    </IconButton>
                    <IconButton
                      size="sm"
                      label={msg('social.moveDown', { title: titleOf(id) })}
                      data-row-control="down"
                      disabled={index === ids.length - 1 || disabled}
                      reason={held || (index === ids.length - 1 ? msg('profile.gameLast') : '')}
                      onclick={() => shift(index, 1)}
                    >
                      <ArrowDown size="1.4rem" />
                    </IconButton>
                    <IconButton
                      size="sm"
                      label={msg('profile.collectionRemoveGame', { title: titleOf(id) })}
                      data-row-control="remove"
                      {disabled}
                      reason={held}
                      once
                      onclick={() => onconfig({ igdbIds: ids.filter((item) => item !== id) })}
                    >
                      <X size="1.4rem" />
                    </IconButton>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
          {#if ids.length < MAX_COLLECTION_GAMES}
            <div class="field" data-collection-add>
              <span class="field-label">{msg('profile.collectionAdd')}</span>
              <GamePicker chosen={ids} {disabled} onpick={pickCollection} returnFocus={() => full} />
            </div>
          {:else}
            <p class="hint" tabindex="-1" data-collection-full bind:this={full}>{msg('profile.collectionFull', { count: MAX_COLLECTION_GAMES })}</p>
          {/if}
        {:else}
          <p class="hint">{msg('profile.collectionAutoHint')}</p>
        {/if}
      {:else if block.type === 'text'}
        {@render titleField(msg('profile.textTitle'))}
        <div class="field" oncompositionstart={() => composing('body')} oncompositionend={() => composed('body', MAX_TEXT_BODY)}>
          <TextArea
            label={msg('profile.textBody')}
            rows={8}
            counter={counter('body', MAX_TEXT_BODY)}
            readonly={disabled}
            error={charError('body')}
            bind:textarea={fields.body}
            bind:value={() => shown('body'), (next) => typed('body', next, MAX_TEXT_BODY)}
          />
        </div>
      {:else}
        <p class="hint">{msg('profile.blockNoSettings')}</p>
        {#if block.type === 'completed'}
          <p class="hint">{msg('profile.completedVisibility')}</p>
        {/if}
      {/if}
    </div>
  </div>
  <div class="foot">
    <Button variant="ghost" {disabled} reason={held} once onclick={removeBlock}>
      <Trash2 size="1.4rem" />{msg('profile.removeBlock', { name })}
    </Button>
  </div>
</section>

<style>
  .settings {
    display: flex;
    flex-direction: column;
    max-height: calc(100dvh - var(--titlebar-h) - 12rem);
    padding: 1.8rem;
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    overflow: hidden;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  h2 {
    font-size: var(--font-lg);
  }

  .scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior-y: contain;
    scrollbar-gutter: stable;
    padding: 0.3rem;
    margin: var(--space-3) -0.3rem 0;
  }

  .fields {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    min-width: 0;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
  }

  .field-label {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.8rem;
    font-size: var(--font-xs);
    color: var(--text-2);
  }

  .counter {
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  .current {
    margin: 0;
    font-size: var(--font-sm);
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .games {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }

  .games li {
    display: flex;
    align-items: center;
    gap: 0.2rem;
    font-size: var(--font-sm);
  }

  .game {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .hint {
    margin: 0;
    font-size: var(--font-xs);
    line-height: 1.5;
    color: var(--text-3);
  }

  .foot {
    flex-shrink: 0;
    padding-top: var(--space-3);
  }
</style>
