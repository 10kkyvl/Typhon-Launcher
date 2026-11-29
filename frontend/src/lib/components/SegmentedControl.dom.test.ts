import { fireEvent } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus } from '../testing/hints';
import SegmentedHarness from '../testing/SegmentedHarness.svelte';
import SegmentedControl from './SegmentedControl.svelte';
import type { SegmentOption } from './segmented';

const VIEWS: SegmentOption[] = [
  { id: 'grid', label: 'Grid' },
  { id: 'list', label: 'List' },
  { id: 'table', label: 'Table', disabled: true },
  { id: 'cover', label: 'Covers' },
];

const FILTERS: SegmentOption[] = [
  { id: 'all', label: 'All friends', count: 12 },
  { id: 'away', label: 'Away', count: 3 },
  { id: 'requests', label: 'Requests', count: 0 },
];

const checked = (radio: HTMLElement) => radio.getAttribute('aria-checked');

describe('SegmentedControl', () => {
  it('is a named radio group of radios, one of them checked', () => {
    const { getByRole, getAllByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list' });
    const group = getByRole('radiogroup', { name: 'View' });
    expect(group).toBeTruthy();
    expect(getAllByRole('radio').map((radio) => [radio.textContent?.trim(), checked(radio)])).toEqual([
      ['Grid', 'false'],
      ['List', 'true'],
      ['Table', 'false'],
      ['Covers', 'false'],
    ]);
    expect(getByRole('radio', { name: 'Table' })).toHaveProperty('disabled', true);
  });

  it('takes its name from a visible label next to it', () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', labelled: true });
    expect(getByRole('radiogroup', { name: 'Shown as' })).toBeTruthy();
  });

  it('is one Tab stop: the chosen option, then the control after the group', async () => {
    const { getByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list' });
    getByRole('button', { name: 'Before' }).focus();

    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'List' }));
    await user.tab();
    expect(document.activeElement).toBe(getByRole('button', { name: 'After' }));
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(getByRole('radio', { name: 'List' }));
  });

  it('arrows move and choose, skipping a disabled option and wrapping at the ends; Home and End jump', async () => {
    const { getByRole, getByText, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list' });
    const radio = (name: string) => getByRole('radio', { name });
    radio('List').focus();

    await user.keyboard('{ArrowRight}');
    expect(document.activeElement).toBe(radio('Covers'));
    expect(checked(radio('Covers'))).toBe('true');
    expect(getByText('cover')).toBeTruthy();

    await user.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(radio('Grid'));
    await user.keyboard('{ArrowLeft}');
    expect(document.activeElement).toBe(radio('Covers'));
    await user.keyboard('{Home}');
    expect(checked(radio('Grid'))).toBe('true');
    await user.keyboard('{End}');
    expect(checked(radio('Covers'))).toBe('true');
    await user.keyboard('{ArrowUp}');
    expect(checked(radio('List'))).toBe('true');
    expect(document.activeElement).toBe(radio('List'));
  });

  it('a press chooses; a press on a disabled option does not', async () => {
    const { getByRole, getByText, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list' });

    await user.click(getByRole('radio', { name: 'Grid' }));
    expect(checked(getByRole('radio', { name: 'Grid' }))).toBe('true');
    expect(checked(getByRole('radio', { name: 'List' }))).toBe('false');

    await user.click(getByRole('radio', { name: 'Table' }));
    expect(getByText('grid')).toBeTruthy();
  });

  it('with nothing chosen yet the first enabled option is the Tab stop', async () => {
    const { getByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'gone' });
    getByRole('button', { name: 'Before' }).focus();
    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'Grid' }));
  });

  it('a disabled control takes no Tab stop and no choice', async () => {
    const { getByRole, getAllByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', disabled: true });
    expect(getAllByRole('radio').every((radio) => (radio as HTMLButtonElement).disabled)).toBe(true);
    getByRole('button', { name: 'Before' }).focus();
    await user.tab();
    expect(document.activeElement).toBe(getByRole('button', { name: 'After' }));
  });

  it('a disabled control with no reason ignores a press and says nothing more: no aria-disabled, no description', async () => {
    const { getByRole, getAllByRole, getByText, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', disabled: true });
    const group = getByRole('radiogroup', { name: 'View' });

    await user.click(getByRole('radio', { name: 'Grid' }));

    expect(getByText('list')).toBeTruthy();
    expect(group.hasAttribute('aria-disabled')).toBe(false);
    expect(group.hasAttribute('aria-describedby')).toBe(false);
    expect(getAllByRole('radio').filter((radio) => radio.hasAttribute('aria-disabled') || radio.hasAttribute('aria-describedby'))).toEqual([]);
  });

  it('writes through a function binding, once per choice', async () => {
    const through = vi.fn();
    const { getByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', through });

    await user.click(getByRole('radio', { name: 'Grid' }));
    getByRole('radio', { name: 'Grid' }).focus();
    await user.keyboard('{ArrowRight}');

    expect(through.mock.calls).toEqual([['grid'], ['list']]);
  });

  it('names a segment drawn as an icon and shows that name as a hint', async () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', icons: true });
    const grid = getByRole('radio', { name: 'Grid' });
    expect(grid.querySelector('[data-icon="grid"]')).not.toBeNull();
    expect(grid.hasAttribute('title')).toBe(false);
    expect(await hintOnFocus(getByRole('radio', { name: 'List' }))).toBe('List');
  });

  it('shows no hint on a segment whose label is its text', async () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list' });
    expect(await hintOnFocus(getByRole('radio', { name: 'List' }))).toBeNull();
  });

  it('shows a count next to an option and reads it in the name (the filter strips)', () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: FILTERS, start: 'all', variant: 'pill' });
    expect(getByRole('radio', { name: 'All friends 12' })).toBeTruthy();
    expect(getByRole('radio', { name: 'Requests 0' })).toBeTruthy();
    expect(checked(getByRole('radio', { name: 'Away 3' }))).toBe('false');
  });

  it('has no description of its own unless a caller names one', () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', labelled: true });
    expect(getByRole('radiogroup', { name: 'Shown as' }).hasAttribute('aria-describedby')).toBe(false);
  });

  it('is described by the text its caller names (a settings row hint)', () => {
    const hint = document.createElement('p');
    hint.id = 'view-hint';
    hint.textContent = 'How the list is drawn';
    document.body.append(hint);
    try {
      const { getByRole } = renderDom(SegmentedControl, { options: VIEWS, value: 'list', label: 'View', describedby: 'view-hint' });
      expect(description(getByRole('radiogroup', { name: 'View' }))).toBe('How the list is drawn');
    } finally {
      hint.remove();
    }
  });
});

