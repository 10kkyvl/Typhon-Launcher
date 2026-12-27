<script lang="ts">
  // Only locally stored, validated PNGs may replace the visible title.
  // Keep the text in the heading or button as its accessible name.
  let { title, src, page = false }: { title: string; src?: string; page?: boolean } = $props();

  const url = $derived(src && /^\/media\/games\/[A-Za-z0-9_-]{1,64}\/[a-f0-9]{16}\.png$/.test(src) ? src : '');
  let loaded = $state('');
  let failed = $state('');
  const shown = $derived(!!url && url === loaded && url !== failed);
</script>

{#if url}
  <span class="wordmark" class:page>
    {#if failed !== url}
      {#key url}
        <img
          src={url}
          alt=""
          draggable="false"
          decoding="async"
          class:shown
          onload={(event) => {
            if (event.currentTarget.getAttribute('src') === url) loaded = url;
          }}
          onerror={(event) => {
            if (event.currentTarget.getAttribute('src') === url) failed = url;
          }}
        />
      {/key}
    {/if}
    <span class="text" class:sr-only={shown}>{title}</span>
  </span>
{:else}
  {title}
{/if}

<style>
  .wordmark {
    --wordmark-h: clamp(9rem, 15vh, 13rem);
    --wordmark-w: clamp(20rem, 22vw, 24rem);
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-items: end;
    min-height: var(--wordmark-h);
    max-width: 100%;
  }

  .wordmark.page {
    --wordmark-h: clamp(7rem, 12vh, 10rem);
    --wordmark-w: clamp(18rem, 20vw, 22rem);
  }

  /* The image sets the reserved size. A long text fallback can use
     the full heading width without being squeezed to the logo width. */
  img,
  .text {
    grid-area: 1 / 1;
    min-width: 0;
  }

  img {
    width: var(--wordmark-w);
    max-width: 100%;
    height: var(--wordmark-h);
    object-fit: contain;
    object-position: left bottom;
    filter: drop-shadow(0 0 0.13rem color-mix(in srgb, var(--text) 85%, transparent)) drop-shadow(var(--art-text-shadow));
    opacity: 0;
  }

  img.shown {
    opacity: 1;
  }
</style>
