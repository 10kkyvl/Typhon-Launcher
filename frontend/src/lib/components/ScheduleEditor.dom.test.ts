import { fireEvent } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus } from '../testing/hints';
import ScheduleEditor from './ScheduleEditor.svelte';

const NIGHTS = [{ days: [1, 2], from: '01:00', to: '07:00' }];

afterEach(() => {
  document.body.replaceChildren();
});

function words() {
  const label = document.createElement('span');
  label.id = 'schedule-label';
  label.textContent = 'Schedule';
  const hint = document.createElement('p');
  hint.id = 'schedule-hint';
  hint.textContent = 'Outside the windows, downloads stand still';
  document.body.append(label, hint);
}

const controls = (root: HTMLElement) => [...root.querySelectorAll<HTMLButtonElement | HTMLInputElement>('button, input')];

describe('ScheduleEditor', () => {
  it('does not remove the next window with a held Enter', async () => {
    const onchange = vi.fn();
    const { getAllByRole, user } = renderDom(ScheduleEditor, { windows: [...NIGHTS, { ...NIGHTS[0], days: [3] }], onchange });
    const first = getAllByRole('button', { name: msg('settings.downloadsScheduleRemove') })[0];
    first.focus();
    await user.keyboard('{Enter>4/}');
    expect(onchange).toHaveBeenCalledTimes(1);
    expect(getAllByRole('button', { name: msg('settings.downloadsScheduleRemove') })).toHaveLength(1);
  });

  it('adds a window and reports the whole schedule', async () => {
    const onchange = vi.fn();
    const { getByRole, user } = renderDom(ScheduleEditor, { windows: [], onchange });
    await user.click(getByRole('button', { name: msg('settings.downloadsScheduleAdd') }));
    expect(onchange).toHaveBeenCalledExactlyOnceWith([{ days: [0, 1, 2, 3, 4, 5, 6], from: '01:00', to: '07:00' }]);
  });

  it('without a name, a description or disabled, is a plain block with every control live', () => {
    const { container } = renderDom(ScheduleEditor, { windows: NIGHTS, onchange: vi.fn() });
    const root = container.querySelector('.schedule') as HTMLElement;
    expect(root.hasAttribute('role')).toBe(false);
    expect(root.hasAttribute('aria-labelledby')).toBe(false);
    expect(root.hasAttribute('aria-describedby')).toBe(false);
    expect(controls(root).length).toBeGreaterThan(0);
    expect(controls(root).filter((control) => control.disabled)).toEqual([]);
  });

  it('is a group named and described by the words its caller names', () => {
    words();
    const { getByRole } = renderDom(ScheduleEditor, { windows: NIGHTS, labelledby: 'schedule-label', describedby: 'schedule-hint', onchange: vi.fn() });
    const group = getByRole('group', { name: 'Schedule' });
    expect(description(group)).toBe('Outside the windows, downloads stand still');
  });

  it('turns every control off, the windows still shown, and reports nothing', async () => {
    words();
    const onchange = vi.fn();
    const { getByRole, user } = renderDom(ScheduleEditor, { windows: NIGHTS, labelledby: 'schedule-label', disabled: true, onchange });
    const group = getByRole('group', { name: 'Schedule' });
    expect(controls(group).filter((control) => !control.disabled)).toEqual([]);
    expect((group.querySelector('input[type="time"]') as HTMLInputElement).value).toBe('01:00');

    await user.click(getByRole('button', { name: msg('settings.downloadsScheduleAdd') }));
    expect(onchange).not.toHaveBeenCalled();
  });
});

describe('ScheduleEditor held with a reason', () => {
  const REASON = 'Pause the downloads first';

  it('keeps every control in the Tab order, each saying why, and neither a press, a key nor a time changes anything', async () => {
    words();
    const onchange = vi.fn();
    const { getByRole, user } = renderDom(ScheduleEditor, { windows: NIGHTS, labelledby: 'schedule-label', disabled: true, reason: REASON, onchange });
    const group = getByRole('group', { name: 'Schedule' });
    const all = controls(group);
    expect(all.length).toBe(7 + 2 + 1 + 1);
    for (const control of all) {
      expect(control.disabled).toBe(false);
      expect(control.getAttribute('aria-disabled')).toBe('true');
      expect(description(control)).toContain(REASON);
    }
    const times = all.filter((control): control is HTMLInputElement => control instanceof HTMLInputElement);
    expect(times.map((time) => time.readOnly)).toEqual([true, true]);

    for (let step = 0; step < all.length; step += 1) {
      await user.tab();
      expect(document.activeElement).toBe(all[step]);
    }

    const buttons = all.filter((control) => control instanceof HTMLButtonElement);
    for (const button of buttons) {
      await user.click(button);
      button.focus();
      await user.keyboard('{Enter}');
      await user.keyboard(' ');
    }
    times[0].value = '03:00';
    await fireEvent.change(times[0]);

    expect(onchange).not.toHaveBeenCalled();
    expect(group.querySelectorAll('.row').length).toBe(1);
  });

  it('shows the reason as the hint of a day, a time and the add button on keyboard focus', async () => {
    const { getByRole, getByLabelText } = renderDom(ScheduleEditor, { windows: NIGHTS, disabled: true, reason: REASON, onchange: vi.fn() });
    expect(await hintOnFocus(getByRole('button', { name: msg('settings.downloadsScheduleMon') }))).toBe(REASON);
    expect(await hintOnFocus(getByLabelText(msg('settings.downloadsScheduleFrom')))).toBe(REASON);
    expect(await hintOnFocus(getByRole('button', { name: msg('settings.downloadsScheduleAdd') }))).toBe(REASON);
  });

  it('with an empty reason while not disabled, every control is live and says nothing more', async () => {
    const onchange = vi.fn();
    const { container, getByRole, user } = renderDom(ScheduleEditor, { windows: NIGHTS, reason: '', onchange });
    const root = container.querySelector('.schedule') as HTMLElement;
    expect(controls(root).filter((control) => control.disabled || control.hasAttribute('aria-disabled'))).toEqual([]);
    await user.click(getByRole('button', { name: msg('settings.downloadsScheduleAdd') }));
    expect(onchange).toHaveBeenCalledOnce();
  });
});