describe('SegmentedControl held with a reason', () => {
  const REASON = 'Stop the game first';

  it('is one Tab stop on the checked radio, and says it is unavailable and why once, on the group', async () => {
    const { getByRole, getAllByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', disabled: true, reason: REASON });
    const group = getByRole('radiogroup', { name: 'View' });
    getByRole('button', { name: 'Before' }).focus();

    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'List' }));
    await user.tab();
    expect(document.activeElement).toBe(getByRole('button', { name: 'After' }));

    expect(group.getAttribute('aria-disabled')).toBe('true');
    expect(description(group)).toBe(REASON);
    expect(getAllByRole('radio').map((radio) => radio.getAttribute('aria-disabled'))).toEqual(['true', 'true', 'true', 'true']);
    expect(getAllByRole('radio').filter((radio) => radio.hasAttribute('aria-describedby'))).toEqual([]);
    expect((getByRole('radio', { name: 'List' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('the arrows, Home and End move nothing and choose nothing; a press, Space and Enter choose nothing', async () => {
    const through = vi.fn();
    const { getByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', disabled: true, reason: REASON, through });
    const list = getByRole('radio', { name: 'List' });
    list.focus();

    for (const key of ['{ArrowRight}', '{ArrowLeft}', '{ArrowDown}', '{ArrowUp}', '{Home}', '{End}', ' ', '{Enter}']) {
      await user.keyboard(key);
      expect(document.activeElement, key).toBe(list);
    }
    await user.click(getByRole('radio', { name: 'Grid' }));

    expect(through).not.toHaveBeenCalled();
    expect(list.getAttribute('aria-checked')).toBe('true');
    // The group's keys stay its own: the page under it does not scroll on an arrow.
    expect(await fireEvent.keyDown(list, { key: 'ArrowRight' })).toBe(false);
  });

  it('shows the reason as the hint of the radio that has focus', async () => {
    const { getByRole } = renderDom(SegmentedHarness, { options: VIEWS, start: 'list', disabled: true, reason: REASON });
    expect(await hintOnFocus(getByRole('radio', { name: 'List' }))).toBe(REASON);
  });

  it('with nothing chosen yet the first option that can be chosen is the Tab stop', async () => {
    const { getByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'gone', disabled: true, reason: REASON });
    getByRole('button', { name: 'Before' }).focus();
    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'Grid' }));
  });

  it('a checked option that is itself disabled is still the one Tab stop, and takes focus', async () => {
    const { getByRole, getAllByRole, user } = renderDom(SegmentedHarness, { options: VIEWS, start: 'table', disabled: true, reason: REASON });
    getByRole('button', { name: 'Before' }).focus();

    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'Table' }));
    await user.tab();
    expect(document.activeElement).toBe(getByRole('button', { name: 'After' }));
    expect(getAllByRole('radio').map((radio) => radio.tabIndex)).toEqual([-1, -1, 0, -1]);
  });

  it('with no option that can be chosen and none chosen, the first stays the one Tab stop', async () => {
    const shut = VIEWS.map((option) => ({ ...option, disabled: true }));
    const { getByRole, getAllByRole, user } = renderDom(SegmentedHarness, { options: shut, start: 'gone', disabled: true, reason: REASON });
    getByRole('button', { name: 'Before' }).focus();

    await user.tab();
    expect(document.activeElement).toBe(getByRole('radio', { name: 'Grid' }));
    await user.tab();
    expect(document.activeElement).toBe(getByRole('button', { name: 'After' }));
    expect(getAllByRole('radio').map((radio) => radio.tabIndex)).toEqual([0, -1, -1, -1]);
    expect(description(getByRole('radiogroup'))).toBe(REASON);
  });

  it('keeps its radios, and focus, as the reason comes and goes, and chooses again when it goes', async () => {
    const { getByRole, rerender, user } = renderDom(SegmentedControl, { options: VIEWS, value: 'list', label: 'View', disabled: true, reason: REASON });
    const list = getByRole('radio', { name: 'List' });
    list.focus();

    await rerender({ options: VIEWS, value: 'list', label: 'View', disabled: false, reason: '' });
    expect(getByRole('radio', { name: 'List' })).toBe(list);
    expect(document.activeElement).toBe(list);
    expect(getByRole('radiogroup', { name: 'View' }).hasAttribute('aria-describedby')).toBe(false);
    await user.keyboard('{ArrowRight}');
    expect(getByRole('radio', { name: 'Covers' }).getAttribute('aria-checked')).toBe('true');

    await rerender({ options: VIEWS, value: 'covers', label: 'View', disabled: true, reason: REASON });
    expect(document.activeElement).toBe(getByRole('radio', { name: 'Covers' }));
    expect(getByRole('radiogroup', { name: 'View' }).getAttribute('aria-disabled')).toBe('true');
  });
});
