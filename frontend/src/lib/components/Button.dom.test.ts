import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { user } from '../testing/dom';
import ButtonHarness from '../testing/ButtonHarness.svelte';
import buttonSource from './Button.svelte?raw';
import { ruleBody, styleOf } from '../testing/css';

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  document.body.replaceChildren();
});

function setup(props: Record<string, unknown>) {
  const handlers = { onclick: vi.fn(), onsubmit: vi.fn(), onkeydown: vi.fn(), onpointerdown: vi.fn() };
  const view = render(ButtonHarness, { target: app, props: { ...handlers, ...props } });
  const button = () => screen.getByRole('button', { name: 'Save' });
  return { ...handlers, button, keys: user(), rerender: view.rerender };
}

describe('Button disabled with a reason', () => {
  it('adds capture listeners only while an action with a reason is blocked', async () => {
    const add = vi.spyOn(HTMLButtonElement.prototype, 'addEventListener');
    try {
      const { button, rerender, onclick } = setup({ disabled: false, reason: '' });
      const save = button();
      const guards = () => add.mock.calls.filter(([type, , capture], i) =>
        type === 'pointerdown' && capture === true && add.mock.contexts[i] === save,
      ).length;
      expect(guards()).toBe(0);
      await rerender({ disabled: true, reason: 'In use' });
      expect(guards()).toBe(1);
      save.click();
      expect(onclick).not.toHaveBeenCalled();
      await rerender({ disabled: false, reason: '' });
      save.click();
      expect(onclick).toHaveBeenCalledOnce();
    } finally {
      add.mockRestore();
    }
  });

  it('ignores a press, Enter and Space: no click handler, no submit, no handler spread onto it', async () => {
    const { keys, button, onclick, onsubmit, onkeydown, onpointerdown } = setup({ disabled: true, reason: 'The game is running' });
    expect(button().getAttribute('aria-disabled')).toBe('true');

    await keys.click(button());
    button().focus();
    await keys.keyboard('{Enter}');
    await keys.keyboard(' ');

    expect(onclick).not.toHaveBeenCalled();
    expect(onsubmit).not.toHaveBeenCalled();
    expect(onkeydown).not.toHaveBeenCalled();
    expect(onpointerdown).not.toHaveBeenCalled();
  });

  it('Enter in a field of its form does not submit through it', async () => {
    const { keys, onsubmit } = setup({ disabled: true, reason: 'The game is running' });
    await keys.click(screen.getByRole('textbox', { name: 'Name' }));
    await keys.keyboard('{Enter}');
    expect(onsubmit).not.toHaveBeenCalled();
  });

  it('lets Tab and Escape through', async () => {
    const { keys, button } = setup({ disabled: true, reason: 'The game is running' });
    const page = vi.fn();
    document.addEventListener('keydown', page);
    try {
      button().focus();
      await keys.keyboard('{Escape}');
      expect(page).toHaveBeenCalledTimes(1);
    } finally {
      document.removeEventListener('keydown', page);
    }
  });

  it('stays the same element, focus kept, as the reason and the disabled state come and go', async () => {
    const { button, rerender, onclick, keys } = setup({ disabled: true, reason: 'The game is running' });
    const first = button();
    first.focus();

    await rerender({ disabled: false, reason: '' });
    await tick();
    expect(button()).toBe(first);
    expect(document.activeElement).toBe(first);
    expect(first.hasAttribute('aria-disabled')).toBe(false);
    await keys.click(first);
    expect(onclick).toHaveBeenCalledTimes(1);

    await rerender({ disabled: true, reason: 'The game is running' });
    await tick();
    expect(button()).toBe(first);
    expect(document.activeElement).toBe(first);
  });

  it('works as a plain button when enabled: the press, the submit and the spread handlers run', async () => {
    const { keys, button, onclick, onsubmit, onpointerdown } = setup({ disabled: false, reason: '' });
    await keys.click(button());
    expect(onclick).toHaveBeenCalledTimes(1);
    expect(onsubmit).toHaveBeenCalledTimes(1);
    expect(onpointerdown).toHaveBeenCalledTimes(1);
  });
});

