import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { user } from '../testing/dom';
import DisabledOpenerHarness from '../testing/DisabledOpenerHarness.svelte';

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  app.remove();
});

async function confirmRemoval(props: { reason?: string }) {
  render(DisabledOpenerHarness, { target: app, props });
  const keys = user();
  const remove = screen.getByRole('button', { name: 'Remove' });
  await keys.click(remove);
  await keys.click(screen.getByRole('button', { name: 'Confirm' }));
  expect(screen.queryByRole('dialog')).toBeNull();
  return { remove, change: screen.getByRole('button', { name: 'Change' }) };
}

describe('a dialog whose opener cannot take focus when it closes', () => {
  it('a natively disabled opener is passed over: focus goes to the dialog fallback, not to <body>', async () => {
    const { remove, change } = await confirmRemoval({});

    expect(remove.hasAttribute('disabled')).toBe(true);
    expect(document.activeElement).toBe(change);
  });

  it('an opener held with a reason still takes focus back', async () => {
    const { remove } = await confirmRemoval({ reason: 'Nothing to remove' });

    expect(remove.hasAttribute('disabled')).toBe(false);
    expect(remove.getAttribute('aria-disabled')).toBe('true');
    expect(document.activeElement).toBe(remove);
  });
});
