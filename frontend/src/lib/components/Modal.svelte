<script lang="ts">
  import type { Snippet } from 'svelte';
  import { X } from '@lucide/svelte';
  import IconButton from './IconButton.svelte';
  import { msg } from '../i18n';
  import { layer, pressClosedLayer } from '../layers';

  let {
    open = $bindable(false),
    title,
    width = '46rem',
    dismissible = true,
    busy = false,
    describedby,
    initialFocus,
    returnFocus,
    onclose,
    children,
    footer,
  }: {
    open?: boolean;
    /** The visible heading and the dialog's accessible name. */
    title: string;
    width?: string;
    /** Escape, the close button and a click on the scrim close the dialog. Off while a flow must not be interrupted. */
    dismissible?: boolean;
    /** A flow is running inside (aria-busy). */
    busy?: boolean;
    /** Id of a short text in the body that describes the dialog. */
    describedby?: string;
    /** An element or a selector inside the dialog to focus on open. Default: `[data-autofocus]`, else the first control. */
    initialFocus?: HTMLElement | string;
    /** Where focus goes on close when the element that opened the dialog is gone. */
    returnFocus?: () => HTMLElement | null | undefined;
    /** The user closed the dialog (Escape, the close button, the scrim); not called when code sets `open` to false. */
    onclose?: () => void;
    children?: Snippet;
    footer?: Snippet;
  } = $props();

  const uid = $props.id();
  const titleId = `${uid}-title`;

  function dismiss() {
    if (!dismissible) return;
    open = false;
    onclose?.();
  }

  // A drag that starts in the dialog and ends on the scrim (selecting text in a field) is not a click on the scrim.
  let pressedOnScrim = false;
</script>

{#if open}
  <div
    class="overlay"
    role="presentation"
    {@attach layer({ dismiss, dismissible: () => dismissible, initialFocus: () => initialFocus, returnFocus: () => returnFocus?.() })}
    onpointerdown={(event) => (pressedOnScrim = event.target === event.currentTarget && !pressClosedLayer(event))}
    onclick={(event) => {
      if (pressedOnScrim && event.target === event.currentTarget) dismiss();
      pressedOnScrim = false;
    }}
  >
    <div
      class="modal"
      style:width
      role="dialog"
      data-part="dialog"
      tabindex="-1"
      aria-modal="true"
      aria-labelledby={titleId}
      aria-describedby={describedby}
      aria-busy={busy || undefined}
    >
      <div class="head">
        <h3 id={titleId}>{title}</h3>
        <span class="close" data-skip-autofocus>
          <IconButton
            label={msg('common.close')}
            size="sm"
            disabled={!dismissible}
            reason={dismissible ? '' : msg('modals.actionRunning')}
            onclick={dismiss}
          >
            <X size="1.7rem" strokeWidth={1.8} />
          </IconButton>
        </span>
      </div>
      <div class="body" data-dialog-body>
        {@render children?.()}
      </div>
      {#if footer}
        <div class="foot">
          {@render footer()}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .overlay {
    /* How far above the window's bottom the panel must end: its usual distance, or more while the
       toast stack has no clear place and asks the dialog on top for room (the shell sets
       --toast-room on this element: AppShell.svelte, toastSpot.ts). The body scrolls and the footer
       stays above the stack. */
    --toast-room: 0px;
    --dialog-edge: 4rem;
    --dialog-clear: max(var(--dialog-edge), var(--toast-room));
    /* A dialog's own short-window step asks this box (the window less the title bar while no toast
       asks for room), in rem, so it follows the interface scale: AvatarCropModal.svelte. */
    container: dialog / size;
    position: fixed;
    inset: 0;
    z-index: var(--z-layer);
    padding-top: var(--titlebar-h);
    padding-bottom: calc(var(--dialog-clear) - var(--dialog-edge));
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--scrim);
    animation: scrim-in var(--dur-panel) var(--ease);
  }

  .modal {
    max-width: calc(100vw - 4.8rem);
    max-height: calc(100vh - var(--titlebar-h) - var(--dialog-edge) - var(--dialog-clear));
    display: flex;
    flex-direction: column;
    background: var(--surface-2);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-xl);
    box-shadow: var(--shadow-modal);
    animation: dialog-in var(--dur-panel) var(--ease);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 1.8rem 1.8rem 1.6rem 2.4rem;
    border-bottom: 1px solid var(--border);
  }

  h3 {
    font-size: var(--font-lg);
    font-weight: 600;
  }

  .close {
    display: contents;
  }

  .body {
    padding: 1.6rem 2.4rem 2.4rem;
    overflow-y: auto;
    overscroll-behavior: contain;
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0.8rem;
    padding: 1.4rem 2.4rem;
    border-top: 1px solid var(--border);
  }

  /* Keep the scrollable text reachable when a translated footer takes two lines. */
  @container dialog (max-height: 34rem) {
    .head,
    .body,
    .foot {
      padding-block: var(--space-2);
    }
  }
</style>
