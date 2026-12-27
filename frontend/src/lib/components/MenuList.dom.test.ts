import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { ruleBody, styleOf, topLevel } from '../testing/css';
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

describe('MenuList: one highlight, the keys’ or the pointer’s', () => {
  // jsdom keeps no hover state: the item under the resting pointer is marked, and the component's own
  // highlight rules are matched against the items with `:hover` read as that mark.
  const RESTS = 'data-pointer-rests';
  const css = styleOf(source, 'MenuList.svelte');
  const highlight = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)]
    .filter(([, , body]) => /background:\s*var\(--(hover-strong|danger-subtle)\)/.test(body))
    .flatMap(([, selectors]) => topLevel(selectors.trim()))
    .map((selector) => selector.replaceAll(':hover', `[${RESTS}]`));
  const lit = () => screen.getAllByRole('menuitem').filter((item) => highlight.some((selector) => item.matches(selector)));
  // Painted by the pointer's rule alone, whatever focus does.
  const hovered = () =>
    screen.getAllByRole('menuitem').filter((item) => highlight.some((selector) => selector.includes(RESTS) && item.matches(selector)));
  const ITEMS: MenuItem[] = ['One', 'Two', 'Three', 'Four'].map((label) => ({ id: label.toLowerCase(), label }));

  function rest(item: HTMLElement) {
    for (const other of screen.getAllByRole('menuitem')) other.removeAttribute(RESTS);
    item.setAttribute(RESTS, '');
  }

  it('reads the highlight from rules that paint hover and focus', () => {
    expect(highlight.some((selector) => selector.includes(RESTS))).toBe(true);
    expect(highlight.some((selector) => selector.includes(':focus'))).toBe(true);
  });

  // The condition on the menu adds no weight: `.item[aria-disabled='true']`, written later with the
  // weight `.item:hover` had, still clears a disabled item under the pointer.
  it('the pointer’s highlight weighs what `.item:hover` weighed', () => {
    const hover = highlight.filter((selector) => selector.includes(RESTS));
    expect(hover.length).toBeGreaterThan(0);
    for (const selector of hover) expect(selector).toMatch(/^:where\([^{]*\) \.item[^ ]*$/);
  });

  it('after the keys move under a resting pointer, only the focused item is highlighted; a pointer move gives it back', async () => {
    render(MenuHarness, { target: app, props: { items: ITEMS } });
    const keys = user();
    await keys.click(screen.getByRole('button', { name: 'Sort' }));
    const item = (name: string) => screen.getByRole('menuitem', { name });
    await keys.hover(item('Two'));
    rest(item('Two'));
    expect(lit()).toEqual([item('Two')]);

    await keys.keyboard('{ArrowDown}{ArrowDown}');

    expect(document.activeElement).toBe(item('Four'));
    expect(lit()).toEqual([item('Four')]);

    await keys.hover(item('Three'));
    rest(item('Three'));

    expect(document.activeElement).toBe(item('Three'));
    expect(lit()).toEqual([item('Three')]);
    expect(hovered()).toEqual([item('Three')]);
  });

  it('opened from the keys with the pointer resting over it, only the focused item is highlighted', async () => {
    render(MenuHarness, { target: app, props: { items: ITEMS } });
    const keys = user();
    screen.getByRole('button', { name: 'Sort' }).focus();
    await keys.keyboard('{ArrowDown}');
    const item = (name: string) => screen.getByRole('menuitem', { name });
    rest(item('Three'));

    expect(document.activeElement).toBe(item('One'));
    expect(lit()).toEqual([item('One')]);
  });
});

