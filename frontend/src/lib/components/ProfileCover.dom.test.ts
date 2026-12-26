import { fireEvent } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { renderDom } from '../testing/dom';
import { DEFAULT_APPEARANCE } from '../profile/appearance';
import ProfileCover from './ProfileCover.svelte';

vi.mock('../services/backend', () => ({ inWails: false }));

it('keeps the decorative print on the default landscape only and retries on return', async () => {
  const { container, rerender } = renderDom(ProfileCover, { landscape: true, appearance: DEFAULT_APPEARANCE });
  const print = () => container.querySelector('canvas');
  const source = () => container.querySelector('img')!;
  expect(print()?.getAttribute('aria-hidden')).toBe('true');
  expect(print()?.hasAttribute('tabindex')).toBe(false);
  const first = source();
  expect(first.alt).toBe('');
  await fireEvent.error(first);
  expect(print()).toBeNull();
  expect(container.querySelector('.coast')).toBeTruthy();
  await rerender({ landscape: false });
  expect(print()).toBeNull();
  await rerender({ landscape: true });
  expect(print()).toBeTruthy();
  expect(source()).not.toBe(first);
  await rerender({ landscape: true, appearance: { ...DEFAULT_APPEARANCE, parallax: false, coverUrl: '/mine.webp' } });
  expect(print()).toBeNull();
  expect(source().getAttribute('src')).toBe('/mine.webp');
  await fireEvent.error(source());
  expect(print()).toBeNull();
  expect(container.querySelector('.coast')).toBeTruthy();
  await rerender({ landscape: true, appearance: { ...DEFAULT_APPEARANCE, theme: 'forest' } });
  expect(print()).toBeNull();
});
