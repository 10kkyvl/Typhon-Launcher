import { screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { LibraryGame } from '../../lib/services/library';
import { closeGameMenu, gameMenu } from '../../lib/stores/gameMenu';
import { libraryGames, libraryLoaded } from '../../lib/stores/library';
import { installedView } from '../../lib/stores/ui';
import { renderDom } from '../../lib/testing/dom';
import { applyStyles, mediaMatching } from '../../lib/testing/styles';
import Installed from './Installed.svelte';
import gridSource from './InstalledGrid.svelte?raw';

// The "…" of a card shows under the pointer or the focus. Once its menu is open neither is on the
// card any more: only the open state keeps the button from fading under its own menu.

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

async function opener(title: string) {
  installedView.set('grid');
  renderDom(Installed);
  const button = await screen.findByRole('button', { name: msg('games.installedMenuFor', { title }) });
  return { button, holder: button.closest('.card-more') as HTMLElement };
}

beforeEach(() => {
  libraryLoaded.set(true);
  libraryGames.set([game('g-hades', 'Hades'), game('g-celeste', 'Celeste')]);
});

afterEach(() => {
  closeGameMenu();
  libraryGames.set([]);
  installedView.set('list');
  document.body.replaceChildren();
});

describe('Installed grid: the "…" of a card', () => {
  it('is out of sight at rest and stays shown while its own menu is open', async () => {
    const hades = await opener('Hades');
    const celeste = screen.getByRole('button', { name: msg('games.installedMenuFor', { title: 'Celeste' }) }).closest('.card-more') as HTMLElement;
    applyStyles(hades.holder, gridSource);
    expect(getComputedStyle(hades.holder).opacity).toBe('0');

    const user = userEvent.setup();
    await user.click(hades.button);
    // The menu takes the pointer and the focus when it opens; no menu is mounted here, so both are
    // taken off the card by hand.
    await user.hover(document.body);
    hades.button.blur();

    expect(hades.button.getAttribute('aria-expanded')).toBe('true');
    expect(hades.holder.closest('.card-media')!.matches(':hover')).toBe(false);
    expect(hades.holder.matches(':focus-within')).toBe(false);
    expect(getComputedStyle(hades.holder).opacity).toBe('1');
    expect(getComputedStyle(celeste).opacity).toBe('0');
  });

  it('shows at rest on a screen whose pointer cannot hover', async () => {
    const { holder } = await opener('Hades');
    applyStyles(holder, mediaMatching(gridSource, '(hover: none), (any-pointer: coarse)'));

    expect(getComputedStyle(holder).opacity).toBe('1');
    expect(getComputedStyle(holder.closest('.card-media')!.querySelector('.card-play') ?? holder).opacity).toBe('1');
  });
});
