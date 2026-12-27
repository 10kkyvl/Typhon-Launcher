import { Heart, ThumbsDown } from '@lucide/svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CompatInfo } from '../services/sources';
import { resetHistory, route } from '../stores/router';
import { renderDom } from '../testing/dom';
import { applyStyles, mediaMatching } from '../testing/styles';
import GameCard from './GameCard.svelte';
import source from './GameCard.svelte?raw';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

afterEach(() => resetHistory());

// jsdom applies no @media and has no :hover: `mediaMatching` stands in for touch, including a secondary
// pointer next to a trackpad. The layout itself (nothing overlaps at the least cover) is Chromium's to show.
const TOUCH = '(hover: none), (any-pointer: coarse)';
// jsdom resolves a rem at 16px, a calc of rems included.
const rem = (n: number) => `${+(n * 16).toFixed(3)}px`;

function card(props: Record<string, unknown> = {}) {
  const rendered = renderDom(GameCard, {
    id: 'g1',
    title: 'Hades',
    installed: true,
    onplay: vi.fn(),
    compat: { works: 3, total: 4 } satisfies CompatInfo,
    actions: [{ id: 'fav', label: 'Add to favourites', icon: Heart, onclick: vi.fn() }],
    ...props,
  });
  const part = (selector: string) => document.querySelector(selector) as HTMLElement;
  return { ...rendered, part };
}

describe('GameCard dismissal', () => {
  const dismiss = { id: 'dismiss', label: 'Not interested', icon: ThumbsDown, onclick: vi.fn() };

  it('a held key cannot dismiss the next recommendation', async () => {
    const onclick = vi.fn();
    const { part, user } = card({ actions: [{ ...dismiss, onclick }] });
    part('.quick-btn').focus();
    await user.keyboard('{Enter>4/}');
    expect(onclick).toHaveBeenCalledTimes(1);
  });

  it('only delays a mouse dismissal when there is no touch pointer', () => {
    const rules = mediaMatching(source, '(hover: hover) and (not (any-pointer: coarse))');
    expect(rules).not.toBe(source);
    expect(rules).not.toContain('@media (hover: hover)');
  });

  it('keeps the hidden corner clear for a cover click and reveals the action without a spring', async () => {
    const { part, user } = card({ actions: [dismiss] });
    const button = part('.quick-btn');
    applyStyles(button, mediaMatching(source, '(hover: hover) and (not (any-pointer: coarse))'));
    expect(getComputedStyle(part('.quick')).pointerEvents).toBe('none');
    expect(getComputedStyle(button).pointerEvents).toBe('none');
    expect(getComputedStyle(button).transform).toBe('none');
    expect(getComputedStyle(button).transition).not.toContain('spring');
    await user.click(part('.cover'));
    expect(get(route)).toMatchObject({ name: 'game', params: { id: 'g1' } });
    expect(dismiss.onclick).not.toHaveBeenCalled();
    await user.unhover(part('.cover'));
    expect(document.activeElement).toBe(part('.cover'));
    expect(getComputedStyle(button).opacity).toBe('0');
    expect(getComputedStyle(button).pointerEvents).toBe('none');
  });

  it('keeps dismissal available immediately on touch', async () => {
    const onclick = vi.fn();
    const { part, user } = card({ actions: [{ ...dismiss, onclick }] });
    const button = part('.quick-btn');
    applyStyles(button, mediaMatching(source, TOUCH));
    expect(getComputedStyle(button).opacity).toBe('1');
    expect(getComputedStyle(button).pointerEvents).toBe('auto');
    await user.click(button);
    expect(onclick).toHaveBeenCalledOnce();
  });
});

describe('GameCard on a screen without hover', () => {
  it('shows Play and the quick actions at rest, and they take a tap', () => {
    const { part } = card();
    applyStyles(part('.play'), mediaMatching(source, TOUCH));

    expect(getComputedStyle(part('.play')).opacity).toBe('1');
    expect(getComputedStyle(part('.quick-btn')).opacity).toBe('1');
    expect(getComputedStyle(part('.quick-btn')).pointerEvents).toBe('auto');
  });

  it('keeps the compat verdict shown, above Play, while Play shows and while the game runs', () => {
    const { part } = card({ running: true });
    applyStyles(part('.compat'), mediaMatching(source, TOUCH));
    const verdict = getComputedStyle(part('.compat'));

    expect(verdict.opacity).toBe('1');
    expect(verdict.bottom).toBe(rem(1 + 3.2 + 0.4));
  });

  it('moves the source badge under the quick actions, which take the top row', () => {
    const { part } = card({ source: 'steam' });
    const badge = part('.source');
    if (!badge) return expect.unreachable('the card draws no source badge');
    applyStyles(badge, mediaMatching(source, TOUCH));

    expect(getComputedStyle(badge).top).toBe(rem(0.8 + 3 + 0.4));
  });

  it('a tap on the cover outside the buttons still opens the game', async () => {
    const { part, user } = card();
    applyStyles(part('.cover'), mediaMatching(source, TOUCH));

    await user.click(part('.cover'));

    expect(get(route)).toMatchObject({ name: 'game', params: { id: 'g1' } });
  });

  it('with a pointer that hovers, keeps them hidden and out of the pointer’s way at rest, as before', () => {
    const { part } = card({ source: 'steam' });
    applyStyles(part('.play'), source);

    expect(getComputedStyle(part('.play')).opacity).toBe('0');
    expect(getComputedStyle(part('.quick-btn')).opacity).toBe('0');
    expect(getComputedStyle(part('.quick-btn')).pointerEvents).toBe('none');
    expect(getComputedStyle(part('.compat')).bottom).toBe(rem(0.6));
    expect(getComputedStyle(part('.source')).top).toBe(rem(0.6));
  });
});
