<script lang="ts">
  import { ChevronRight } from '@lucide/svelte';
  import Artwork from '../../lib/components/Artwork.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import { msg } from '../../lib/i18n';
  import HiddenBadge from './HiddenBadge.svelte';

  let {
    title,
    art,
    hidden = false,
    archived = false,
    onopen,
  }: {
    title: string;
    art: string;
    hidden?: boolean;
    // Gone from the library: the game has no page to open.
    archived?: boolean;
    onopen: () => void;
  } = $props();
</script>

{#snippet content()}
  <span class="cover">
    <Artwork src={art} alt="" label={title} ratio="16 / 9" radius="var(--radius-md)" width={190} />
  </span>
  <span class="text">
    <span class="eyebrow">{msg('social.nowPlayingTitle')}</span>
    <span class="title">{title}</span>
    <StatusBadge kind="success" label={msg('social.playing')} plain />
    {#if archived}<span class="eyebrow">{msg('diskusage.leftLibrary')}</span>{/if}
  </span>
{/snippet}

<section class="playing" class:still={archived} aria-label={msg('social.nowPlayingTitle')}>
  {#if archived}
    <div class="open">{@render content()}</div>
  {:else}
    <button class="open" type="button" onclick={onopen}>
      {@render content()}
      <span class="go"><ChevronRight size="2rem" strokeWidth={1.8} /></span>
    </button>
  {/if}
  {#if hidden}
    <span class="flag"><HiddenBadge text={msg('social.hiddenGenericHint')} /></span>
  {/if}
</section>

<style>
  .playing {
    position: relative;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background:
      linear-gradient(100deg, var(--accent-subtle), transparent 55%),
      var(--surface-2);
    transition: border-color var(--dur) var(--ease);
  }

  .playing:not(.still):hover,
  .playing:focus-within {
    border-color: var(--border-strong);
  }

  .open {
    display: flex;
    align-items: center;
    gap: var(--space-5);
    width: 100%;
    padding: var(--space-4);
    border-radius: var(--radius-lg);
    color: inherit;
    text-align: left;
  }

  .cover {
    display: block;
    flex-shrink: 0;
    width: 19rem;
    border-radius: var(--radius-md);
    overflow: hidden;
  }

  .cover :global(img) {
    transition: transform var(--dur-slow) var(--ease);
  }

  button.open:hover .cover :global(img) {
    transform: scale(1.04);
  }

  .text {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-1);
    flex: 1;
    min-width: 0;
  }

  .eyebrow {
    font-size: var(--font-xs);
    font-weight: 500;
    color: var(--text-3);
  }

  .title {
    max-width: 100%;
    font-size: var(--font-xl);
    font-weight: 600;
    letter-spacing: var(--tracking-heading);
    line-height: 1.2;
    overflow-wrap: anywhere;
  }

  .go {
    display: inline-flex;
    flex-shrink: 0;
    color: var(--text-3);
    transition:
      transform var(--dur) var(--ease),
      color var(--dur) var(--ease);
  }

  .open:hover .go {
    transform: translateX(0.3rem);
    color: var(--text);
  }

  .flag {
    position: absolute;
    top: var(--space-4);
    right: var(--space-4);
  }
</style>
