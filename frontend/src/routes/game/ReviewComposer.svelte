<script lang="ts">
  import Button from '../../lib/components/Button.svelte';
  import ConfirmModal from '../../lib/components/ConfirmModal.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import Spinner from '../../lib/components/Spinner.svelte';
  import { AccountError } from '../../lib/services/account';
  import {
    limits as fetchLimits,
    mine as fetchMine,
    remove as removeReview,
    save as saveReview,
    type Eligibility,
    type Limits,
    type Mine,
  } from '../../lib/services/reviews';
  import { eligibilityMessage } from '../../lib/game/reviewEligibility';
  import { reviewFieldMessage, reviewToastMessage } from '../../lib/game/reviewMessages';
  import { notifyReviewsChanged } from '../../lib/game/reviewsRefresh';
  import { toast } from '../../lib/stores/toasts';
  import { authState } from '../../lib/stores/user';
  import { msg, type MessageKey } from '../../lib/i18n';
  import { focusableIn } from '../../lib/layers/focus';
  import { focusHandOff } from '../../lib/utils/focusHandOff';
  import { nextIndex } from '../../lib/utils/roving';

  let {
    canonicalGameId,
    home,
  }: {
    canonicalGameId: string;
    /** Where focus lands when what it was on has gone and nothing of the composer is left to press. */
    home?: () => HTMLElement | null | undefined;
  } = $props();

  const uid = $props.id();

  const VERDICTS: { value: boolean; mark: string; label: MessageKey }[] = [
    { value: true, mark: '👍', label: 'reviews.composerRecommend' },
    { value: false, mark: '👎', label: 'reviews.composerNotRecommend' },
  ];

  let verdictGroup = $state<HTMLElement>();

  // A radio group: the arrows move the choice and the focus together, wrapping at the ends.
  function moveVerdict(event: KeyboardEvent) {
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const radios = [...(verdictGroup?.querySelectorAll<HTMLElement>('[role="radio"]') ?? [])];
    const next = nextIndex(radios.indexOf(event.currentTarget as HTMLElement), VERDICTS.length, event.key, { orientation: 'both' });
    if (next === null) return;
    event.preventDefault();
    recommended = VERDICTS[next].value;
    radios[next]?.focus();
  }

  const RETRY_CODES = new Set([
    'account_muted',
    'review_account_too_new',
    'review_not_played',
    'review_repost_cooldown',
    'review_post_cooldown',
    'review_daily_limit',
    'review_edit_cooldown',
  ]);

  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let mine = $state<Mine | null>(null);
  let limits = $state<Limits | null>(null);
  let editing = $state(false);
  let recommended = $state<boolean | null>(null);
  let body = $state('');
  let saving = $state(false);
  let confirmDeleteOpen = $state(false);
  let fieldError = $state('');
  let mineTitle = $state<HTMLElement>();

  const authed = $derived($authState === 'authenticated');
  const isEdit = $derived(!!mine?.review);
  const formVisible = $derived(!!mine && ((!mine.review && mine.eligibility.canPost) || editing));
  const runeCount = $derived([...body].length);
  const tooLong = $derived(limits !== null && runeCount > limits.maxBodyRunes);
  const disabledPublish = $derived(
    recommended === null || !limits || runeCount < limits.minBodyRunes || runeCount > limits.maxBodyRunes,
  );
  // Until the limits are read there is nothing to say yet: Publish waits, natively disabled.
  const publishReason = $derived.by(() => {
    if (!limits) return '';
    if (recommended === null) return msg('reviews.composerChooseFirst');
    if (runeCount < limits.minBodyRunes) return msg('reviews.errorTooShort', { min: limits.minBodyRunes });
    if (runeCount > limits.maxBodyRunes) return msg('reviews.errorTooLong', { max: limits.maxBodyRunes });
    return '';
  });

  let loadToken = 0;

  // `inPlace` keeps what is on screen until the answer instead of a spinner: a retry keeps its notice
  // and focused button, a publish its busy button. `keepDraft` refreshes what the server allows around
  // an open form: the typed text, the verdict and the form stay, and a failed refresh leaves them.
  async function load(id: string, { inPlace = false, keepDraft = false } = {}) {
    const token = ++loadToken;
    if (!inPlace && !keepDraft) phase = 'loading';
    try {
      const [mineResult, limitsResult] = await Promise.all([fetchMine(id), fetchLimits()]);
      if (token !== loadToken) return;
      mine = mineResult;
      limits = limitsResult;
      if (!keepDraft) {
        editing = false;
        recommended = null;
        body = '';
        fieldError = '';
      }
      phase = 'ready';
    } catch {
      if (token === loadToken && !keepDraft) phase = 'error';
    }
  }

  let retrying = $state(false);
  let content = $state<HTMLElement>();

  async function retry(): Promise<boolean> {
    await load(canonicalGameId, { inPlace: true });
    return phase !== 'error';
  }

  $effect(() => {
    const id = canonicalGameId;
    if (!authed || !id) {
      loadToken += 1;
      mine = null;
      phase = 'ready';
      return;
    }
    void load(id);
  });

  $effect(() => {
    const id = canonicalGameId;
    const retryAt = mine?.eligibility.canPost === false ? Date.parse(mine.eligibility.retryAt) : NaN;
    if (!authed || !id || Number.isNaN(retryAt)) return;
    const delay = Math.min(Math.max(retryAt - Date.now() + 1000, 1000), 2_147_000_000);
    const timer = setTimeout(() => void load(id, { keepDraft: editing }), delay);
    return () => clearTimeout(timer);
  });

  function describeEligibility(elig: Eligibility): string {
    const result = eligibilityMessage(elig);
    if (result.kind === 'muted' || result.kind === 'unavailable') return msg(result.key);
    if (result.kind === 'playtime') return msg(result.key, result.params);
    if (result.kind === 'retry') return msg(result.key, { time: msg(result.retry.key, result.retry.params) });
    return '';
  }

  function startEdit() {
    if (!mine?.review) return;
    recommended = mine.review.recommended;
    body = mine.review.body;
    fieldError = '';
    editing = true;
  }

  function cancelEdit() {
    editing = false;
    fieldError = '';
  }

  // What focus can land on in the composer, else outside it: the published review's heading, the
  // first control left (a Retry, the verdict of a new review), else the caller's place.
  function landing(): HTMLElement | null | undefined {
    return mineTitle ?? (content ? focusableIn(content)[0] : undefined) ?? home?.();
  }

  async function submit() {
    if (disabledPublish || saving || recommended === null) return;
    const id = canonicalGameId;
    const handOff = focusHandOff();
    saving = true;
    fieldError = '';
    try {
      await saveReview(id, recommended, body);
      notifyReviewsChanged();
      if (id === canonicalGameId) {
        // Publish stays busy until the review it made is shown in place of the form.
        await load(id, { inPlace: true });
        await handOff(landing);
      }
    } catch (err) {
      const code = err instanceof AccountError ? err.code : '';
      const field = err instanceof AccountError ? err.field : '';
      if (field === 'body') {
        fieldError = limits ? reviewFieldMessage(code, limits) : msg('reviews.errorGeneric');
      } else if (RETRY_CODES.has(code)) {
        // The refusal says the eligibility shown was stale: it is read again, and the draft stays
        // open on screen even when posting has closed meanwhile.
        if (id === canonicalGameId) {
          editing = true;
          void load(id, { keepDraft: true });
        }
        toast(reviewToastMessage(code, msg('reviews.errorGeneric')), 'danger');
      } else {
        toast(reviewToastMessage(code, msg('reviews.errorGeneric')), 'danger');
      }
    } finally {
      saving = false;
    }
  }

  // The dialog stays busy until what replaces the review is shown, so on closing it finds that, not
  // the Delete button that went with the review.
  async function confirmDelete() {
    const id = canonicalGameId;
    await removeReview(id);
    notifyReviewsChanged();
    if (id === canonicalGameId) await load(id, { inPlace: true });
  }

  function deleteErrorText(err: unknown): string {
    return reviewToastMessage(err instanceof AccountError ? err.code : '', msg('reviews.composerDeleteError'));
  }
