import { fireEvent } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus } from '../testing/hints';
import { applyStyles } from '../testing/styles';
import ColorPalette from './ColorPalette.svelte';
import source from './ColorPalette.svelte?raw';

const REASON = 'Wait until the profile is saved';

function setup(props: { disabled?: boolean; reason?: string }) {
  const onchange = vi.fn<(color: string) => void>();
  const result = renderDom(ColorPalette, { value: '#3366CC', onchange, ...props });
  const field = result.container.querySelector<HTMLElement>('.saturation') as HTMLElement;
  const hue = result.container.querySelector<HTMLInputElement>('input.hue') as HTMLInputElement;
  return { ...result, onchange, field, hue };
}

describe('ColorPalette held with a reason', () => {
  it('keeps both parts in the Tab order, says why on each, and neither keys, a press nor a hue change pick a colour', async () => {
    const { user, onchange, field, hue } = setup({ disabled: true, reason: REASON });
    const hueBefore = hue.value;

    await user.tab();
    expect(document.activeElement).toBe(field);
    expect(field.getAttribute('aria-disabled')).toBe('true');
    expect(description(field)).toBe(REASON);
    await user.keyboard('{ArrowRight}{ArrowUp}');
    await fireEvent.pointerDown(field, { pointerId: 1, button: 0, clientX: 10, clientY: 10 });

    await user.tab();
    expect(document.activeElement).toBe(hue);
    expect(hue.disabled).toBe(false);
    expect(hue.getAttribute('aria-disabled')).toBe('true');
    expect(description(hue)).toBe(REASON);
    const arrow = new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true });
    hue.dispatchEvent(arrow);
    expect(arrow.defaultPrevented).toBe(true);
    hue.value = '200';
    await fireEvent.input(hue);

    expect(onchange).not.toHaveBeenCalled();
    expect(hue.value).toBe(hueBefore);
  });

  it('shows the reason as the hint of each part on keyboard focus', async () => {
    const { field, hue } = setup({ disabled: true, reason: REASON });
    expect(await hintOnFocus(field)).toBe(REASON);
    expect(await hintOnFocus(hue)).toBe(REASON);
  });

  it('with an empty reason and not disabled, picks colours as usual and says nothing more', async () => {
    const { user, onchange, field, hue } = setup({ disabled: false, reason: '' });
    expect(field.getAttribute('aria-disabled')).not.toBe('true');
    expect(description(field)).toBe('');
    expect(description(hue)).toBe('');

    field.focus();
    await user.keyboard('{ArrowRight}');
    hue.value = '200';
    await fireEvent.input(hue);

    expect(onchange).toHaveBeenCalledTimes(2);
  });
});

describe('ColorPalette held: the look and the pointer', () => {
  // The look of a held control as Slider has it: dimmed once, the whole palette, and no cursor that
  // offers a pick.
  const look = (element: Element) => ({ opacity: getComputedStyle(element).opacity, cursor: getComputedStyle(element).cursor });

  it('held, dims once as a whole and offers no pick to the pointer', () => {
    const { container, field, hue } = setup({ disabled: true, reason: REASON });
    const palette = container.querySelector('.palette') as HTMLElement;
    applyStyles(palette, source);

    expect({ palette: look(palette).opacity, field: look(field), hue: look(hue) }).toEqual({
      palette: '0.5',
      field: { opacity: '1', cursor: 'default' },
      hue: { opacity: '1', cursor: 'default' },
    });
  });

  it('not held, keeps its full colour and its pick cursors', () => {
    const { container, field, hue } = setup({ disabled: false, reason: '' });
    const palette = container.querySelector('.palette') as HTMLElement;
    applyStyles(palette, source);

    expect({ palette: look(palette).opacity, field: look(field).cursor, hue: look(hue).cursor }).toEqual({ palette: '1', field: 'crosshair', hue: 'pointer' });
  });

  // A range input moves its thumb on its own: a held one does not take the press that starts a drag,
  // so its thumb never leaves the colour it holds; it keeps its focus by Tab and its hint.
  it('held, the hue takes no press that would drag its thumb, and a drag on either part picks nothing', async () => {
    const { onchange, field, hue } = setup({ disabled: true, reason: REASON });
    const pressed = (type: 'pointerdown' | 'mousedown') => {
      const event = type === 'pointerdown' ? new PointerEvent(type, { bubbles: true, cancelable: true, button: 0 }) : new MouseEvent(type, { bubbles: true, cancelable: true, button: 0 });
      hue.dispatchEvent(event);
      return event.defaultPrevented;
    };
    expect({ pointerdown: pressed('pointerdown'), mousedown: pressed('mousedown') }).toEqual({ pointerdown: true, mousedown: true });

    await fireEvent.pointerDown(field, { pointerId: 1, button: 0, clientX: 10, clientY: 10 });
    await fireEvent.pointerMove(field, { pointerId: 1, clientX: 40, clientY: 40 });
    await fireEvent.pointerUp(field, { pointerId: 1 });
    hue.value = '120';
    await fireEvent.input(hue);

    expect(onchange).not.toHaveBeenCalled();
  });

  it('not held, the hue takes its press as a range does', () => {
    const { hue } = setup({ disabled: false, reason: '' });
    const event = new MouseEvent('mousedown', { bubbles: true, cancelable: true, button: 0 });
    hue.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(false);
  });
});

describe('ColorPalette disabled without a reason', () => {
  it('is out of reach as before: the field leaves the Tab order and the hue is natively disabled', async () => {
    const { user, onchange, field, hue } = setup({ disabled: true });
    expect(field.tabIndex).toBe(-1);
    expect(hue.disabled).toBe(true);

    field.focus();
    await user.keyboard('{ArrowRight}');

    expect(onchange).not.toHaveBeenCalled();
  });
});