describe('MenuList: a menu the window cuts short', () => {
  // jsdom lays nothing out. The menu gets a 100px view, as `anchorTo` leaves a long menu in a short
  // window (it scrolls), and each item its 32px place between the menu's 4px paddings. A scroll
  // position is kept per element, so the test reads what the menu and the page were scrolled to.
  const VIEW = 100;
  const ITEM = 32;
  const PAD = 4;
  const tops = new WeakMap<Element, number>();
  const LAYOUT = ['scrollTop', 'clientHeight', 'scrollHeight', 'offsetParent', 'offsetHeight', 'offsetTop'];
  const menuOf = (element: HTMLElement) => element.parentElement?.closest('[role="menu"]') ?? null;
  const itemsOf = (menu: Element) => [...menu.querySelectorAll(':scope > [role^="menuitem"]')];
  const LONG: MenuItem[] = ['One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight'].map((label) => ({ id: label.toLowerCase(), label }));

  beforeEach(() => {
    const own = (name: string, get: (this: HTMLElement) => unknown, set?: (this: HTMLElement, value: number) => void) =>
      Object.defineProperty(HTMLElement.prototype, name, { configurable: true, get, set });
    own(
      'scrollTop',
      function () {
        return tops.get(this) ?? 0;
      },
      function (value) {
        tops.set(this, value);
      },
    );
    own('clientHeight', function () {
      return this.getAttribute('role') === 'menu' ? VIEW : 0;
    });
    own('scrollHeight', function () {
      return this.getAttribute('role') === 'menu' ? 2 * PAD + itemsOf(this).length * ITEM : 0;
    });
    own('offsetParent', function () {
      return menuOf(this);
    });
    own('offsetHeight', function () {
      return this.getAttribute('role')?.startsWith('menuitem') ? ITEM : 0;
    });
    own('offsetTop', function () {
      const menu = menuOf(this);
      return menu ? PAD + itemsOf(menu).indexOf(this) * ITEM : 0;
    });
  });

  afterEach(() => {
    for (const name of LAYOUT) Reflect.deleteProperty(HTMLElement.prototype, name);
  });

  function setup() {
    render(MenuHarness, { target: app, props: { items: LONG } });
    const trigger = screen.getByRole('button', { name: 'Sort' });
    return { keys: user(), trigger, menu: () => screen.getByRole('menu'), item: (name: string) => screen.getByRole('menuitem', { name }) };
  }

  it('the keys bring the item they reach into view, and scroll the menu alone', async () => {
    const { keys, trigger, menu, item } = setup();
    trigger.focus();
    await keys.keyboard('{ArrowDown}');
    expect(menu().scrollTop).toBe(0);

    await keys.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}');
    expect(document.activeElement).toBe(item('Four'));
    expect(menu().scrollTop).toBe(PAD + 4 * ITEM - VIEW);
    expect([document.documentElement, document.body, app].map((element) => element.scrollTop)).toEqual([0, 0, 0]);
  });

  it('the first and the last item bring the menu to its ends, its padding shown', async () => {
    const { keys, trigger, menu, item } = setup();
    trigger.focus();
    await keys.keyboard('{ArrowDown}');

    await keys.keyboard('{End}');
    expect(document.activeElement).toBe(item('Eight'));
    expect(menu().scrollTop).toBe(2 * PAD + 8 * ITEM - VIEW);

    await keys.keyboard('{Home}');
    expect(document.activeElement).toBe(item('One'));
    expect(menu().scrollTop).toBe(0);

    await keys.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(item('Eight'));
    expect(menu().scrollTop).toBe(2 * PAD + 8 * ITEM - VIEW);
    await keys.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(item('One'));
    expect(menu().scrollTop).toBe(0);
  });

  it('opened from the keys on its last item, it shows that item', async () => {
    const { keys, trigger, menu, item } = setup();
    trigger.focus();

    await keys.keyboard('{ArrowUp}');

    expect(document.activeElement).toBe(item('Eight'));
    expect(menu().scrollTop).toBe(2 * PAD + 8 * ITEM - VIEW);
  });

  it('opened from the keys on its last item, it shows that item in the height `place` leaves it', async () => {
    // The menu is as tall as its items until `place` caps it to the room under the trigger: 140px of
    // window leave 128 (4px offset, 8px edge), so the view is the cap and the last item needs a scroll.
    const full = 2 * PAD + LONG.length * ITEM;
    const height = Object.getOwnPropertyDescriptor(window, 'innerHeight');
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 140 });
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
      configurable: true,
      get(this: HTMLElement) {
        return this.getAttribute('role') === 'menu' ? parseFloat(this.style.maxHeight) || full : 0;
      },
    });
    const box = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      return this.getAttribute('role') === 'menu' ? new DOMRect(0, 0, 190, full) : new DOMRect();
    });
    try {
      const { keys, trigger, menu, item } = setup();
      trigger.focus();

      await keys.keyboard('{ArrowUp}');

      expect(document.activeElement).toBe(item('Eight'));
      expect(menu().style.maxHeight).toBe('128px');
      expect(menu().scrollTop).toBe(full - 128);
    } finally {
      box.mockRestore();
      if (height) Object.defineProperty(window, 'innerHeight', height);
      else Reflect.deleteProperty(window, 'innerHeight');
    }
  });

  it('an item that goes away under focus hands it on to the item in its place, brought into view', async () => {
    const view = render(MenuHarness, { target: app, props: { items: LONG } });
    const keys = user();
    const item = (name: string) => screen.getByRole('menuitem', { name });
    screen.getByRole('button', { name: 'Sort' }).focus();
    await keys.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}{ArrowDown}{ArrowDown}');
    expect(document.activeElement).toBe(item('Five'));
    const menu = screen.getByRole('menu');
    // The wheel takes the menu back to its top; focus stays on "Five", now out of view.
    menu.scrollTop = 0;

    await view.rerender({ items: LONG.filter((entry) => entry.id !== 'five') });

    expect(document.activeElement).toBe(item('Six'));
    expect(menu.scrollTop).toBe(PAD + 5 * ITEM - VIEW);
  });

  it('the item the keys scroll under a resting pointer does not take focus from them', async () => {
    const { keys, trigger, item } = setup();
    trigger.focus();
    await keys.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}{ArrowDown}');
    expect(document.activeElement).toBe(item('Four'));

    // A scroll moves the items, not the pointer: the item that arrives under it gets the boundary
    // events and no move.
    const under = item('Two');
    for (const type of ['pointerover', 'pointerenter', 'mouseover', 'mouseenter']) {
      const Kind = type.startsWith('pointer') ? (globalThis.PointerEvent ?? MouseEvent) : MouseEvent;
      under.dispatchEvent(new Kind(type, { bubbles: !type.endsWith('enter') }));
    }

    expect(document.activeElement).toBe(item('Four'));
  });

  it('an item the pointer reaches half shown at the edge does not scroll the menu under it', async () => {
    const { keys, trigger, menu, item } = setup();
    await keys.click(trigger);

    await keys.hover(item('Four'));

    expect(document.activeElement).toBe(item('Four'));
    expect(menu().scrollTop).toBe(0);
  });
});
