import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resized, stubResizeObserver } from '../testing/resizeObserver';
import { watchPageFocus } from './pageFocus';

let shell: HTMLElement;
let slot: HTMLElement;
let play: HTMLButtonElement;
let stop: () => void;

beforeEach(() => {
  stubResizeObserver();
  shell = document.createElement('div');
  shell.innerHTML = '<div data-bp-page><section><button data-bp-focus="play">Play</button></section></div>';
  document.body.append(shell);
  slot = shell.firstElementChild as HTMLElement;
  play = slot.querySelector('button')!;
  slot.getBoundingClientRect = () => new DOMRect(0, 77, 640, 335);
  play.getBoundingClientRect = () => new DOMRect(68, 376, 163, 77);
  play.scrollIntoView = vi.fn();
  stop = watchPageFocus(shell);
  play.focus();
});

afterEach(() => {
  stop();
  shell.remove();
  vi.unstubAllGlobals();
});

describe('Big Picture after a change of layout', () => {
  it('reveals the same button if the window shrinks or details arrive above it', () => {
    resized(slot);
    resized(play.parentElement!);
    expect(play.scrollIntoView).toHaveBeenCalledTimes(2);
    expect(document.activeElement).toBe(play);
    play.getBoundingClientRect = () => new DOMRect(30, 120, 120, 52);
    resized(play.parentElement!);
    expect(play.scrollIntoView).toHaveBeenCalledTimes(2);
  });

  it('does not follow a stale choice or fight manual scrolling', () => {
    play.blur();
    resized(slot);
    play.focus();
    slot.dispatchEvent(new WheelEvent('wheel', { bubbles: true }));
    resized(slot);
    expect(play.scrollIntoView).not.toHaveBeenCalled();
    play.blur();
    play.focus();
    resized(slot);
    expect(play.scrollIntoView).toHaveBeenCalledTimes(1);
    stop();
    resized(slot);
    expect(play.scrollIntoView).toHaveBeenCalledTimes(1);
  });
});
