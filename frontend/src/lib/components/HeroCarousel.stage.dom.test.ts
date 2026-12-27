import { fireEvent, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { stageGame } from '../stores/stage';
import { renderDom } from '../testing/dom';
import HeroCarousel, { ADVANCE_MS, type HeroSlide } from './HeroCarousel.svelte';

const slide = (id: string, patch: Partial<HeroSlide> = {}): HeroSlide => ({ id, title: `Game ${id}`, art: {}, staged: true, ...patch });
const region = () => screen.getByRole('region', { name: msg('library.carousel.label') });
const pickers = () => within(screen.getByRole('group', { name: msg('library.carousel.picker') })).getAllByRole('button');
const staged = () => get(stageGame);
// A release is published after the task that made it.
const settle = async () => {
  await Promise.resolve();
  await tick();
};

function setup(patch: { slides?: HeroSlide[]; stage?: boolean; ambient?: boolean } = {}) {
  const props = { slides: [slide('a'), slide('b'), slide('c')], onopen: vi.fn(), onplay: vi.fn(), onstop: vi.fn(), stage: true, ...patch };
  return { props, ...renderDom(HeroCarousel, props) };
}

/** The slides' own blocks: the words and, for a game with no wide art, its cover. */
const slideBlocks = () => [...region().querySelectorAll<HTMLElement>('[data-picture]')];
const blockOf = (title: string) => slideBlocks().find((block) => block.textContent?.includes(title)) as HTMLElement;

describe('HeroCarousel: the stage', () => {
  it('keeps a clickable, named title during load, after success, on replacement and on error', async () => {
    const logo = '/media/games/a/0123456789abcdef.png';
    const { user, props, rerender } = setup({ slides: [slide('a', { art: { logo } })] });
    const named = () => screen.getByRole('button', { name: 'Game a' });
    const img = () => named().querySelector('img') as HTMLImageElement;
    const initial = img();
    expect(initial?.getAttribute('src')).toBe(logo);
    expect(initial.alt).toBe('');
    expect(named().querySelector('.sr-only')).toBeNull();
    await fireEvent.load(initial);
    expect(named().querySelector('.sr-only')?.textContent).toBe('Game a');
    await user.click(initial);
    expect(props.onopen).toHaveBeenCalledWith('a');

    const replacement = '/media/games/a/fffedcba98765432.png';
    await rerender({ ...props, slides: [slide('a', { art: { logo: replacement } })] });
    expect(img()?.getAttribute('src')).toBe(replacement);
    await fireEvent.load(initial);
    expect(named().querySelector('.sr-only')).toBeNull();
    await fireEvent.error(img());
    expect(named().querySelector('img')).toBeNull();
    expect(named().textContent).toContain('Game a');
  });

  it('keeps the text title off the stage and never loads a remote or escaped logo', () => {
    setup({ slides: [
      slide('a', { art: { logo: '/media/games/a/0123456789abcdef.png' }, staged: false }),
      slide('b', { art: { logo: 'https://example.org/logo.png' } }),
      slide('c', { art: { logo: '/media/games/../private.png' } }),
    ] });
    for (const block of slideBlocks()) expect(block.querySelector('.title img')).toBeNull();
  });

  it('puts the game of the slide on screen on the stage by its id, moves it with the slide, and lets go once removed', async () => {
    vi.useFakeTimers();
    const { unmount } = setup();
    expect(staged()).toBe('a');

    await vi.advanceTimersByTimeAsync(ADVANCE_MS);
    await settle();
    expect(staged()).toBe('b');

    unmount();
    await settle();
    expect(staged()).toBeNull();
  });

  it('follows a slide the player picks', async () => {
    const { user } = setup();
    await user.click(pickers()[2]);
    await settle();
    expect(staged()).toBe('c');
  });

  it('keeps the slide on screen on the stage while a hold freezes the list', async () => {
    vi.useFakeTimers();
    const { props, rerender } = setup();
    await vi.advanceTimersByTimeAsync(ADVANCE_MS);
    await fireEvent.pointerEnter(region());

    await rerender({ ...props, slides: [slide('x'), slide('c'), slide('a')] });
    await settle();
    expect(staged()).toBe('b');

    // Let go, the new list takes over; the slide's game left it, so the slide at its place is shown.
    await fireEvent.pointerLeave(region());
    await settle();
    expect(staged()).toBe('c');
  });

  it('claims nothing without `stage`, whatever else it feeds', async () => {
    vi.useFakeTimers();
    setup({ stage: false, ambient: true });
    await vi.advanceTimersByTimeAsync(ADVANCE_MS);
    await settle();
    expect(staged()).toBeNull();
  });
});

describe('HeroCarousel: the block on the stage', () => {
  it('draws no picture of its own for a game the stage shows: its words alone', () => {
    setup({ slides: [slide('a', { art: { cover: 'a-cover.png' } }), slide('b')] });
    for (const block of slideBlocks()) {
      expect(block.dataset.picture).toBe('stage');
      expect(block.querySelector('img, svg.generated-art')).toBeNull();
    }
  });

  it('shows the cover of a game with no wide art in the block, as a poster', () => {
    setup({ slides: [slide('a', { staged: false, art: { cover: 'a-poster.png' } }), slide('b')] });
    const block = blockOf('Game a');
    expect(block.dataset.picture).toBe('cover');
    const img = block.querySelector('img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('a-poster.png');
    expect(img.getAttribute('alt')).toBe('');
    expect((img.closest('.artwork') as HTMLElement).style.aspectRatio).toBe('3 / 4');
    expect(blockOf('Game b').querySelector('img')).toBeNull();
  });

  it("falls to the game's own cover, then to its generated art by the slide's seed", async () => {
    setup({ slides: [slide('a', { staged: false, artSeed: 'canon-a', art: { cover: 'meta.png', fallback: 'own.png' } })] });
    const img = () => blockOf('Game a').querySelector('img') as HTMLImageElement | null;

    await fireEvent.error(img() as HTMLImageElement);
    expect(img()?.getAttribute('src')).toBe('own.png');

    await fireEvent.error(img() as HTMLImageElement);
    expect(img()).toBeNull();
    expect(blockOf('Game a').querySelector('svg.generated-art')).not.toBeNull();
  });

  it('draws the generated art for a game with no cover at all', () => {
    setup({ slides: [slide('a', { staged: false })] });
    expect(blockOf('Game a').querySelector('svg.generated-art')).not.toBeNull();
  });

  it('stands its words on the stage plate while the stage shows the game, and on the page itself beside its cover', () => {
    setup({ slides: [slide('a'), slide('b', { staged: false })] });
    const plate = (blockOf('Game a').querySelector('.title') as HTMLElement).closest('.stage-copy') as HTMLElement;
    expect(plate).not.toBeNull();
    expect(plate.contains(blockOf('Game a').querySelector('.cta'))).toBe(true);
    // With no picture on the stage there is nothing to lift the words off: a plate there is a box on the page.
    expect(blockOf('Game b').querySelector('.stage-copy')).toBeNull();
    expect(blockOf('Game b').querySelector('.cta')).not.toBeNull();
  });
});
