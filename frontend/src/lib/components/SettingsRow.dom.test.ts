import { describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { renderDom } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import SettingsRowHarness from '../testing/SettingsRowHarness.svelte';
import SettingsRow from './SettingsRow.svelte';

// Inside an inert region (the `inert` property; see the test that uses it).
function inert(element: Element): boolean {
  for (let at: Element | null = element; at; at = at.parentElement) if ((at as HTMLElement & { inert?: boolean }).inert === true) return true;
  return false;
}

describe('SettingsRow', () => {
  it('names each base control with its label and describes it with its hint', () => {
    const { getByRole } = renderDom(SettingsRowHarness);
    expect(getByRole('switch', { name: 'Запускать с системой', description: 'Лаунчер откроется при входе' })).toBeTruthy();
    expect(getByRole('combobox', { name: 'Язык', description: 'Язык интерфейса' })).toBeTruthy();
    expect(getByRole('slider', { name: 'Масштаб', description: 'Размер всего интерфейса' })).toBeTruthy();
  });

  it('names a single field through labelFor', () => {
    const { getByRole, getByText } = renderDom(SettingsRowHarness);
    expect(getByRole('textbox', { name: 'Потоки загрузки', description: 'Сколько частей качать сразу' })).toBeTruthy();
    expect(getByText('Потоки загрузки').tagName).toBe('LABEL');
  });

  it('reads the warning note with the hint and sets it apart', () => {
    const { getByRole, getByText } = renderDom(SettingsRowHarness);
    expect(getByRole('switch', { name: 'Анимации' }).getAttribute('aria-describedby')).toBeTruthy();
    expect(getByRole('switch', { name: 'Анимации', description: /Плавные переходы.*Система просит меньше движения/ })).toBeTruthy();
    expect(getByText('Система просит меньше движения').classList.contains('note')).toBe(true);
  });

  it('says why a row is disabled through the hint, and hands the state to its control', () => {
    const { getByRole } = renderDom(SettingsRowHarness, { reason: 'Недоступно в портативной версии' });
    const overlay = getByRole('switch', { name: 'Оверлей', description: /Недоступно в портативной версии/ });
    expect(overlay).toHaveProperty('disabled', true);
    expect(overlay.closest('.settings-row')?.getAttribute('data-disabled')).toBe('true');
  });

  // A control that says a reason itself is held the kit's way: reachable, aria-disabled, and its reason
  // heard once, after the hint and the note the row hands it without the reason.
  it('hands its reason to a control that says it: in the Tab order, held, the reason heard once', async () => {
    const why = 'Нужен вход в аккаунт';
    const onpress = vi.fn();
    const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why, onpress });
    const held = [getByRole('switch', { name: 'Синхронизация' }), getByRole('button', { name: 'Синхронизировать' })];
    for (const control of held) {
      expect(tabbable(control)).toBe(true);
      expect(control.getAttribute('aria-disabled')).toBe('true');
      expect(description(control)).toBe(`Прогресс в облаке Последняя попытка не удалась ${why}`);
      await user.click(control);
      control.focus();
      await user.keyboard('{Enter}');
      await user.keyboard(' ');
    }
    expect(onpress).not.toHaveBeenCalled();
    expect(held[0].closest('.settings-row')?.querySelector('.hint')?.textContent).toBe(`${why} Прогресс в облаке Последняя попытка не удалась`);
  });

  it('keeps the visual hint on focus without repeating the accessible reason', async () => {
    const why = 'Нужен вход в аккаунт';
    const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why });
    const button = getByRole('button', { name: 'Синхронизировать' });
    const toggle = getByRole('switch', { name: 'Синхронизация' });
    toggle.focus();
    for (const control of [button, toggle]) {
      await user.tab({ shift: control === toggle });
      expect(document.activeElement).toBe(control);
      expect(control.closest('.settings-row')?.querySelector('.hint')?.textContent).toContain(why);
      expect(document.querySelector('[data-part="tooltip"]')?.textContent?.trim()).toBe(why);
      expect(description(control).split(why)).toHaveLength(2);
      await user.keyboard('{Escape}');
      expect(document.querySelector('[data-part="tooltip"]')).toBeNull();
      expect(description(control).split(why)).toHaveLength(2);
    }
  });

  // The slider, the number field, the speed limit and the schedule say the reason the way Button does.
  describe('a held row of a control that holds a value', () => {
    const why = 'Задано игровым режимом';
    const heldOnce = (control: HTMLElement, hint: string) => ({
      tabbable: tabbable(control),
      ariaDisabled: control.getAttribute('aria-disabled'),
      said: description(control),
      expected: { tabbable: true, ariaDisabled: 'true', said: `${hint} ${why}` },
    });
    const each = (rows: ReturnType<typeof heldOnce>[]) => rows.map(({ expected: _expected, ...seen }) => seen);
    const wanted = (rows: ReturnType<typeof heldOnce>[]) => rows.map(({ expected }) => expected);

    it('the slider is reachable, held, says the reason once and moves on no key', async () => {
      const onpress = vi.fn();
      const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why, onpress });
      const slider = getByRole('slider', { name: 'Предел скорости' });
      const seen = [heldOnce(slider, 'Входящий трафик')];
      expect(each(seen)).toEqual(wanted(seen));
      slider.focus();
      await user.keyboard('{ArrowRight}{End}{Home}{PageUp}');
      expect(onpress).not.toHaveBeenCalled();
      expect(slider.getAttribute('aria-valuenow')).toBe('2');
    });

    it('the number field is reachable, held, says the reason once and takes no number', async () => {
      const onpress = vi.fn();
      const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why, onpress });
      const field = getByRole('textbox', { name: 'Кадров в секунду' }) as HTMLInputElement;
      const seen = [heldOnce(field, 'Предел частоты кадров')];
      expect(each(seen)).toEqual(wanted(seen));
      await user.type(field, '99{Enter}');
      field.blur();
      expect(onpress).not.toHaveBeenCalled();
      expect(field.value).toBe('60');
    });

    it('the speed limit, its list and its number, are reachable, held, say the reason once and change nothing', async () => {
      const onpress = vi.fn();
      const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why, onpress });
      const list = getByRole('combobox', { name: 'Отдача' });
      const field = getByRole('textbox', { name: msg('ui.speedMbps') }) as HTMLInputElement;
      const seen = [heldOnce(list, 'Исходящий трафик'), heldOnce(field, 'Исходящий трафик')];
      expect(each(seen)).toEqual(wanted(seen));
      list.focus();
      await user.keyboard('{ArrowDown}{Enter}');
      await user.type(field, '7{Enter}');
      field.blur();
      expect(onpress).not.toHaveBeenCalled();
      expect(field.value).toBe('3');
    });

    it('the schedule is described by the hint as a group, and each of its controls is reachable, held and says the reason once', async () => {
      const onpress = vi.fn();
      const { getByRole, user } = renderDom(SettingsRowHarness, { reason: why, onpress });
      const schedule = getByRole('group', { name: 'Расписание' });
      expect(description(schedule)).toBe('Вне окон загрузки стоят');
      const controls = [...schedule.querySelectorAll<HTMLElement>('button, input')];
      expect(controls.length).toBeGreaterThan(8);
      const seen = controls.map((control) => ({ ...heldOnce(control, ''), expected: { tabbable: true, ariaDisabled: 'true', said: why } }));
      expect(each(seen)).toEqual(wanted(seen));
      for (const control of controls.filter((element) => element.tagName === 'BUTTON')) await user.click(control);
      expect(onpress).not.toHaveBeenCalled();
    });
  });

  it('hands no reason while the row is not held: the same controls act and say the hint and the note', async () => {
    const onpress = vi.fn();
    const { getByRole, user } = renderDom(SettingsRowHarness, { onpress });
    const button = getByRole('button', { name: 'Синхронизировать' });
    expect(button.hasAttribute('aria-disabled')).toBe(false);
    expect(description(button)).toBe('Прогресс в облаке Последняя попытка не удалась');
    await user.click(button);
    expect(onpress).toHaveBeenCalledOnce();
  });

  it('leaves an enabled row and its control enabled', () => {
    const { getByRole } = renderDom(SettingsRowHarness);
    const overlay = getByRole('switch', { name: 'Оверлей', description: 'Панель поверх игры' });
    expect(overlay).toHaveProperty('disabled', false);
    expect(overlay.closest('.settings-row')?.hasAttribute('data-disabled')).toBe(false);
    expect(inert(getByRole('switch', { name: 'Запись' }))).toBe(false);
    expect(inert(getByRole('button', { name: 'Запись' }))).toBe(false);
  });

  // The snippet's `disabled` is the contract (SettingsRow.callers.test.ts holds every caller to it): the
  // row makes nothing inert, which would take the switch's state, a select's value and a slider's
  // value out of the accessibility tree, and a "why" link out of reach below. jsdom knows no `inert`:
  // Svelte sets the property, which a browser honours; the property is what is read here.
  it("keeps a disabled control's state readable and a link below reachable", () => {
    const { getByRole } = renderDom(SettingsRowHarness, { reason: 'Недоступно в портативной версии' });
    const record = getByRole('switch', { name: 'Запись', checked: true });
    expect(record).toHaveProperty('disabled', true);
    expect(inert(record)).toBe(false);
    const why = getByRole('link', { name: 'Почему недоступно' });
    expect(inert(why)).toBe(false);
    expect(inert(getByRole('button', { name: 'Запись' }))).toBe(false);
    const hint = record.closest('.settings-row')?.querySelector('.hint') as HTMLElement;
    expect(hint.textContent).toContain('Недоступно в портативной версии');
  });

  it('draws `below` full width under the row, with the ids', () => {
    const { getByRole } = renderDom(SettingsRowHarness);
    const list = getByRole('list', { name: 'Папки библиотеки' });
    expect(list.closest('.below')).toBeTruthy();
    expect(list.closest('.settings-row')?.querySelector('.control')).toBeNull();
  });

  it('puts the control under the text with `stack`', () => {
    const { getByRole } = renderDom(SettingsRowHarness);
    expect(getByRole('slider', { name: 'Масштаб' }).closest('.settings-row')?.classList.contains('stack')).toBe(true);
    expect(getByRole('switch', { name: 'Запускать с системой' }).closest('.settings-row')?.classList.contains('stack')).toBe(false);
  });

  it('gives no hint id to a row without a hint', () => {
    const { container } = renderDom(SettingsRow, { label: 'Без подсказки' });
    expect(container.querySelector('.hint')).toBeNull();
  });

  // An id that points at nothing would describe the control by nothing, or by whatever later takes it.
  it('hands its control no description when it has no hint', () => {
    const { getByRole } = renderDom(SettingsRowHarness);
    expect(getByRole('switch', { name: 'Без подсказки' }).hasAttribute('aria-describedby')).toBe(false);
  });

  it('repeats no id over two hundred rows', () => {
    const { container } = renderDom(SettingsRowHarness, { many: 200 });
    const ids = [...container.querySelectorAll('[id]')].map((el) => el.id);
    expect(ids.length).toBeGreaterThan(400);
    expect(ids.filter((id, index) => ids.indexOf(id) !== index)).toEqual([]);
  });
});
