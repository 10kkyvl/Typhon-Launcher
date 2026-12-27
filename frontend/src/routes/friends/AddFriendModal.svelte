<script lang="ts">
  import { onDestroy } from 'svelte';
  import { get } from 'svelte/store';
  import { ChevronRight } from '@lucide/svelte';
  import Avatar from '../../lib/components/Avatar.svelte';
  import { publicFrame } from '../../lib/profile/frameSources';
  import Button from '../../lib/components/Button.svelte';
  import Modal from '../../lib/components/Modal.svelte';
  import Notice from '../../lib/components/Notice.svelte';
  import SearchInput from '../../lib/components/SearchInput.svelte';
  import { AccountError } from '../../lib/services/account';
  import { accountErrorText, accountMessage } from '../../lib/services/accountMessages';
  import { profile, profileByCode, sendRequest, type PublicProfile } from '../../lib/services/social';
  import { commonLine, isFriendCode, relationHint } from '../../lib/social/view';
  import { navigate } from '../../lib/stores/router';
  import { toast } from '../../lib/stores/toasts';
  import { userSession } from '../../lib/stores/user';
  import { composing } from '../../lib/utils/shortcut';
  import { msg } from '../../lib/i18n';

  let { open = $bindable(false), onsent }: { open?: boolean; onsent?: () => void } = $props();

  let query = $state('');
  let found = $state<PublicProfile | null>(null);
  let error = $state('');
  // A failed send, in words that name the player it was sent to: the player may have looked someone
  // else up meanwhile. It stays until dismissed, a new send or the dialog closing; a lookup keeps it.
  let sendError = $state('');
  let searching = $state(false);
  let sending = $state(false);

  let timer: ReturnType<typeof setTimeout> | undefined;
  let attempt = 0;
  let lookingFor = '';

  const canSend = $derived(!!found && found.relation === 'none');
  const mutual = $derived(found ? commonLine(found.mutualCount, found.common?.count ?? 0) : '');
  const hint = $derived(found && !canSend ? relationHint(found.relation) : '');

  function reset() {
    query = '';
    found = null;
    error = '';
    sendError = '';
    searching = false;
    attempt += 1;
    clearTimeout(timer);
  }

  async function lookup(input: string) {
    const term = input.trim();
    attempt += 1;
    const current = attempt;
    if (!term || term === '@') {
      found = null;
      error = '';
      searching = false;
      return;
    }
    searching = true;
    lookingFor = term;
    try {
      const result = isFriendCode(term)
        ? await profileByCode(term)
        : await profile(term.replace(/^@/, ''));
      if (current !== attempt) return;
      found = result;
      error = '';
    } catch (err) {
      if (current !== attempt) return;
      found = null;
      error = accountErrorText(err, msg('social.friendsFindUserFailed'));
    } finally {
      if (current === attempt) searching = false;
    }
  }

  function schedule(value: string) {
    clearTimeout(timer);
    timer = setTimeout(() => lookup(value), 300);
  }

  function submit(event: KeyboardEvent) {
    if (event.key !== 'Enter' || composing(event)) return;
    // A press while the same lookup or the send runs: the answer on its way stands.
    if (sending || (searching && query.trim() === lookingFor)) return;
    clearTimeout(timer);
    lookup(query);
  }

  let destroyed = false;
  onDestroy(() => {
    destroyed = true;
    attempt += 1;
    clearTimeout(timer);
  });

  function openProfile() {
    if (!found) return;
    const username = found.username;
    open = false;
    reset();
    navigate('user', { username });
  }

  function sendFailed(player: PublicProfile, err: unknown): string {
    const what = msg('social.friendsSendRequestFailedTo', { name: player.displayName || player.username });
    const why = err instanceof AccountError ? accountMessage(err.code, '') : '';
    return why ? msg('social.friendsFailedWhy', { what, why }) : what;
  }

  async function send() {
    if (!found || !canSend || sending) return;
    sending = true;
    sendError = '';
    const started = get(userSession);
    const player = found;
    const username = player.username;
    try {
      const result = await sendRequest(username);
      if (started !== get(userSession)) return;
      toast(result.accepted ? msg('social.friendsNowFriends') : msg('social.relationOutgoing'), 'success');
      open = false;
      reset();
      onsent?.();
    } catch (err) {
      if (started !== get(userSession)) return;
      const text = sendFailed(player, err);
      // A dialog gone before the answer leaves the failure to a toast.
      if (destroyed || !open) toast(text, 'danger');
      else sendError = text;
    } finally {
      sending = false;
    }
  }
</script>

<Modal dismissible={!sending} bind:open title={msg('social.friendsAddFriend')} width="52rem" onclose={reset}>
  <div class="body">
    <SearchInput
      bind:value={query}
      label={msg('social.friendsSearchLabel')}
      placeholder={msg('social.friendsSearchPlaceholder')}
      loading={searching}
      oninput={schedule}
      onkeydown={submit}
    />

    {#if found}
      <button class="preview" type="button" onclick={openProfile}>
        <Avatar size="md" name={found.displayName || found.username} src={found.avatarUrl} {...publicFrame(found)} />
        <div class="info">
          <span class="name">{found.displayName || found.username}</span>
          <span class="handle">@{found.username}</span>
          {#if found.bio}
            <p class="bio">{found.bio}</p>
          {/if}
          {#if mutual}
            <span class="mutual">{mutual}</span>
          {/if}
        </div>
        <ChevronRight class="chevron" size="1.8rem" strokeWidth={1.8} />
      </button>
      {#if hint}
        <p class="hint">{hint}</p>
      {/if}
    {:else if error}
      <Notice tone="danger" compact>{error}</Notice>
    {:else if !query.trim()}
      <p class="hint">{msg('social.friendsSearchHint')}</p>
    {/if}
    {#if sendError}
      <Notice tone="danger" compact onclose={() => (sendError = '')}>{sendError}</Notice>
    {/if}
  </div>

  {#snippet footer()}
    <Button
      disabled={sending}
      reason={sending ? msg('modals.actionRunning') : ''}
      onclick={() => {
        open = false;
        reset();
      }}
    >
      {msg('common.cancel')}
    </Button>
    {#if found}
      <Button disabled={sending} reason={sending ? msg('modals.actionRunning') : ''} onclick={openProfile}>{msg('social.friendsOpenProfile')}</Button>
    {/if}
    {#if canSend}
      <Button variant="primary" busy={sending} onclick={send}>{msg('social.friendsSendRequest')}</Button>
    {/if}
  {/snippet}
</Modal>

<style>
  .body {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .preview {
    display: flex;
    align-items: flex-start;
    gap: var(--space-4);
    width: 100%;
    padding: var(--space-4);
    border: 0;
    border-radius: var(--radius-md);
    background: var(--surface-2);
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    transition: background var(--dur) var(--ease);
  }

  .preview:hover,
  .preview:focus-visible {
    background: var(--surface-3);
  }

  .preview :global(.chevron) {
    flex-shrink: 0;
    margin-left: auto;
    align-self: center;
    color: var(--text-3);
  }

  .info {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .name {
    font-size: var(--font-lg);
    font-weight: 600;
    line-height: 1.3;
  }

  .handle {
    font-size: var(--font-sm);
    color: var(--text-3);
  }

  .bio {
    margin-top: var(--space-1);
    font-size: var(--font-sm);
    line-height: 1.5;
    color: var(--text-2);
  }

  .mutual {
    margin-top: var(--space-1);
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .hint {
    font-size: var(--font-sm);
    line-height: 1.5;
    color: var(--text-3);
  }
</style>
