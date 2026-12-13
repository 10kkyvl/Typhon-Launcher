import { screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { CloudGameStatus, CloudStatus } from '../../lib/services/cloudsaves';
import type { LibraryGame } from '../../lib/services/library';
import { cloudStatus } from '../../lib/stores/cloudsaves';
import { libraryGames, libraryLoaded } from '../../lib/stores/library';
import { installedView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import Installed from './Installed.svelte';

// An installed game in a save conflict says so in its row and on its card; the others say nothing.

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/compat', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/compat')>()),
  compatStatuses: vi.fn(async () => new Map()),
}));
vi.mock('../../lib/stores/metadata', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/stores/metadata')>()),
  loadArt: vi.fn(),
}));
vi.mock('../../lib/stores/missingImages', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/stores/missingImages')>()),
  refreshMissingImages: vi.fn(async () => {}),
}));

const game = (id: string, title: string) =>
  ({ id, title, installDir: `C:\\Games\\${title}`, executable: `C:\\Games\\${title}\\game.exe`, sizeBytes: 0, uninstalled: false, tags: [], lastPlayed: null }) as unknown as LibraryGame;
const inConflict = (gameId: string): CloudGameStatus => ({ gameId, state: 'conflict', code: '', message: '', at: '', syncedAt: '' });
const cloud = (...games: CloudGameStatus[]): CloudStatus => ({ enabled: true, signedIn: true, usedBytes: 0, quotaBytes: 0, maxBytes: 0, error: '', games });

const holderOf = (title: string) => (screen.getByText(title, { selector: '.title *, .card-title' }).closest('[data-game-row]') as HTMLElement);
const marked = (title: string) => within(holderOf(title)).queryAllByText(msg('ui.liveIslandSaveConflict')).length > 0;

beforeEach(() => {
  libraryLoaded.set(true);
  libraryGames.set([game('g-hades', 'Hades'), game('g-celeste', 'Celeste')]);
  cloudStatus.set(cloud(inConflict('g-hades')));
});

afterEach(() => {
  cloudStatus.set(null);
  libraryGames.set([]);
  installedView.set('list');
  document.body.replaceChildren();
});

describe('Installed: a game in a save conflict', () => {
  for (const view of ['list', 'grid'] as const) {
    it(`the ${view} marks it, and no other game`, async () => {
      installedView.set(view);
      renderDom(Installed);
      await screen.findAllByText('Celeste');

      expect(marked('Hades')).toBe(true);
      expect(marked('Celeste')).toBe(false);
    });
  }

  it('the mark goes once cloud saves are off', async () => {
    installedView.set('list');
    renderDom(Installed);
    await screen.findAllByText('Celeste');

    cloudStatus.set({ ...cloud(inConflict('g-hades')), enabled: false });

    await vi.waitFor(() => expect(marked('Hades')).toBe(false));
  });
});
