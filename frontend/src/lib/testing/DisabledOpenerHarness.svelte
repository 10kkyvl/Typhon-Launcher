<script lang="ts">
  import { tick } from 'svelte';
  import Button from '../components/Button.svelte';
  import Modal from '../components/Modal.svelte';

  // "Remove" opens a confirmation whose action turns "Remove" off before the dialog closes: plainly
  // disabled, or held with a reason when one is given. "Change" is the dialog's fallback. For
  // layers/disabledOpener.dom.test.ts.
  let { reason }: { reason?: string } = $props();

  let open = $state(false);
  let removed = $state(false);
  let buttons = $state<HTMLElement>();

  async function confirm() {
    removed = true;
    await tick();
    open = false;
  }
</script>

<main bind:this={buttons}>
  <Button data-change>Change</Button>
  <Button variant="danger" disabled={removed} reason={reason === undefined ? undefined : removed ? reason : ''} onclick={() => (open = true)}>Remove</Button>
</main>

<Modal bind:open title="Remove it?" returnFocus={() => buttons?.querySelector<HTMLElement>('[data-change]')}>
  <p>Gone for good.</p>
  {#snippet footer()}
    <Button onclick={confirm}>Confirm</Button>
  {/snippet}
</Modal>
