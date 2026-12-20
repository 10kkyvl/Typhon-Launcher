<script lang="ts">
  import { Copy, Maximize2, Minimize2, Minus, Square, X } from '@lucide/svelte';
  import { msg } from '../i18n';
  import { captionDoubleClick, runWindowAction, windowControls, windowFullscreen, windowGrow, windowMaximised } from '../stores/window';
</script>

<!-- The frameless window's caption: the band drags the window, double-click toggles maximise. It stays usable
     (data-layer-keep) while a dialog makes the rest of the app inert. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="titlebar" class:native={$windowControls === 'native'} style="--wails-draggable: drag" data-layer-keep ondblclick={(event) => captionDoubleClick(event.target)}>
  {#if $windowControls === 'native'}
    <div class="traffic-lights" aria-hidden="true"></div>
  {:else}
    <div class="window-controls" data-part="window-controls">
      <button type="button" class="wb no-drag" tabindex="-1" aria-label={msg('ui.minimize')} onclick={() => runWindowAction('minimise')}>
        <Minus aria-hidden="true" />
      </button>
      {#if $windowGrow === 'fullscreen'}
        <button
          type="button"
          class="wb no-drag"
          tabindex="-1"
          aria-label={msg($windowFullscreen ? 'ui.fullscreenExit' : 'ui.fullscreenEnter')}
          data-fullscreen={$windowFullscreen}
          onclick={() => runWindowAction('toggleFullscreen')}
        >
          {#if $windowFullscreen}<Minimize2 aria-hidden="true" />{:else}<Maximize2 aria-hidden="true" />{/if}
        </button>
      {:else}
        <button
          type="button"
          class="wb no-drag"
          tabindex="-1"
          aria-label={msg($windowMaximised ? 'ui.restore' : 'ui.maximize')}
          data-maximised={$windowMaximised}
          onclick={() => runWindowAction('toggleMaximise')}
        >
          {#if $windowMaximised}<Copy aria-hidden="true" />{:else}<Square aria-hidden="true" />{/if}
        </button>
      {/if}
      <button type="button" class="wb close no-drag" tabindex="-1" aria-label={msg('common.close')} onclick={() => runWindowAction('close')}>
        <X aria-hidden="true" />
      </button>
    </div>
  {/if}
</div>

<style>
  .titlebar {
    position: relative;
    /* Above dialog and consent scrims, so the window stays movable and closable behind them. */
    z-index: var(--z-titlebar);
    display: flex;
    justify-content: flex-end;
    flex-shrink: 0;
    height: var(--titlebar-h);
  }

  .titlebar.native {
    justify-content: flex-start;
  }

  .traffic-lights {
    flex: none;
    width: var(--traffic-lights-w);
  }

  .window-controls {
    display: flex;
    background: var(--scrim-copy);
    border-bottom-left-radius: var(--radius-md);
  }

  .no-drag {
    --wails-draggable: no-drag;
  }

  .wb {
    display: grid;
    place-items: center;
    width: var(--titlebar-btn-w);
    height: 100%;
    color: var(--text);
    transition:
      background var(--dur-fast) var(--ease),
      color var(--dur-fast) var(--ease);
  }

  .wb:first-child {
    border-bottom-left-radius: inherit;
  }

  .wb :global(svg) {
    width: var(--titlebar-btn-icon);
    height: var(--titlebar-btn-icon);
    stroke-width: 2;
  }

  .wb:hover {
    background: var(--titlebar-btn-hover);
  }

  .wb.close:hover {
    background: var(--titlebar-close-hover);
    color: var(--titlebar-close-text);
  }

  .wb:focus-visible {
    outline-offset: -2px;
  }
</style>
