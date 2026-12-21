<script lang="ts">
  import { untrack } from 'svelte';
  import { Power } from '@lucide/svelte';
  import Button from '../lib/components/Button.svelte';
  import { msg } from '../lib/i18n';
  import { actionErrorText } from '../lib/library/errors';
  import { getGames, getRunningGames, stopGame } from '../lib/services/library';
  import { hideOverlay } from '../lib/services/overlay';
  import { focusHandOff } from '../lib/utils/focusHandOff';
  import { runningRows, type RunningRow } from './data';

  let { active }: { active: boolean } = $props();

  let rows = $state<RunningRow[]>([]);
  let confirming = $state('');
  let closing = $state('');
  let failure = $state('');

  let visit = 0;
  let lastRead = 0;

  async function refresh(): Promise<void> {
    const read = ++lastRead;
    try {
      const [ids, games] = await Promise.all([getRunningGames(), getGames()]);
      if (read === lastRead) rows = runningRows(ids, games);
    } catch (err) {
      console.error('overlay running games', err);
      if (read === lastRead) rows = [];
    }
  }

  $effect(() => {
    visit += 1;
    if (!active) return;
    // Returning during a stop must leave its confirmation there for a refusal.
    confirming = untrack(() => closing);
    failure = '';
    void refresh();
  });

  // Opening a confirmation replaces its trigger. Closing it replaces Cancel.
  function confirmGame(event: MouseEvent, id: string) {
    if (closing) return;
    const row = event.currentTarget instanceof Element ? event.currentTarget.closest('section') : null;
    const hand = focusHandOff();
    failure = '';
    confirming = id;
    void hand(() => row?.querySelector<HTMLButtonElement>('[data-close-toggle]'));
  }

  async function close(id: string): Promise<void> {
    if (closing) return;
    const started = visit;
    closing = id;
    failure = '';
    try {
      await stopGame(id);
    } catch (err) {
      failure = actionErrorText(err, msg('overlay.closeGameFailed'));
      closing = '';
      return;
    }
    await refresh();
    closing = '';
    confirming = '';
    // An answer to a previous visit must not dismiss the one the player just opened.
    if (started !== visit) return;
    try {
      await hideOverlay();
    } catch (err) {
      // The game is closed and its row is gone, so there is nowhere to show
      // this; the overlay stays open for the player to dismiss.
      console.error('hide overlay after closing the game', err);
    }
  }
</script>

{#each rows as row (row.id)}
  <section class="game" aria-label={msg('overlay.gameLabel')}>
    <div class="line">
      <div class="info">
        <span>{msg('overlay.gameRunning')}</span>
        <strong title={row.title}>{row.title || msg('overlay.gameUntitled')}</strong>
      </div>
      {#if confirming !== row.id}
        <Button
          size="sm"
          data-close-toggle
          disabled={Boolean(closing)}
          reason={closing ? msg('modals.actionRunning') : ''}
          onclick={(event) => confirmGame(event, row.id)}
        >
          <Power size="1.4rem" strokeWidth={1.8} />
          {msg('overlay.closeGame')}
        </Button>
      {/if}
    </div>
    {#if confirming === row.id}
      <p class="note">{msg('overlay.closeGameNote')}</p>
      <div class="confirm">
        <Button
          size="sm"
          disabled={closing === row.id}
          reason={closing === row.id ? msg('modals.actionRunning') : ''}
          data-close-toggle
          onclick={(event) => confirmGame(event, '')}
        >{msg('common.cancel')}</Button>
        <Button size="sm" variant="danger" busy={closing === row.id} onclick={() => close(row.id)}>
          {closing === row.id ? msg('overlay.closingGame') : msg('overlay.closeGameConfirm')}
        </Button>
      </div>
    {/if}
    {#if failure && confirming === row.id}<p class="error" role="alert">{failure}</p>{/if}
  </section>
{/each}

<style>
  .game {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0 var(--space-4) var(--space-3);
    padding: var(--space-2) var(--space-3);
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
  }

  .line {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .info {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    gap: 0.1rem;
  }

  .info span {
    color: var(--text-3);
    font-size: var(--font-xs);
  }

  .info strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--font-sm);
    font-weight: 600;
  }

  .note {
    margin: 0;
    color: var(--text-2);
    font-size: var(--font-xs);
    line-height: 1.5;
  }

  .confirm {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .error {
    margin: 0;
    color: var(--danger);
    font-size: var(--font-xs);
  }
</style>
