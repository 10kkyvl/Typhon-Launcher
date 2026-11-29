import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { ruleBody, styleOf } from '../testing/css';
import { user } from '../testing/dom';
import { description } from '../testing/hints';
import MenuHarness from '../testing/MenuHarness.svelte';
import SubmenuHarness from '../testing/SubmenuHarness.svelte';
import type { MenuItem } from './menu';
import source from './MenuList.svelte?raw';

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  document.body.replaceChildren();
});

describe('MenuList: one menu at a time', () => {
  it('a menu opened from an item of an open menu keeps that menu open', async () => {
    render(SubmenuHarness, { target: app });
    const keys = user();
    await keys.click(screen.getByRole('button', { name: 'Open' }));

    await keys.click(screen.getByRole('menuitem', { name: 'More' }));

    expect(screen.getByRole('menu', { name: 'Top' })).not.toBeNull();
    expect(screen.getByRole('menu', { name: 'Nested' })).not.toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Deep' }));
  });

  it('Escape then closes the nested menu first, and the menu it came from stays', async () => {
    render(SubmenuHarness, { target: app });
    const keys = user();
    await keys.click(screen.getByRole('button', { name: 'Open' }));
    await keys.click(screen.getByRole('menuitem', { name: 'More' }));

    await keys.keyboard('{Escape}');

    expect(screen.queryByRole('menu', { name: 'Nested' })).toBeNull();
    expect(screen.getByRole('menu', { name: 'Top' })).not.toBeNull();
  });
});

describe('MenuList: an item held with a reason', () => {
  const REASON = 'Stop the game before removing it';
  const ITEMS: MenuItem[] = [
    { id: 'open', label: 'Open folder' },
    { id: 'gone', label: 'Archived', disabled: true },
    { id: 'remove', label: 'Remove', danger: true, disabled: true, reason: REASON },
    { id: 'move', label: 'Move' },
  ];

  function setup(items: MenuItem[] = ITEMS) {
    const onselect = vi.fn();
    render(MenuHarness, { target: app, props: { items, onselect } });
    const keys = user();
    const trigger = () => screen.getByRole('button', { name: 'Sort' });
    const item = (name: string) => screen.getByRole('menuitem', { name });
    return { keys, onselect, trigger, item, menu: () => screen.queryByRole('menu') };
  }

  it('keeps its label as its name, says it is unavailable, and is described by the reason it shows', async () => {
    const { keys, trigger, item } = setup();
    await keys.click(trigger());
    const remove = item('Remove');

    expect(remove.getAttribute('aria-disabled')).toBe('true');
    expect(description(remove)).toBe(REASON);
    expect(remove.textContent).toContain(REASON);
  });

  it('the arrows stop on it, a plain disabled item is still passed by', async () => {
    const { keys, trigger, item } = setup();
    trigger().focus();
    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(item('Open folder'));

    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(item('Remove'));
    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(item('Move'));
    await keys.keyboard('{ArrowUp}{ArrowUp}');
    expect(document.activeElement).toBe(item('Open folder'));
  });

  it('is reached by its letter, by the pointer, and by an opening on the last item', async () => {
    const { keys, trigger, item } = setup([...ITEMS.slice(0, 2), ITEMS[3], ITEMS[2]]);
    trigger().focus();
    await keys.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(item('Remove'));
    await keys.keyboard('{Escape}');

    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(item('Open folder'));
    await keys.keyboard('r');
    expect(document.activeElement).toBe(item('Remove'));

    await keys.hover(item('Move'));
    await keys.hover(item('Remove'));
    expect(document.activeElement).toBe(item('Remove'));
  });

  it('Enter, Space and a press on it do nothing and leave the menu open, focus on it', async () => {
    const { keys, onselect, trigger, item, menu } = setup();
    trigger().focus();
    await keys.keyboard('{ArrowDown}{ArrowDown}');

    await keys.keyboard('{Enter}');
    await keys.keyboard(' ');
    await keys.click(item('Remove'));

    expect(onselect).not.toHaveBeenCalled();
    expect(menu()).not.toBeNull();
    expect(document.activeElement).toBe(item('Remove'));
  });

  it('when the focused item goes away, focus moves onto a held item now in its place', async () => {
    const onselect = vi.fn();
    const view = render(MenuHarness, { target: app, props: { items: ITEMS, onselect } });
    const keys = user();
    screen.getByRole('button', { name: 'Sort' }).focus();
    await keys.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Move' }));

    await view.rerender({ items: ITEMS.filter((entry) => entry.id !== 'move') });

    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Remove' }));
    expect(onselect).not.toHaveBeenCalled();
  });

  // jsdom lays nothing out: the width rule is read from the style, the frame is the headless run's.
  it('the reason wraps inside the width the labels give the menu, and never widens it', () => {
    const reason = ruleBody(styleOf(source, 'MenuList.svelte'), '.reason');
    expect({ contain: reason.contain, wrap: reason['white-space'] }).toEqual({ contain: 'inline-size', wrap: 'normal' });
  });
});
