<script lang="ts">
  import type { FeedEvent } from '../services/social';
  import { wideArt } from '../social/art';
  import { eventLabel, eventLine } from '../social/feed';
  import { openGameByIGDB } from '../social/openGame';
  import { feedPending } from '../stores/feed';
  import { navigate } from '../stores/router';
  import { relativeDate } from '../utils/format';
  import { ThumbsDown, ThumbsUp } from '@lucide/svelte';
  import { msg } from '../i18n';
  import Tooltip from './Tooltip.svelte';
  import Artwork from './Artwork.svelte';
  import Avatar from './Avatar.svelte';
  import { cardFrame } from '../profile/frameLook';
  import FeedNote from './FeedNote.svelte';
  import TextLink from './TextLink.svelte';
  import ReactionBar from './reactions/ReactionBar.svelte';

  let {
    event,
    compact = false,
    own = false,
    onreact,
    onnote,
  }: {
    event: FeedEvent;
    compact?: boolean;
    own?: boolean;
    onreact?: (emoji: string) => void;
    onnote?: (note: string) => void;
  } = $props();

  const name = $derived(event.user.displayName || event.user.username);
  const when = $derived(relativeDate(event.createdAt));
  const kind = $derived(eventLabel(event));
  const line = $derived(eventLine(event));

  function openUser() {
    navigate('user', { username: event.user.username });
  }

  function openGame() {
    void openGameByIGDB(event.game.igdbId, event.game.title);
  }
</script>

<div class="row" class:compact>
  <Tooltip text={name} describe={false}>
    <button class="who" type="button" aria-label={name} onclick={openUser}>
      <Avatar src={event.user.avatarUrl} {name} size="sm" {...cardFrame(event.user.card)} />
      {#if compact}
        <span class="name">{name}</span>
      {/if}
    </button>
  </Tooltip>

  <div class="body">
    {#if !compact}
      <div class="head">
        <span class="author"><TextLink truncate onclick={openUser}>{name}</TextLink></span>
        <span class="when">{when}</span>
      </div>
      <span class="kind">
        {kind}
        {#if event.kind === 'reviewed' && event.review}
          {@const verdict = msg(event.review.recommended ? 'social.feedReviewYes' : 'social.feedReviewNo')}
          <span class="verdict" role="img" aria-label={verdict}>
            {#if event.review.recommended}
              <ThumbsUp size="1.5rem" strokeWidth={1.8} />
            {:else}
              <ThumbsDown size="1.5rem" strokeWidth={1.8} />
            {/if}
          </span>
        {/if}
      </span>
      {#if event.kind === 'achievement'}
        <span class="icons">
          {#each event.achievements as item, index (item.key || `#${index}`)}
            {#if item.iconUrl}
              <img class="ach" src={item.iconUrl} alt={item.name} title={item.name} loading="lazy" />
            {/if}
          {/each}
        </span>
      {/if}
    {/if}

    <button class="game" type="button" onclick={openGame}>
      {#if compact}
        <span class="thumb" aria-hidden="true">
          <Artwork src={event.game.coverUrl} alt="" label={event.game.title} ratio="3 / 4" width={26} />
        </span>
        <span class="line">{line}</span>
      {:else}
        <span class="cover" aria-hidden="true">
          <Artwork src={wideArt(event.game)} alt="" label={event.game.title} ratio="16 / 9" radius="var(--radius-md)" width={400} />
          <span class="fade"></span>
        </span>
        <span class="caption">{event.game.title}</span>
      {/if}
    </button>

    {#if !compact}
      <FeedNote note={event.note} own={own && onnote != null} saving={$feedPending.has(event.id)} onsave={onnote} />
    {/if}

    {#if !compact && onreact}
      <ReactionBar {event} disabled={$feedPending.has(event.id)} ontoggle={onreact} />
    {/if}
  </div>

  {#if compact}
    <span class="when">{when}</span>
  {/if}
</div>

<style>
  .row {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
  }

  .row.compact {
    align-items: center;
    padding: 0.6rem 0.8rem;
    border-radius: var(--radius-md);
    transition: background var(--dur) var(--ease);
  }

  .row.compact:hover {
    background: var(--hover);
  }

  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
    border-radius: var(--radius-md);
  }

  .body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    flex: 1;
    min-width: 0;
  }

  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .name {
    font-size: var(--font-sm);
    font-weight: 600;
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    transition: color var(--dur) var(--ease);
  }

  .who:hover .name {
    color: var(--accent-text);
  }

  .author {
    min-width: 0;
    font-size: var(--font-sm);
    font-weight: 600;
  }

  .when {
    flex-shrink: 0;
    font-size: var(--font-xs);
    color: var(--text-3);
  }

  .kind {
    font-size: var(--font-sm);
    color: var(--text-2);
  }

  .verdict {
    display: inline-flex;
    vertical-align: middle;
    margin-left: var(--space-2);
  }

  .icons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .icons:empty {
    display: none;
  }

  .ach {
    width: 3.2rem;
    height: 3.2rem;
    border-radius: var(--radius-xs);
    object-fit: cover;
  }

  .game {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.8rem;
    width: 100%;
    padding: 0.6rem;
    margin: -0.6rem;
    border-radius: var(--radius-md);
    text-align: left;
    transition: background var(--dur) var(--ease);
  }

  .game:hover {
    background: var(--hover);
  }

  .compact .game {
    flex-direction: row;
    align-items: center;
    gap: var(--space-3);
    flex: 1;
    min-width: 0;
  }

  .cover {
    position: relative;
    display: block;
    width: 100%;
    max-width: 40rem;
    border-radius: var(--radius-md);
    overflow: hidden;
    background: var(--surface-3);
  }

  .fade {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, transparent 55%, rgba(5, 8, 12, 0.55));
    pointer-events: none;
  }

  .caption {
    font-size: var(--font-md);
    font-weight: 600;
    color: var(--text);
  }

  .thumb {
    display: block;
    width: 2.6rem;
    flex-shrink: 0;
    border-radius: var(--radius-xs);
    overflow: hidden;
  }

  .line {
    min-width: 0;
    font-size: var(--font-sm);
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