describe('Button busy with its own action', () => {
  it('says it is busy, keeps its name and ignores every activation', async () => {
    const { keys, button, onclick, onsubmit, onkeydown, onpointerdown } = setup({ busy: true });
    expect(button().getAttribute('aria-busy')).toBe('true');
    expect(button().getAttribute('aria-disabled')).toBe('true');
    expect(button().hasAttribute('disabled')).toBe(false);
    expect(button().querySelector('.spinner')?.getAttribute('aria-hidden')).toBe('true');

    await keys.click(button());
    button().focus();
    await keys.keyboard('{Enter}');
    await keys.keyboard(' ');

    expect(onclick).not.toHaveBeenCalled();
    expect(onsubmit).not.toHaveBeenCalled();
    expect(onkeydown).not.toHaveBeenCalled();
    expect(onpointerdown).not.toHaveBeenCalled();
  });

  it('stays the same element with focus on it as its action starts and ends, and works again after', async () => {
    const { keys, button, onclick, rerender } = setup({ busy: false });
    const first = button();
    first.focus();

    await rerender({ busy: true });
    await tick();
    expect(button()).toBe(first);
    expect(document.activeElement).toBe(first);

    await rerender({ busy: false });
    await tick();
    expect(button()).toBe(first);
    expect(first.hasAttribute('aria-busy')).toBe(false);
    expect(first.hasAttribute('aria-disabled')).toBe(false);
    expect(first.querySelector('.spinner')).toBeNull();
    await keys.click(first);
    expect(onclick).toHaveBeenCalledTimes(1);
  });

  it('lets Tab and Escape through while busy', async () => {
    const { keys, button } = setup({ busy: true });
    button().focus();
    await keys.tab({ shift: true });
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Name' }));
  });
});

describe.each([
  ['busy', { busy: true }],
  ['disabled with a reason', { disabled: true, reason: 'The game is running' }],
])('Button %s blocks activations only', (_, props) => {
  function listen(type: 'keydown' | 'keyup') {
    const seen: KeyboardEvent[] = [];
    const record = (event: Event) => {
      if (event instanceof KeyboardEvent) seen.push(event);
    };
    window.addEventListener(type, record);
    return { seen, stop: () => window.removeEventListener(type, record) };
  }

  it('a shortcut pressed on it reaches the window: Ctrl+K, the appearance reset', async () => {
    const { keys, button } = setup(props);
    const down = listen('keydown');
    try {
      button().focus();
      await keys.keyboard('{Control>}k{/Control}');
      await keys.keyboard('{Control>}{Shift>}{Alt>}T{/Alt}{/Shift}{/Control}');
      expect(down.seen.filter((e) => e.ctrlKey).map((e) => e.key)).toEqual(['Control', 'k', 'Control', 'Shift', 'Alt', 'T']);
      expect(down.seen.at(-1)?.code).toBe('KeyT');
      expect(down.seen.every((e) => !e.defaultPrevented)).toBe(true);
    } finally {
      down.stop();
    }
  });

  it('as a menu button, holds back the arrows that would open its menu, and lets the other keys pass', async () => {
    const { keys, button, onkeydown } = setup({ ...props, popup: true });
    const down = listen('keydown');
    try {
      button().focus();
      await keys.keyboard('{ArrowDown}{ArrowUp}');
      expect(onkeydown).not.toHaveBeenCalled();
      expect(down.seen).toEqual([]);
      await keys.keyboard('{PageDown}{Home}');
      expect(down.seen.map((e) => e.key)).toEqual(['PageDown', 'Home']);
      expect(onkeydown).toHaveBeenCalledTimes(2);
    } finally {
      down.stop();
    }
  });

  it('arrows and page keys pass untouched, so the page around it still scrolls and moves focus', async () => {
    const { keys, button } = setup(props);
    const down = listen('keydown');
    const up = listen('keyup');
    try {
      button().focus();
      await keys.keyboard('{ArrowDown}{ArrowUp}{PageDown}{PageUp}{Home}{End}');
      expect(down.seen.map((e) => e.key)).toEqual(['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', 'Home', 'End']);
      expect(down.seen.some((e) => e.defaultPrevented)).toBe(false);
      expect(up.seen.map((e) => e.key)).toEqual(['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', 'Home', 'End']);
    } finally {
      down.stop();
      up.stop();
    }
  });

  it('Enter and Space, held or tapped, still do nothing', async () => {
    const { keys, button, onclick, onsubmit, onkeydown } = setup(props);
    const down = listen('keydown');
    try {
      button().focus();
      await keys.keyboard('{Enter>3}{/Enter}');
      await keys.keyboard('{ >3}{/ }');
      expect(onclick).not.toHaveBeenCalled();
      expect(onsubmit).not.toHaveBeenCalled();
      expect(onkeydown).not.toHaveBeenCalled();
      expect(down.seen).toEqual([]);
    } finally {
      down.stop();
    }
  });
});