</script>

<div bind:this={content}>
  {#if !authed}
    <p class="prompt">{msg('reviews.composerSignInPrompt')}</p>
  {:else if phase === 'error' || retrying}
    <Notice tone="danger" bind:retrying retry={{ label: msg('common.retry'), run: retry, within: () => content }}>
      {msg('reviews.loadError')}
    </Notice>
  {:else if phase === 'loading'}
    <Spinner size="sm" label={msg('reviews.loading')} />
  {:else if mine}
    {#if formVisible}
      <div class="form">
        <div
          class="toggles"
          role="radiogroup"
          aria-label={msg('reviews.composerVerdictLabel')}
          aria-describedby={recommended === null && !fieldError ? `${uid}-choose` : undefined}
          bind:this={verdictGroup}
        >
          {#each VERDICTS as verdict, index (verdict.value)}
            <button
              type="button"
              class="toggle"
              class:positive={verdict.value}
              class:negative={!verdict.value}
              class:active={recommended === verdict.value}
              role="radio"
              aria-checked={recommended === verdict.value}
              tabindex={recommended === verdict.value || (recommended === null && index === 0) ? 0 : -1}
              onclick={() => (recommended = verdict.value)}
              onkeydown={moveVerdict}
            >
              <span aria-hidden="true">{verdict.mark}</span>
              {msg(verdict.label)}
            </button>
          {/each}
        </div>

        <label class="sr-only" for="{uid}-body">{msg('reviews.composerBodyLabel')}</label>
        <textarea
          id="{uid}-body"
          class="input area"
          rows="5"
          placeholder={msg('reviews.composerPlaceholder')}
          aria-invalid={fieldError || tooLong ? 'true' : undefined}
          aria-describedby="{uid}-hint{limits ? ` ${uid}-counter` : ''}"
          bind:value={body}
          oninput={() => (fieldError = '')}
        ></textarea>

        <div class="form-foot">
          {#if fieldError}
            <span class="hint danger" id="{uid}-hint" role="alert">{fieldError}</span>
          {:else}
            <span class="hint" id="{uid}-hint">
              {limits ? msg('reviews.composerHint', { min: limits.minBodyRunes, max: limits.maxBodyRunes }) : ''}
            </span>
          {/if}
          {#if limits}
            <span class="counter" class:danger={tooLong} id="{uid}-counter">
              {msg('reviews.composerCounter', { count: runeCount, max: limits.maxBodyRunes })}
            </span>
          {/if}
        </div>

        <div class="actions">
          {#if isEdit}
            <Button variant="ghost" disabled={saving} reason={saving ? msg('modals.actionRunning') : ''} onclick={cancelEdit}>{msg('reviews.composerCancel')}</Button>
          {/if}
          <Button variant="primary" disabled={disabledPublish} reason={publishReason} busy={saving} onclick={submit}>
            {#if isEdit}
              {saving ? msg('reviews.composerSaving') : msg('reviews.composerSave')}
            {:else}
              {saving ? msg('reviews.composerPublishing') : msg('reviews.composerPublish')}
            {/if}
          </Button>
        </div>
        {#if recommended === null && !fieldError}
          <p class="choose-hint" id="{uid}-choose">{msg('reviews.composerChooseFirst')}</p>
        {/if}
        {#if !mine.eligibility.canPost}
          <p class="eligibility-note">{describeEligibility(mine.eligibility)}</p>
        {/if}
      </div>
    {:else if mine.review}
      <div class="mine">
        <div class="mine-head">
          <span class="recommend" class:positive={mine.review.recommended} class:negative={!mine.review.recommended}>
            {mine.review.recommended ? msg('reviews.recommends') : msg('reviews.notRecommends')}
          </span>
          <h4 class="mine-title" tabindex="-1" bind:this={mineTitle}>{msg('reviews.composerMineTitle')}</h4>
        </div>
        <p class="mine-body">{mine.review.body}</p>
        {#if mine.review.hidden}
          <div class="hidden-note"><Notice tone="warning" compact announce={false}>{msg('reviews.composerHiddenNote')}</Notice></div>
        {/if}
        <div class="mine-actions">
          {#if mine.eligibility.canPost}
            <Button size="sm" onclick={startEdit}>{msg('reviews.composerEdit')}</Button>
          {/if}
          <Button size="sm" variant="danger" onclick={() => (confirmDeleteOpen = true)}>
            {msg('reviews.composerDelete')}
          </Button>
        </div>
        {#if !mine.eligibility.canPost}
          <p class="eligibility-note">{describeEligibility(mine.eligibility)}</p>
        {/if}
      </div>
    {:else}
      <p class="eligibility-note">{describeEligibility(mine.eligibility)}</p>
    {/if}
  {/if}
</div>

{#if confirmDeleteOpen}
  <ConfirmModal
    prompt={{
      title: msg('reviews.composerDeleteConfirmTitle'),
      text: msg('reviews.composerDeleteConfirmText'),
      confirm: msg('reviews.composerDeleteConfirmButton'),
    }}
    onconfirm={confirmDelete}
    onclose={() => (confirmDeleteOpen = false)}
    errorText={deleteErrorText}
    returnFocus={landing}
  />
{/if}

<style>
  .prompt {
    font-size: var(--font-sm);
    color: var(--text-3);
  }

  .form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .toggles {
    display: flex;
    gap: var(--space-2);
  }

  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.6rem;
    height: var(--control-md);
    padding: 0 1.4rem;
    border-radius: var(--radius-md);
    border: 1px solid var(--border-strong);
    font-size: var(--font-sm);
    color: var(--text-2);
    transition: background var(--dur) var(--ease), border-color var(--dur) var(--ease), color var(--dur) var(--ease);
  }

  .toggle:hover {
    background: var(--hover-strong);
  }

  .toggle.positive.active {
    background: color-mix(in srgb, var(--accent-bright) 8%, var(--surface-2));
    border-color: var(--accent-bright);
    color: var(--accent-text);
  }

  .toggle.negative.active {
    background: color-mix(in srgb, var(--danger) 8%, var(--surface-2));
    border-color: var(--danger);
    color: var(--danger);
  }

  .area {
    height: auto;
    padding: 1.2rem 1.4rem;
    font-size: var(--font-sm);
    line-height: 1.55;
    resize: vertical;
  }

  .form-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .hint {
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .hint.danger {
    padding: 0 var(--space-1);
    border-radius: var(--radius-xs);
    background: var(--surface-2);
    color: var(--danger);
  }

  .counter.danger {
    background: var(--surface-2);
    color: var(--danger);
  }

  .counter {
    flex-shrink: 0;
    padding: 0 var(--space-1);
    border-radius: var(--radius-xs);
    font-size: var(--font-xs);
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .choose-hint {
    font-size: var(--font-xs);
    color: var(--text-3);
    text-align: right;
  }

  .mine {
    padding: var(--space-4);
    border-radius: var(--radius-md);
    background: var(--surface-3);
  }

  .mine-head {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .mine-title {
    font-size: var(--font-sm);
    font-weight: 600;
  }

  .recommend {
    font-size: var(--font-xs);
    font-weight: 500;
  }

  .recommend.positive {
    color: var(--accent-text);
  }

  .recommend.negative {
    color: var(--danger);
  }

  .mine-body {
    margin-top: var(--space-2);
    font-size: var(--font-sm);
    line-height: 1.6;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .hidden-note {
    margin-top: var(--space-2);
  }

  .mine-actions {
    display: flex;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }

  .eligibility-note {
    margin-top: var(--space-2);
    font-size: var(--font-sm);
    color: var(--text-3);
    line-height: 1.55;
  }
</style>
