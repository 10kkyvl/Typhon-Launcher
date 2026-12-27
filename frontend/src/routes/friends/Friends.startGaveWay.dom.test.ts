import { cleanup, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Events } from '@wailsio/runtime';
import { msg } from '../../lib/i18n';
import type { Settings } from '../../lib/services/settings';
import { friends, kick, refresh, type FriendsPage } from '../../lib/services/social';
import { settings } from '../../lib/stores/settings';
import { initSocial } from '../../lib/stores/social';
import { toast } from '../../lib/stores/toasts';
import { authState } from '../../lib/stores/user';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';
import Friends from './Friends.svelte';
import { NoResize, friend } from './friendsTesting';

// The Friends screen as the first route of a signed-in start during which Go sent a page while the
// stored session was checked: that page is dropped, and the start's read, asked once the session is
// confirmed, is the screen's read and brings the page Go holds then. One file, one start: the store
// starts once per module graph.

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: true }));
vi.mock('../../lib/services/social', async (original) => (await import('./friendsTesting')).socialService(await original()));
vi.mock('../../lib/services/messaging', async (original) => (await import('./friendsTesting')).messagingService(await original()));
vi.mock('../../../bindings/typhon/internal/social', async (original) => (await import('./friendsTesting')).fakeService(await original(), 'social'));
vi.mock('../../../bindings/typhon/internal/messaging', async (original) => (await import('./friendsTesting')).fakeService(await original(), 'messaging'));
vi.mock('../../lib/stores/toasts', async (original) => ({
  ...(await original<typeof import('../../lib/stores/toasts')>()),
  toast: vi.fn(),
}));

const HEARD: FriendsPage = { friends: [friend('u-ana', 'Ana', 'online')], incoming: [], outgoing: [] };
const START: FriendsPage = { friends: [friend('u-bo', 'Bo', 'online')], incoming: [], outgoing: [] };

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', NoResize);
  const app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  settings.set({ accountSync: true } as Settings);
  resetBindings();
});

afterEach(() => {
  expect(calls).toEqual([]);
  cleanup();
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

describe('Friends: the first route of a start that heard a page while the session was checked', () => {
  it('shows the page the start read after the confirmation, without a read of its own', async () => {
    let answer!: (value: FriendsPage) => void;
    vi.mocked(friends).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    const started = initSocial();
    const heard = vi.mocked(Events.On).mock.calls.find(([name]) => name === 'social:friends')?.[1] as (event: { data: unknown }) => void;

    heard({ data: HEARD });
    authState.set('authenticated');
    render(Friends, { target: document.getElementById('app') as HTMLElement, props: {} });
    await tick();
    answer(START);
    await started;

    expect(await screen.findByText('Bo')).toBeTruthy();
    expect(screen.queryByText('Ana')).toBeNull();
    expect(screen.queryByRole('button', { name: msg('common.retry') })).toBeNull();
    expect([kick, refresh, friends].map((call) => vi.mocked(call).mock.calls.length)).toEqual([1, 0, 1]);
    expect(toast).not.toHaveBeenCalled();
  });
});
