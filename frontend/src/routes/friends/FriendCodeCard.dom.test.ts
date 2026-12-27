import { screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { friendCode } from '../../lib/services/social';
import { renderDom } from '../../lib/testing/dom';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';
import { description, tabbable } from '../../lib/testing/hints';
import FriendCodeCard from './FriendCodeCard.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/social', async (original) => (await import('./friendsTesting')).socialService(await original()));
vi.mock('../../lib/services/messaging', async (original) => (await import('./friendsTesting')).messagingService(await original()));
vi.mock('../../../bindings/typhon/internal/social', async (original) => (await import('./friendsTesting')).fakeService(await original(), 'social'));
vi.mock('../../../bindings/typhon/internal/messaging', async (original) => (await import('./friendsTesting')).fakeService(await original(), 'messaging'));

const writeText = vi.fn(async () => {});

beforeEach(() => {
  resetBindings();
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
});

afterEach(() => {
  expect(calls).toEqual([]);
  vi.clearAllMocks();
  document.body.replaceChildren();
});

describe('FriendCodeCard: before the code is there', () => {
  it.each([
    ['while it loads', () => new Promise<string>(() => {})],
    ['when it could not be read', () => Promise.reject(new Error('down'))],
    ['when none came back', () => Promise.resolve('')],
  ])('%s holds Copy and New code, says why, and a press does nothing', async (_, answer) => {
    vi.mocked(friendCode).mockImplementationOnce(() => answer());
    const { user } = renderDom(FriendCodeCard, {});
    await vi.waitFor(() => expect(friendCode).toHaveBeenCalledOnce());

    for (const name of [msg('social.friendsCopyCode'), msg('social.friendsGenerateNew')]) {
      const button = screen.getByRole('button', { name });
      expect(tabbable(button)).toBe(true);
      expect(button.getAttribute('aria-disabled')).toBe('true');
      expect(description(button)).toBe(msg('social.friendsCodeNotLoaded'));
      button.focus();
      await user.keyboard('{Enter}');
      await user.click(button);
    }

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(writeText).not.toHaveBeenCalled();
  });
});