// jsdom repeats no key: a held Enter is its repeated keydown and the click the browser makes of it.
describe('Button held down', () => {
  it('protects destructive buttons even when the caller has not requested once', async () => {
    const { button, keys, onclick, onsubmit } = setup({ variant: 'danger' });
    button().focus();
    await keys.keyboard('{Enter>4/}');
    expect(onclick).toHaveBeenCalledTimes(1);
    expect(onsubmit).toHaveBeenCalledTimes(1);
    await keys.keyboard('{Enter}');
    expect(onclick).toHaveBeenCalledTimes(2);
  });

  it('without once takes the click a repeated Enter makes as a press, as a native button does', async () => {
    const { button, onclick } = setup({});
    button().focus();

    await fireEvent.keyDown(button(), { key: 'Enter', repeat: true });
    await fireEvent.click(button());

    expect(onclick).toHaveBeenCalledTimes(1);
  });

  it('with once takes no repeat of a held Enter or Space as a press, and cancels the repeated keydown', async () => {
    const { button, onclick, onsubmit } = setup({ once: true });
    button().focus();

    for (const key of ['Enter', ' ']) {
      expect(await fireEvent.keyDown(button(), { key, repeat: true })).toBe(false);
      await fireEvent.click(button());
    }

    expect([onclick.mock.calls.length, onsubmit.mock.calls.length]).toEqual([0, 0]);
  });

  it('with once a key let go and pressed again, a pointer click, a click after blur or after the key is let go all press it', async () => {
    const { button, onclick } = setup({ once: true });
    button().focus();

    await fireEvent.keyDown(button(), { key: 'Enter', repeat: true });
    await fireEvent.keyUp(button(), { key: 'Enter' });
    await fireEvent.keyDown(button(), { key: 'Enter' });
    await fireEvent.click(button());
    expect(onclick).toHaveBeenCalledTimes(1);

    await fireEvent.keyDown(button(), { key: 'Enter', repeat: true });
    await fireEvent.click(button(), { detail: 1 });
    expect(onclick).toHaveBeenCalledTimes(2);

    await fireEvent.keyDown(button(), { key: 'Enter', repeat: true });
    await fireEvent.blur(button());
    await fireEvent.click(button());
    expect(onclick).toHaveBeenCalledTimes(3);

    // A click from script (Big Picture's confirm) after the held key is let go.
    await fireEvent.keyDown(button(), { key: 'Enter', repeat: true });
    await fireEvent.keyUp(button(), { key: 'Enter' });
    await fireEvent.click(button());
    expect(onclick).toHaveBeenCalledTimes(4);
  });

  it('with once a held Enter presses once; without it, once per repeat', async () => {
    const held = setup({ once: true });
    held.button().focus();
    await held.keys.keyboard('{Enter>4/}');
    expect(held.onclick).toHaveBeenCalledTimes(1);
    document.body.replaceChildren(app);
    app.replaceChildren();

    const plain = setup({});
    plain.button().focus();
    await plain.keys.keyboard('{Enter>4/}');
    expect(plain.onclick).toHaveBeenCalledTimes(4);
  });
});

describe('Button shapes', () => {
  it('fills its row when asked', () => {
    const { button } = setup({ block: true });
    expect(button().classList.contains('block')).toBe(true);
    expect(buttonSource).toMatch(/\.block \{\s*width: 100%;/);
  });

  // Lifting or pressing one half alone would step the seam between the two.
  it('a joined half neither lifts nor presses in on its own: the pair stays still', () => {
    const css = styleOf(buttonSource, 'Button.svelte');
    const still = ".btn:is(.join-start, .join-end):is(:hover, :active):not(:disabled, [aria-disabled='true'])";
    expect(ruleBody(css, still)).toEqual({ transform: 'none', 'box-shadow': 'none' });
    const at = (selector: string) => css.indexOf(`${selector} {`);
    expect(at(still)).toBeGreaterThan(at(".primary:hover:not(:disabled, [aria-disabled='true'])"));
    expect(at(still)).toBeGreaterThan(at(".btn:active:not(:disabled, [aria-disabled='true'])"));
  });

  it('joins a neighbour on one side: no rounding there', () => {
    expect(buttonSource).toMatch(/\.join-end \{\s*border-top-right-radius: 0;\s*border-bottom-right-radius: 0;/);
    expect(buttonSource).toMatch(/\.join-start \{[^}]*border-top-left-radius: 0;\s*border-bottom-left-radius: 0;/);
  });
});
