import { Heart } from '@lucide/svelte';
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

// jsdom applies no @media and has no :hover: `mediaMatching` stands in for a screen whose primary
// pointer cannot hover. The layout itself (nothing overlaps at the least cover) is Chromium's to show.
const HOVER_NONE = '(hover: none)';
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

describe('GameCard on a screen without hover', () => {
  it('shows Play and the quick actions at rest, and they take a tap', () => {
    const { part } = card();
    applyStyles(part('.play'), mediaMatching(source, HOVER_NONE));

    expect(getComputedStyle(part('.play')).opacity).toBe('1');
    expect(getComputedStyle(part('.quick-btn')).opacity).toBe('1');
    expect(getComputedStyle(part('.quick-btn')).pointerEvents).toBe('auto');
  });

  it('keeps the compat verdict shown, above Play, while Play shows and while the game runs', () => {
    const { part } = card({ running: true });
    applyStyles(part('.compat'), mediaMatching(source, HOVER_NONE));
    const verdict = getComputedStyle(part('.compat'));

    expect(verdict.opacity).toBe('1');
    expect(verdict.bottom).toBe(rem(1 + 3.2 + 0.4));
  });

  it('moves the source badge under the quick actions, which take the top row', () => {
    const { part } = card({ source: 'steam' });
    const badge = part('.source');
    if (!badge) return expect.unreachable('the card draws no source badge');
    applyStyles(badge, mediaMatching(source, HOVER_NONE));

    expect(getComputedStyle(badge).top).toBe(rem(0.8 + 3 + 0.4));
  });

  it('a tap on the cover outside the buttons still opens the game', async () => {
    const { part, user } = card();
    applyStyles(part('.cover'), mediaMatching(source, HOVER_NONE));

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
