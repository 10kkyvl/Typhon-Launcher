import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../../i18n';
import type { GridBlock } from '../../profile/layoutView';
import { calls, resetBindings } from '../../testing/fakeBinding';
import { user } from '../../testing/dom';
import { description } from '../../testing/hints';
import BlockGrid from './BlockGrid.svelte';
import { blockLabel } from './blockLabels';

vi.mock('@wailsio/runtime', async () => (await import('../../testing/dom')).wailsRuntime());
vi.mock('../../services/backend', () => ({ inWails: true }));
vi.mock('../../../../bindings/typhon/internal/account', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'account'));
vi.mock('../../../../bindings/typhon/internal/library', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'library'));
vi.mock('../../../../bindings/typhon/internal/profile', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'profile'));
vi.mock('../../services/account', async (original) => (await import('./blocksTesting')).wholeService(await original()));
vi.mock('../../services/library', async (original) => (await import('./blocksTesting')).wholeService(await original()));
vi.mock('../../services/profile', async (original) => (await import('./blocksTesting')).wholeService(await original()));

function genres(id: string): GridBlock {
  return { id, index: 0, type: 'genres', width: 'full', hidden: false, issue: false, body: { kind: 'genres', breakdown: { genres: [], other: 0, unknown: 0 } } };
}

function text(id: string): GridBlock {
  return { id, index: 0, type: 'text', width: 'full', hidden: false, issue: false, body: { kind: 'text', title: '', body: id } };
}

function unknown(id: string): GridBlock {
  return { id, index: 0, type: 'future', width: 'full', hidden: false, issue: false, body: { kind: 'unknown' } };
}

const indexed = (blocks: GridBlock[]) => blocks.map((block, index) => ({ ...block, index }));

/**
 * A grid in the editor whose page applies every move, width and removal, as the profile page does;
 * `held` is the reason the page holds the layout for (a save on its way).
 */
function editor(start: GridBlock[], held?: string) {
  let blocks = indexed(start);
  const moves: [number, number][] = [];
  const onmove = vi.fn((from: number, to: number) => {
    moves.push([from, to]);
    const next = [...blocks];
    const [moved] = next.splice(from, 1);
    next.splice(to, 0, moved);
    blocks = indexed(next);
    void rendered.rerender({ blocks });
  });
  const onremove = vi.fn((id: string) => {
    blocks = indexed(blocks.filter((block) => block.id !== id));
    void rendered.rerender({ blocks });
  });
  const onselect = vi.fn();
  const onwidth = vi.fn((id: string, width: GridBlock['width']) => {
    blocks = blocks.map((block) => (block.id === id ? { ...block, width } : block));
    void rendered.rerender({ blocks });
  });
  const rendered = render(BlockGrid, { props: { blocks, editing: true, held, onmove, onremove, onselect, onwidth } });
  return { moves, onmove, onremove, onselect, onwidth, rendered, order: () => blocks.map((block) => block.id) };
}

const handle = (id: string) => document.querySelector<HTMLElement>(`[data-handle="${id}"]`) as HTMLElement;
const text$ = () => blockLabel('text');

beforeEach(() => {
  locale.set('en');
  resetBindings();
});

afterEach(() => {
  expect(calls).toEqual([]);
});

