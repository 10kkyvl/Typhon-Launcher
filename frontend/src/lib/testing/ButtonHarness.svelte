<script lang="ts">
  import Button from '../components/Button.svelte';

  // A submit button in a form, its disabled, busy and reason state set by the test, with handlers spread
  // onto it the way a menu trigger spreads its props. For Button.dom.test.ts.
  let {
    variant,
    disabled = false,
    reason,
    busy = false,
    block = false,
    popup = false,
    once = false,
    onclick,
    onsubmit,
    onkeydown,
    onpointerdown,
  }: {
    variant?: 'primary' | 'play' | 'secondary' | 'ghost' | 'danger';
    disabled?: boolean;
    reason?: string;
    busy?: boolean;
    block?: boolean;
    /** The button opens a menu, as a menu trigger's spread props say. */
    popup?: boolean;
    once?: boolean;
    onclick?: () => void;
    onsubmit?: () => void;
    onkeydown?: () => void;
    onpointerdown?: () => void;
  } = $props();
</script>

<form
  onsubmit={(event) => {
    event.preventDefault();
    onsubmit?.();
  }}
>
  <input aria-label="Name" />
  <Button type="submit" {variant} {disabled} {reason} {busy} {block} {once} aria-haspopup={popup ? 'menu' : undefined} {onclick} {onkeydown} {onpointerdown}>Save</Button>
</form>
