import { onDestroy } from 'svelte';

/**
 * One per dialog instance. Advance when it closes, reopens or changes
 * target, even for the same game. Capture before an async action: a late
 * reply still belongs to that action but cannot change the next dialog.
 * This counter must not make the effect that advances it reactive.
 */
export function createDialogLifetime() {
  let revision = 0;
  let alive = true;
  onDestroy(() => { alive = false; });

  return {
    get alive() { return alive; },
    get revision() { return revision; },
    advance() { revision += 1; },
    capture() {
      const at = revision;
      return () => alive && at === revision;
    },
  };
}