describe('reordering the blocks with the keyboard', () => {
  it('moves the block whose handle has focus with the arrows, and keeps focus on that handle', async () => {
    const grid = editor([text('a'), text('b'), text('c')]);
    const keys = user();
    handle('a').focus();

    await keys.keyboard('{ArrowDown}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['b', 'a', 'c']));
    await vi.waitFor(() => expect(document.activeElement).toBe(handle('a')));
    await keys.keyboard('{ArrowRight}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['b', 'c', 'a']));
    await keys.keyboard('{ArrowLeft}');
    await keys.keyboard('{ArrowUp}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['a', 'b', 'c']));
    await vi.waitFor(() => expect(document.activeElement).toBe(handle('a')));
    expect(grid.moves).toEqual([[0, 1], [1, 2], [2, 1], [1, 0]]);
  });

  it('does nothing at either end, or for another key', async () => {
    const grid = editor([text('a'), text('b')]);
    const keys = user();
    handle('a').focus();

    await keys.keyboard('{ArrowUp}');
    await keys.keyboard('{Home}');
    await keys.keyboard('x');
    handle('b').focus();
    await keys.keyboard('{ArrowDown}');
    expect(grid.onmove).not.toHaveBeenCalled();
  });

  it('passes over a block of a kind this launcher does not know, moving by the indexes of the layout', async () => {
    const grid = editor([text('a'), unknown('x'), text('b')]);
    handle('a').focus();

    await user().keyboard('{ArrowDown}');
    expect(grid.moves).toEqual([[0, 2]]);
  });

  it('moves a block with its move buttons too', async () => {
    const grid = editor([text('a'), genres('g')]);
    const clicks = user();

    await clicks.click(screen.getByRole('button', { name: msg('social.moveDown', { title: text$() }) }));
    expect(grid.moves).toEqual([[0, 1]]);
    await clicks.click(screen.getByRole('button', { name: msg('social.moveDown', { title: blockLabel('genres') }) }));
    expect(grid.moves).toEqual([[0, 1], [0, 1]]);
  });

  it('names each handle by its block, and gives every block its width, settings and remove controls', async () => {
    const grid = editor([text('a'), genres('g')]);
    const clicks = user();

    expect(handle('a').getAttribute('aria-label')).toBe(msg('profile.dragBlock', { name: text$() }));
    await clicks.click(screen.getByRole('button', { name: msg('profile.blockSettings', { name: text$() }) }));
    await clicks.click(screen.getAllByRole('radio', { name: msg('profile.widthHalf') })[0]);
    await clicks.click(screen.getByRole('button', { name: msg('profile.removeBlock', { name: blockLabel('genres') }) }));
    expect([grid.onselect.mock.calls, grid.onwidth.mock.calls, grid.onremove.mock.calls]).toEqual([[['a']], [['a', 'half']], [['g']]]);
  });
});

describe('what a move says, and where focus stays', () => {
  const statuses = () => screen.queryAllByRole('status').map((status) => status.textContent?.trim() ?? '').filter(Boolean);

  it('says once where a block moved with the keyboard went', async () => {
    editor([text('a'), genres('g'), text('c')]);
    const keys = user();
    handle('a').focus();

    await keys.keyboard('{ArrowDown}');
    await vi.waitFor(() => expect(statuses()).toEqual([msg('profile.blockMoved', { name: text$(), position: 2, count: 3 })]));
    await keys.keyboard('{ArrowDown}');
    await vi.waitFor(() => expect(statuses()).toEqual([msg('profile.blockMoved', { name: text$(), position: 3, count: 3 })]));
  });

  it('says a move again when its words are the same as the last move\'s', async () => {
    const grid = editor([text('a'), genres('g'), text('c')]);
    const keys = user();
    const region = screen.getByRole('status');
    const heard: string[] = [];
    const watch = new MutationObserver(() => heard.push(region.textContent ?? ''));
    watch.observe(region, { childList: true, characterData: true, subtree: true });
    const twice = msg('profile.blockMoved', { name: text$(), position: 2, count: 3 });

    handle('a').focus();
    await keys.keyboard('{ArrowDown}');
    await vi.waitFor(() => expect(region.textContent).toBe(twice));
    handle('c').focus();
    await keys.keyboard('{ArrowUp}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['g', 'c', 'a']));
    await vi.waitFor(() => expect(heard.filter((words) => words === twice)).toHaveLength(2));
    watch.disconnect();
    // Between the two, the region was emptied: a reader speaks a change of its text, not a text set again.
    expect(heard.slice(heard.indexOf(twice) + 1, heard.lastIndexOf(twice))).toContain('');
  });

  describe('on the clock', () => {
    // The clock of timeouts alone: the width control's plate runs on animation frames of its own.
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    });
    afterEach(() => {
      vi.useRealTimers();
    });

    /** Focus on a handle, its hint shown and nothing else left to run. */
    async function focusHandle(id: string) {
      handle(id).focus();
      await vi.runAllTimersAsync();
      expect(vi.getTimerCount()).toBe(0);
    }

    /** A move by the keyboard, and the microtasks it runs in. */
    async function moveBy(id: string, key: string) {
      if (document.activeElement !== handle(id)) await focusHandle(id);
      await fireEvent.keyDown(handle(id), { key });
      await tick();
    }

    // A reader hears a change of the region's text; one emptied and filled in a single task never
    // showed its empty text, so the same words again would not be a change.
    it('leaves the region empty for a task before it says a move, the same words as the last move\'s included', async () => {
      const grid = editor([text('a'), genres('g'), text('c')]);
      const region = screen.getByRole('status');
      const twice = msg('profile.blockMoved', { name: text$(), position: 2, count: 3 });

      await moveBy('a', 'ArrowDown');
      await vi.advanceTimersByTimeAsync(0);
      expect(region.textContent).toBe('');
      await vi.runAllTimersAsync();
      expect(region.textContent).toBe(twice);

      await moveBy('c', 'ArrowUp');
      expect(grid.order()).toEqual(['g', 'c', 'a']);
      await vi.advanceTimersByTimeAsync(0);
      expect(region.textContent).toBe('');
      await vi.runAllTimersAsync();
      expect(region.textContent).toBe(twice);
    });

    it('says the latest of two quick moves only', async () => {
      editor([text('a'), genres('g'), text('c')]);
      const region = screen.getByRole('status');

      await moveBy('a', 'ArrowDown');
      await moveBy('a', 'ArrowDown');
      expect(vi.getTimerCount()).toBe(1);
      await vi.runAllTimersAsync();
      expect(region.textContent).toBe(msg('profile.blockMoved', { name: text$(), position: 3, count: 3 }));
    });

    it('a grid taken away before it speaks leaves nothing running, whether the move had settled or not', async () => {
      const blocks = indexed([text('a'), genres('g')]);
      const swapped = indexed([blocks[1], blocks[0]]);
      const settled = render(BlockGrid, { props: { blocks, editing: true, onmove: () => void settled.rerender({ blocks: swapped }) } });
      await moveBy('a', 'ArrowDown');
      expect(vi.getTimerCount()).toBe(1);
      settled.unmount();
      expect(vi.getTimerCount()).toBe(0);

      const midway = render(BlockGrid, { props: { blocks, editing: true, onmove: () => void midway.rerender({ blocks: swapped }) } });
      await focusHandle('a');
      void fireEvent.keyDown(handle('a'), { key: 'ArrowDown' });
      midway.unmount();
      await tick();
      await tick();
      expect(vi.getTimerCount()).toBe(0);
    });
  });

  it('keeps focus on a move button pressed with the keyboard, on the moved block, and says the move', async () => {
    const grid = editor([text('a'), genres('g'), text('c')]);
    const keys = user();
    // The first of the two text blocks' buttons, before the move and after it.
    const down = () => screen.getAllByRole('button', { name: msg('social.moveDown', { title: text$() }) })[0];
    down().focus();

    await keys.keyboard('{Enter}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['g', 'a', 'c']));
    await vi.waitFor(() => expect(document.activeElement).toBe(down()));
    await vi.waitFor(() => expect(statuses()).toEqual([msg('profile.blockMoved', { name: text$(), position: 2, count: 3 })]));
  });

  it('says nothing for a press at an end, which moves nothing', async () => {
    editor([text('a'), genres('g')]);
    handle('a').focus();

    await user().keyboard('{ArrowUp}');
    await tick();
    expect(statuses()).toEqual([]);
  });
});

describe('dragging a block', () => {
  it('drops the grabbed block where the pointer is let go, and an Escape lets go of it unmoved', async () => {
    const grid = editor([text('a'), text('b')]);
    const cells = [...document.querySelectorAll<HTMLElement>('[data-index]')];
    cells.forEach((cell, index) => {
      cell.getBoundingClientRect = () => ({ left: 0, right: 100, top: index * 100, bottom: index * 100 + 90, width: 100, height: 90, x: 0, y: index * 100, toJSON: () => ({}) });
    });
    const grip = handle('a');
    grip.setPointerCapture = () => {};

    await fireEvent.pointerDown(grip, { button: 0, pointerId: 1 });
    await fireEvent.keyDown(grip, { key: 'Escape' });
    await fireEvent.pointerUp(grip);
    expect(grid.onmove).not.toHaveBeenCalled();

    await fireEvent.pointerDown(grip, { button: 0, pointerId: 1 });
    await fireEvent.pointerMove(grip, { clientX: 50, clientY: 150 });
    await fireEvent.pointerUp(grip);
    expect(grid.moves).toEqual([[0, 1]]);
  });
});

describe('while the page holds the layout (a save on its way)', () => {
  const SAVING = 'Saving…';
  const named = (key: 'social.moveUp' | 'social.moveDown', id: 'a' | 'g') => screen.getByRole('button', { name: msg(key, { title: id === 'a' ? text$() : blockLabel('genres') }) });
  const removeOf = (id: 'a' | 'g') => screen.getByRole('button', { name: msg('profile.removeBlock', { name: id === 'a' ? text$() : blockLabel('genres') }) });
  const widths = () => screen.getAllByRole('radiogroup').map((group) => group.querySelector('[aria-checked="true"]')?.textContent?.trim());

  it('refuses every change of the layout: the handle\'s keys and drag, the move buttons, the width and Remove', async () => {
    const grid = editor([text('a'), genres('g')], SAVING);
    const keys = user();
    const cells = [...document.querySelectorAll<HTMLElement>('[data-index]')];
    cells.forEach((cell, index) => {
      cell.getBoundingClientRect = () => ({ left: 0, right: 100, top: index * 100, bottom: index * 100 + 90, width: 100, height: 90, x: 0, y: index * 100, toJSON: () => ({}) });
    });
    const grip = handle('a');
    grip.setPointerCapture = () => {};

    grip.focus();
    await keys.keyboard('{ArrowDown}');
    await fireEvent.pointerDown(grip, { button: 0, pointerId: 1 });
    await fireEvent.pointerMove(grip, { clientX: 50, clientY: 150 });
    await fireEvent.pointerUp(grip);
    await keys.click(named('social.moveDown', 'a'));
    await keys.click(named('social.moveUp', 'g'));
    await keys.click(screen.getAllByRole('radio', { name: msg('profile.widthHalf') })[0]);
    const radio = screen.getAllByRole('radio', { name: msg('profile.widthFull') })[1];
    radio.focus();
    await keys.keyboard('{ArrowRight}');
    await keys.click(removeOf('g'));
    await tick();

    expect([grid.onmove.mock.calls, grid.onwidth.mock.calls, grid.onremove.mock.calls]).toEqual([[], [], []]);
    expect({ order: grid.order(), widths: widths() }).toEqual({ order: ['a', 'g'], widths: ['1', '1'] });
  });

  it('holds each of those controls focusable and described by the reason; the settings opener stays live', async () => {
    const grid = editor([text('a'), genres('g')], SAVING);

    for (const control of [handle('a'), named('social.moveDown', 'a'), named('social.moveUp', 'g'), removeOf('a')]) {
      expect({ disabled: control.matches(':disabled'), held: control.getAttribute('aria-disabled'), reason: description(control) }).toEqual({ disabled: false, held: 'true', reason: SAVING });
    }
    for (const group of screen.getAllByRole('radiogroup')) {
      expect(description(group)).toBe(SAVING);
      for (const radio of within(group).getAllByRole('radio')) expect(radio.matches(':disabled')).toBe(false);
    }
    await user().click(screen.getByRole('button', { name: msg('profile.blockSettings', { name: text$() }) }));
    expect(grid.onselect.mock.calls).toEqual([['a']]);
  });

  it('keeps focus on a control the save starts under, and lets the layout change again once it is done', async () => {
    const grid = editor([text('a'), genres('g')]);
    const down = named('social.moveDown', 'a');
    down.focus();

    await grid.rendered.rerender({ held: SAVING });
    expect({ focused: document.activeElement === down, disabled: down.matches(':disabled'), reason: description(down) }).toEqual({ focused: true, disabled: false, reason: SAVING });
    expect(handle('a').getAttribute('aria-disabled')).toBe('true');

    await grid.rendered.rerender({ held: '' });
    expect([down.getAttribute('aria-disabled'), handle('a').hasAttribute('aria-disabled'), description(handle('a'))]).toEqual([null, false, '']);
    await user().keyboard('{Enter}');
    await vi.waitFor(() => expect(grid.order()).toEqual(['g', 'a']));
  });

  it('keeps focus on the width a save starts under: the group says it is held, once, and the arrows move nothing', async () => {
    const grid = editor([text('a'), genres('g')]);
    const keys = user();
    const group = screen.getAllByRole('radiogroup')[0];
    const full = within(group).getByRole('radio', { name: msg('profile.widthFull') });
    full.focus();

    await grid.rendered.rerender({ held: SAVING });
    expect({ focused: document.activeElement === full, disabled: full.matches(':disabled'), tab: full.tabIndex }).toEqual({ focused: true, disabled: false, tab: 0 });
    expect({ held: group.getAttribute('aria-disabled'), reason: description(group), radios: within(group).getAllByRole('radio').map((radio) => description(radio)) }).toEqual({
      held: 'true',
      reason: SAVING,
      radios: ['', '', ''],
    });
    await keys.keyboard('{ArrowRight}');
    await keys.keyboard(' ');
    expect(document.activeElement).toBe(full);
    expect(grid.onwidth).not.toHaveBeenCalled();

    await grid.rendered.rerender({ held: '' });
    expect(group.hasAttribute('aria-disabled')).toBe(false);
    await keys.keyboard('{ArrowRight}');
    expect(grid.onwidth.mock.calls).toEqual([['a', 'half']]);
    expect(widths()).toEqual(['1/2', '1']);
  });

  it('lets go of a drag that the save started under, moving nothing', async () => {
    const grid = editor([text('a'), genres('g')]);
    const cells = [...document.querySelectorAll<HTMLElement>('[data-index]')];
    cells.forEach((cell, index) => {
      cell.getBoundingClientRect = () => ({ left: 0, right: 100, top: index * 100, bottom: index * 100 + 90, width: 100, height: 90, x: 0, y: index * 100, toJSON: () => ({}) });
    });
    const grip = handle('a');
    grip.setPointerCapture = () => {};

    await fireEvent.pointerDown(grip, { button: 0, pointerId: 1 });
    await fireEvent.pointerMove(grip, { clientX: 50, clientY: 150 });
    await grid.rendered.rerender({ held: SAVING });
    await fireEvent.pointerUp(grip);
    expect(grid.onmove).not.toHaveBeenCalled();
    expect(document.querySelector('.cell.dragging, .cell.over')).toBeNull();
  });

  it('lets go of the drag the moment the save starts, before the pointer comes up: no drop outline while it saves', async () => {
    const grid = editor([text('a'), genres('g')]);
    const cells = [...document.querySelectorAll<HTMLElement>('[data-index]')];
    cells.forEach((cell, index) => {
      cell.getBoundingClientRect = () => ({ left: 0, right: 100, top: index * 100, bottom: index * 100 + 90, width: 100, height: 90, x: 0, y: index * 100, toJSON: () => ({}) });
    });
    const grip = handle('a');
    grip.setPointerCapture = () => {};

    await fireEvent.pointerDown(grip, { button: 0, pointerId: 1 });
    await fireEvent.pointerMove(grip, { clientX: 50, clientY: 150 });
    expect(document.querySelector('.cell.over')).not.toBeNull();
    await grid.rendered.rerender({ held: SAVING });
    await tick();
    expect(document.querySelector('.cell.dragging, .cell.over')).toBeNull();
    await fireEvent.pointerMove(grip, { clientX: 50, clientY: 150 });
    expect(document.querySelector('.cell.dragging, .cell.over')).toBeNull();
  });
});
