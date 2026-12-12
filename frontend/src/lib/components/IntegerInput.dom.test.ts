import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus } from '../testing/hints';
import IntegerInput from './IntegerInput.svelte';

const REASON = 'Stop the download first';

function setup(props: { disabled?: boolean; reason?: string }) {
  const onchange = vi.fn<(value: number) => void>();
  const result = renderDom(IntegerInput, { label: 'Threads', value: 4, min: 1, max: 16, onchange, ...props });
  const field = screen.getByRole('textbox', { name: 'Threads' }) as HTMLInputElement;
  return { ...result, onchange, field };
}

describe('IntegerInput', () => {
  it('commits a typed number on Enter', async () => {
    const { user, onchange, field } = setup({});
    await user.click(field);
    await user.clear(field);
    await user.keyboard('8{Enter}');
    expect(onchange.mock.calls).toEqual([[8]]);
  });
});

describe('IntegerInput held with a reason', () => {
  it('stays in the Tab order, read-only, says why, and typing, Enter and leaving commit nothing', async () => {
    const { user, onchange, field } = setup({ disabled: true, reason: REASON });

    await user.tab();
    expect(document.activeElement).toBe(field);
    expect(field.disabled).toBe(false);
    expect(field.readOnly).toBe(true);
    expect(field.getAttribute('aria-disabled')).toBe('true');
    expect(description(field)).toBe(REASON);

    await user.keyboard('9{Enter}');
    await user.tab();

    expect(field.value).toBe('4');
    expect(onchange).not.toHaveBeenCalled();
  });

  it('a number typed before it was held is not committed when focus leaves', async () => {
    const { user, onchange, field, rerender } = setup({ disabled: false, reason: '' });
    await user.click(field);
    await user.clear(field);
    await user.keyboard('9');

    await rerender({ disabled: true, reason: REASON });
    await user.tab();

    expect(onchange).not.toHaveBeenCalled();
    expect(field.value).toBe('4');
  });

  it('shows the reason as its hint on keyboard focus', async () => {
    const { field } = setup({ disabled: true, reason: REASON });
    expect(await hintOnFocus(field)).toBe(REASON);
  });
});

describe('IntegerInput disabled without a reason', () => {
  it('is natively disabled as before: out of the Tab order, says nothing more', async () => {
    const { user, onchange, field } = setup({ disabled: true });
    expect(field.disabled).toBe(true);
    expect(field.hasAttribute('aria-disabled')).toBe(false);

    await user.tab();

    expect(document.activeElement).not.toBe(field);
    expect(onchange).not.toHaveBeenCalled();
  });
});
