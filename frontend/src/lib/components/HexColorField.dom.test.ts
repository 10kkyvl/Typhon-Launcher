import { screen } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

import { msg } from '../i18n';
import { toasts } from '../stores/toasts';
import { renderDom } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import HexColorField from './HexColorField.svelte';
import source from './HexColorField.svelte?raw';

afterEach(() => {
  toasts.set([]);
  document.body.replaceChildren();
});

const copyButton = (name: string) => screen.getByRole('button', { name: msg('settings.copyHexOf', { name }) });
const refusal = (control: HTMLElement) => ({
  ariaDisabled: control.getAttribute('aria-disabled'),
  disabled: control.matches(':disabled'),
  title: control.getAttribute('title'),
  reason: description(control),
});

describe('HexColorField', () => {
  it('is named by what colour it holds, with the visible "HEX" in the name', () => {
    renderDom(HexColorField, { label: 'Frame color', value: '#112233' });
    renderDom(HexColorField, { label: 'Name color', value: '#445566' });
    expect(screen.getByRole('textbox', { name: 'Frame color HEX' })).toBeTruthy();
    expect(screen.getByRole('textbox', { name: 'Name color HEX' })).toBeTruthy();
  });

  it('names each copy button for the colour it copies', () => {
    renderDom(HexColorField, { label: 'Frame color', value: '#112233' });
    renderDom(HexColorField, { label: 'Name color', value: '#445566' });
    expect(screen.getByRole('button', { name: msg('settings.copyHexOf', { name: 'Frame color' }) })).toBeTruthy();
    expect(screen.getByRole('button', { name: msg('settings.copyHexOf', { name: 'Name color' }) })).toBeTruthy();
  });

  it('takes an id and the id of a message that describes it, so a page can tie its error to it', () => {
    const note = document.createElement('p');
    note.id = 'frame-invalid';
    note.textContent = 'Enter a complete color';
    document.body.append(note);
    renderDom(HexColorField, { label: 'Frame color', value: '#12', id: 'frame-hex', describedby: 'frame-invalid' });
    const field = screen.getByRole('textbox', { name: 'Frame color HEX' });
    expect(field.id).toBe('frame-hex');
    expect(field.getAttribute('aria-describedby')).toBe('frame-invalid');
    note.remove();
  });

  it('says it is invalid for a bad colour, and for an empty one only when a colour is required', async () => {
    const { rerender } = renderDom(HexColorField, { label: 'Frame color', value: '', optional: true });
    const field = screen.getByRole('textbox', { name: 'Frame color HEX' });
    expect(field.hasAttribute('aria-invalid')).toBe(false);
    await rerender({ label: 'Frame color', value: '#12', optional: true });
    expect(field.getAttribute('aria-invalid')).toBe('true');
    await rerender({ label: 'Frame color', value: '', optional: false });
    expect(field.getAttribute('aria-invalid')).toBe('true');
    await rerender({ label: 'Frame color', value: '#ABCDEF', optional: false });
    expect(field.hasAttribute('aria-invalid')).toBe(false);
  });

  it('is the shared text field and keeps no focus look of its own', () => {
    renderDom(HexColorField, { label: 'Frame color', value: '#112233' });
    expect(screen.getByRole('textbox', { name: 'Frame color HEX' }).classList.contains('input')).toBe(true);
    const style = /<style>([\s\S]*)<\/style>/.exec(source)?.[1] ?? '';
    expect(style).not.toMatch(/:focus/);
  });

  it('with no colour to copy, keeps the copy button in the Tab order, refused, saying why; a press copies nothing', async () => {
    const { user } = renderDom(HexColorField, { label: 'Frame color', value: '#12' });
    const copy = copyButton('Frame color');

    expect(refusal(copy)).toEqual({ ariaDisabled: 'true', disabled: false, title: null, reason: msg('settings.copyHexNone') });
    copy.focus();
    await user.keyboard('{Enter}');
    await user.click(copy);
    expect(get(toasts)).toEqual([]);
  });

  it('focused while its colour turns invalid, the copy button keeps focus and says why', async () => {
    const { rerender } = renderDom(HexColorField, { label: 'Frame color', value: '#112233' });
    const copy = copyButton('Frame color');
    copy.focus();
    expect(refusal(copy)).toEqual({ ariaDisabled: null, disabled: false, title: null, reason: '' });

    await rerender({ label: 'Frame color', value: '#1122' });

    expect(document.activeElement).toBe(copy);
    expect(refusal(copy)).toEqual({ ariaDisabled: 'true', disabled: false, title: null, reason: msg('settings.copyHexNone') });
  });

  // A field held for a while (a save under way) stays where the player can reach it and says why: a
  // natively disabled one leaves the Tab order and drops the focus it holds.
  it('held with a reason: focusable, aria-disabled, described by it; it takes no typing and its copy button copies nothing', async () => {
    const onchange = vi.fn();
    const why = 'Saving';
    const { user } = renderDom(HexColorField, { label: 'Frame color', value: '#112233', disabled: true, reason: why, onchange });
    const field = screen.getByRole('textbox', { name: 'Frame color HEX' });
    const copy = copyButton('Frame color');

    for (const control of [field, copy]) {
      expect({ disabled: control.matches(':disabled'), tabbable: tabbable(control), ariaDisabled: control.getAttribute('aria-disabled'), reason: description(control) }).toEqual({
        disabled: false,
        tabbable: true,
        ariaDisabled: 'true',
        reason: why,
      });
    }
    await user.type(field, '445566');
    await user.paste('#778899');
    expect(onchange).not.toHaveBeenCalled();
    expect((field as HTMLInputElement).value).toBe('#112233');

    copy.focus();
    await user.keyboard('{Enter}');
    await user.click(copy);
    expect(get(toasts)).toEqual([]);
  });

  it('held, keeps the focus it held and takes typing again once the hold ends', async () => {
    const onchange = vi.fn();
    const { user, rerender } = renderDom(HexColorField, { label: 'Frame color', value: '#112233', disabled: false, reason: '', onchange });
    const field = screen.getByRole('textbox', { name: 'Frame color HEX' });
    field.focus();

    await rerender({ label: 'Frame color', value: '#112233', disabled: true, reason: 'Saving', onchange });
    expect(document.activeElement).toBe(field);
    expect(field.matches(':disabled')).toBe(false);

    await rerender({ label: 'Frame color', value: '#112233', disabled: false, reason: '', onchange });
    expect(field.hasAttribute('aria-disabled')).toBe(false);
    expect(description(field)).toBe('');
    await user.clear(field);
    await user.type(field, '445566');
    expect(onchange).toHaveBeenLastCalledWith('#445566');
  });

  it('a field disabled by its caller keeps its copy button disabled, with no reason of its own', () => {
    renderDom(HexColorField, { label: 'Frame color', value: '#112233', disabled: true });

    expect(copyButton('Frame color').matches(':disabled')).toBe(true);
  });
});
