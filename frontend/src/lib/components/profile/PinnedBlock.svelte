<script lang="ts">
  import Artwork from '../Artwork.svelte';
  import { statusLabel } from '../../game/status';
  import { msg } from '../../i18n';
  import type { BlockGame } from '../../profile/layoutView';
  import { shortDate } from '../../profile/view';
  import { playtime } from '../../utils/format';

  let { game, caption, third }: { game: BlockGame; caption: string; third: boolean } = $props();

  const meta = $derived.by(() => {
    const parts: string[] = [];
    if (game.seconds && game.seconds > 0) parts.push(playtime(game.seconds));
    if (game.completedAt) parts.push(msg('social.completedOn', { date: shortDate(game.completedAt) }));
    else if (game.status) parts.push(statusLabel(game.status));
    return parts.join(' · ');
  });
</script>

<div class="pinned">
  <button class="hero" class:third type="button" onclick={game.open}>
    <Artwork width="auto" src={game.hero || game.cover} alt="" label={game.title} ratio="16 / 9" />
    <span class="info">
      <span class="eyebrow">{msg('profile.pinnedEyebrow')}</span>
      <span class="title">{game.title}</span>
      {#if meta}<span class="meta">{meta}</span>{/if}
    </span>
  </button>
  {#if caption}
    <p class="caption">{caption}</p>
  {/if}
</div>

<style>
  .pinned {
    container: pinned / inline-size;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--surface-2);
  }

  /* The button, not the block, clips the artwork to the block's corners: the shared focus ring drawn
     outside the button then lies beyond every layer of the artwork, and nothing cuts it off. */
  .hero {
    position: relative;
    display: block;
    overflow: hidden;
    width: 100%;
    border-radius: calc(var(--radius-lg) - 1px) calc(var(--radius-lg) - 1px) 0 0;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  .hero :global(img) {
    transition: transform var(--dur-slow) var(--ease);
  }

  .hero:hover :global(img),
  .hero:focus-visible :global(img) {
    transform: scale(1.03);
  }

  .hero:last-child {
    border-radius: calc(var(--radius-lg) - 1px);
  }

  /* The words stand over the game's picture, whatever the theme, in the fixed art colours on a plate of
     their own: it fades in above them and is the darkest art plate from their topmost line down, so
     they read over a white picture in a light preset too, however their title wraps and whatever the
     block's width. A shade over the whole picture cannot know where that line falls. */
  .info {
    --plate-fade: var(--space-12);
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    padding: var(--plate-fade) var(--space-5) var(--space-4);
    background: linear-gradient(transparent, var(--art-control-hover) var(--plate-fade));
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    color: var(--art-text);
    text-shadow: var(--art-text-shadow);
  }

  .eyebrow {
    font-size: var(--font-xs);
    font-weight: 500;
  }

  .title {
    font-size: var(--font-xl);
    font-weight: 600;
    letter-spacing: var(--tracking-heading);
    line-height: 1.2;
    overflow-wrap: anywhere;
  }

  .meta {
    font-size: var(--font-xs);
    font-variant-numeric: tabular-nums;
  }

  /* A third can be wide enough for two title lines but too short for the picture
     above them. Keep 16:9 as soon as it leaves room for both. */
  .hero.third {
    height: max(24rem, 56.25cqi);
  }

  .third .title {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }

  /* The smallest thirds need one line and a shorter fade. The whole title stays in the text. */
  @container pinned (width < 29rem) {
    .info {
      --plate-fade: var(--space-4);
    }

    .title {
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }
  }

  .caption {
    margin: 0;
    padding: var(--space-4) var(--space-5);
    font-size: var(--font-sm);
    line-height: 1.5;
    color: var(--text-2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
