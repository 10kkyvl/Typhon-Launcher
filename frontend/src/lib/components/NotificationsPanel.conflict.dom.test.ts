import { get } from 'svelte/store';
import { render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

import { locale, msg } from '../i18n';
import type { CloudGameStatus, CloudStatus } from '../services/cloudsaves';
import type { LibraryGame } from '../services/library';
import { closeCloudConflict, cloudConflictTarget, cloudStatus, finishCloudConflict } from '../stores/cloudsaves';
import { libraryGames, libraryLoaded } from '../stores/library';
import { resetHistory, route } from '../stores/router';
import { user } from '../testing/dom';
import Topbar from './Topbar.svelte';

// The bell over the real list: a save conflict comes from the cloud status, as in the app.

const inConflict = (gameId: string, local: string): CloudGameStatus => ({
  gameId,
  state: 'conflict',
  code: '',
  message: '',
  at: '',
  syncedAt: '',
  conflict: { localDigest: local, localUpdatedAt: '', localSize: 1, remoteDigest: 'r', remoteUpdatedAt: '', remoteSize: 2, remoteDevice: 'DESK' },
});
const cloud = (...games: CloudGameStatus[]): CloudStatus => ({ enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games });

let app: HTMLDivElement;

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  locale.set('en');
  libraryGames.set([{ id: 'g1', title: 'Hades' } as LibraryGame, { id: 'g2', title: 'Celeste' } as LibraryGame]);
  libraryLoaded.set(true);
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  closeCloudConflict();
  cloudStatus.set(null);
  libraryGames.set([]);
  libraryLoaded.set(false);
  locale.set('ru');
  resetHistory();
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

function setup() {
  render(Topbar, { target: app });
  const keys = user();
  const slot = app.querySelector('[data-part="topbar-action"][data-id="notifications"]') as HTMLElement;
  const bell = () => within(slot).getByRole('button');
  const panel = () => screen.getByRole('dialog', { name: msg('ui.notifications') });
  return { keys, bell, panel };
}

describe('Notifications: a save conflict', () => {
  it("lists the game's title and what differs; pressing it opens the game and the conflict dialog", async () => {
    cloudStatus.set(cloud(inConflict('g1', 'a')));
    const { keys, bell, panel } = setup();
    expect(bell().getAttribute('aria-label')).toBe(msg('ui.notificationsUnread', { count: 1 }));

    await keys.click(bell());
    const entry = within(panel()).getByRole('button', { name: `Hades ${msg('ui.notifCloudConflict')}` });
    await keys.click(entry);

    expect(get(cloudConflictTarget)).toEqual({ gameId: 'g1', title: 'Hades' });
    expect(get(route)).toMatchObject({ name: 'game', params: { id: 'g1' } });
  });

  for (const [what, patch] of [
    ['cloud saves are off', { enabled: false }],
    ['the player is not signed in to the cloud', { signedIn: false }],
  ] as const) {
    it(`lists nothing while ${what}: no count, no entry, no way to the dialog`, async () => {
      cloudStatus.set({ ...cloud(inConflict('g1', 'a')), ...patch });
      const { keys, bell, panel } = setup();
      expect(bell().getAttribute('aria-label')).toBe(msg('ui.notifications'));

      await keys.click(bell());
      expect(within(panel()).queryByRole('button', { name: new RegExp('^Hades ') })).toBeNull();
      expect(get(cloudConflictTarget)).toBeNull();
    });
  }

  it('leaves the bell once its choice is applied; a new conflict of the game is unread again', async () => {
    cloudStatus.set(cloud(inConflict('g1', 'a'), inConflict('g2', 'a')));
    const { keys, bell, panel } = setup();
    await keys.click(bell());
    await keys.click(within(panel()).getByRole('button', { name: new RegExp(`^Hades `) }));
    const target = get(cloudConflictTarget);
    if (!target) throw new Error('the dialog did not open');

    finishCloudConflict(target);
    await vi.waitFor(() => expect(bell().getAttribute('aria-label')).toBe(msg('ui.notificationsUnread', { count: 1 })));

    cloudStatus.set(cloud(inConflict('g1', 'b'), inConflict('g2', 'a')));
    await vi.waitFor(() => expect(bell().getAttribute('aria-label')).toBe(msg('ui.notificationsUnread', { count: 2 })));
  });
});
